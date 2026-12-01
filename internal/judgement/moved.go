package judgement

import (
	"bytes"
	"fmt"
	"slices"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/textdiff"
)

// extraction is code a change took out of an existing callable into new
// ones: each piece is a new callable with one caller, at least the
// configured share of whose body (movedCode.similarity, of at least
// movedCode.minTokens tokens) is code the change deleted from that
// callable, called directly or through other new callables.
type extraction struct {
	from   ancestor
	pieces []piece
	// rest are the other new callables the callable reaches, directly or
	// through new ones: pieces too small or too changed to attribute, or new
	// code. They count in the sum, so an extraction is never taken for a
	// simplification on a partial total.
	rest []*callable
}

type piece struct {
	c      *callable
	share  float64
	tokens int
	depth  int // nesting at the call; 0 when the call is indirect
}

// sums are the cognitive complexity of the callable before the change, and
// of it, its pieces and the rest of the new code it reaches after.
func (e *extraction) sums() (before, after int) {
	after = e.from.target.sym.Metrics.Cognitive
	for _, c := range e.callables() {
		after += c.sym.Metrics.Cognitive
	}
	return e.from.base.sym.Metrics.Cognitive, after
}

// callables are the pieces, then the rest.
func (e *extraction) callables() []*callable {
	var out []*callable
	for _, p := range e.pieces {
		out = append(out, p.c)
	}
	return append(out, e.rest...)
}

// flat reports whether the split left the summed cognitive complexity where
// it was or raised it: the code was divided, not simplified. Pulling out a
// nested block lowers the sum (it no longer pays its surroundings' nesting);
// cutting flat code does not.
func (e *extraction) flat() bool {
	before, after := e.sums()
	return after >= before
}

// moves are the extraction's pieces as moves, for the relocated-debt note.
func (e *extraction) moves() []Move {
	var out []Move
	for _, p := range e.pieces {
		out = append(out, Move{Helper: p.c.sym, From: e.from.target.sym, Origin: e.from.base.sym, Depth: p.depth})
	}
	return out
}

// extractions groups the change's extractions by the callable they left,
// in the order their first piece appears; computed once per run.
func (r *run) extractions(cfg config.Judgement) []*extraction {
	if r.extracted != nil {
		return r.extracted
	}
	r.extracted = []*extraction{}
	by := map[*callable]*extraction{}
	for _, c := range r.fresh {
		p, a, ok := r.extracted1(c, cfg)
		if !ok {
			continue
		}
		e := by[a.target]
		if e == nil {
			e = &extraction{from: a}
			by[a.target] = e
			r.extracted = append(r.extracted, e)
		}
		e.pieces = append(e.pieces, p)
	}
	for _, e := range r.extracted {
		e.rest = r.reached(e)
	}
	return r.extracted
}

// reached are the new callables the extraction's callable reaches through
// calls of new callables, other than its pieces.
func (r *run) reached(e *extraction) []*callable {
	in := map[*callable]bool{e.from.target: true}
	for _, p := range e.pieces {
		in[p.c] = true
	}
	var out []*callable
	for grew := true; grew; {
		grew = false
		for _, c := range r.fresh {
			if !in[c] && slices.ContainsFunc(r.sites(c), func(s site) bool { return in[s.caller] }) {
				in[c], grew = true, true
				out = append(out, c)
			}
		}
	}
	return out
}

// extracted1 reports whether new callable c is a piece taken out of one
// changed callable, and which.
func (r *run) extracted1(c *callable, cfg config.Judgement) (piece, ancestor, bool) {
	body := inner(tokens(c.file.g, c.body, c.file.src))
	callers := map[*callable]bool{}
	for _, s := range r.sites(c) {
		callers[s.caller] = true
	}
	if len(callers) != 1 || len(body) < cfg.MovedCode.Smallest() {
		return piece{}, ancestor{}, false
	}
	var from []ancestor
	best := 0.0
	for _, a := range r.ancestors(c) {
		if sim := similar(body, deleted(a.base, a.target)); sim >= cfg.MovedCode.Threshold() {
			from = append(from, a)
			best = max(best, sim)
		}
	}
	if len(from) != 1 {
		return piece{}, ancestor{}, false
	}
	a := from[0]
	if c.before == a.base.sym && c.file.g.statements(a.target.body) == 1 {
		return piece{}, ancestor{}, false // a rename that left a one-line wrapper
	}
	return piece{c: c, share: best, tokens: len(body), depth: a.depth}, a, true
}

// movedCode asks about pieces of a flat split when the flat-split detector
// is off: with it on, a flat split is its question, and an extraction that
// lowered the summed cognitive complexity (de-nesting) is asked about by
// neither.
func movedCode(r *run, cfg config.Judgement) []found {
	if !r.in.Config.JudgementOff(config.JudgeFlatSplit) {
		return nil
	}
	var out []found
	for _, e := range r.extractions(cfg) {
		if !e.flat() {
			continue
		}
		for i, p := range e.pieces {
			out = append(out, found{c: p.c, moves: e.moves()[i : i+1],
				detail: fmt.Sprintf("%.0f%% of its %d tokens are code this change deleted from `%s`", 100*p.share, p.tokens, e.from.target.sym.DisplayName())})
		}
	}
	return out
}

// inner drops the braces around a body.
func inner(ts []token) []token {
	if len(ts) > 1 && ts[0].text == "{" {
		return ts[1 : len(ts)-1]
	}
	return ts
}

// deleted are the tokens on the lines a callable lost, indentation aside.
func deleted(base, target *callable) []token {
	first, old := trimmedLines(base)
	_, now := trimmedLines(target)
	gone := map[int]bool{}
	for _, rg := range textdiff.Lines(old, now).OldChanged {
		for l := rg.Start; l <= rg.End; l++ {
			gone[first+l-1] = true
		}
	}
	var out []token
	for _, t := range tokens(base.file.g, base.body, base.file.src) {
		if gone[t.row] {
			out = append(out, t)
		}
	}
	return out
}

// trimmedLines is a callable's body without indentation, and the row it
// starts on.
func trimmedLines(c *callable) (firstRow int, text []byte) {
	lines := textdiff.SplitLines(c.file.src)
	from, to := int(c.body.StartPosition().Row), int(c.body.EndPosition().Row)
	var out [][]byte
	for _, l := range lines[from : to+1] {
		out = append(out, bytes.TrimSpace(l))
	}
	return from, append(bytes.Join(out, []byte{'\n'}), '\n')
}

// maxCells bounds an alignment (tokens × tokens).
const maxCells = 16 << 20

// similar is the share of body's tokens found in from, in order and close
// together: the matches of the best local alignment (match 2, gap or mismatch
// -1), so that scattered common tokens do not add up to a copy. A pair too
// large to align is not compared (0).
func similar(body, from []token) float64 {
	n, m := len(body), len(from)
	if n == 0 || m == 0 || n*m > maxCells {
		return 0
	}
	prev, cur := make([]cell, m+1), make([]cell, m+1)
	var best cell
	for i := range body {
		for j := range from {
			step := cell{-1, 0}
			if body[i].text == from[j].text {
				step = cell{2, 1}
			}
			cur[j+1] = better(prev[j].plus(step), better(prev[j+1].plus(cell{-1, 0}), cur[j].plus(cell{-1, 0})))
			best = better(best, cur[j+1])
		}
		prev, cur = cur, prev
	}
	return float64(best.matches) / float64(n)
}

// cell is an alignment's score and how many tokens it matched.
type cell struct{ score, matches int32 }

// plus adds a step, starting again once the score is spent.
func (c cell) plus(step cell) cell {
	if c.score+step.score <= 0 {
		return cell{}
	}
	return cell{c.score + step.score, c.matches + step.matches}
}

func better(a, b cell) cell {
	if b.score > a.score {
		return b
	}
	return a
}

// ancestor is a changed callable that calls a new one, directly or through
// other new ones, and its base.
type ancestor struct {
	target, base *callable
	depth        int // nesting at a direct call, else 0
}

// ancestors are the changed callables with a past that reach a new callable,
// walking up through other new ones.
func (r *run) ancestors(c *callable) []ancestor {
	var out []ancestor
	seen := map[*callable]bool{c: true}
	for queue := []*callable{c}; len(queue) > 0; queue = queue[1:] {
		for _, s := range r.sites(queue[0]) {
			if seen[s.caller] {
				continue
			}
			seen[s.caller] = true
			b := r.predecessor(s.caller)
			if b == nil {
				queue = append(queue, s.caller)
				continue
			}
			a := ancestor{target: s.caller, base: b}
			if queue[0] == c {
				a.depth = s.depth
			}
			out = append(out, a)
		}
	}
	return out
}
