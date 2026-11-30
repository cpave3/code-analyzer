package judgement

import (
	"bytes"
	"fmt"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/textdiff"
)

// movedCode finds new callables whose body is, nearly token for token, code
// that their one caller no longer has. A callable with several callers is
// reuse, and one whose code left several callers removed copies; neither only
// moves code. One that left a single statement behind is a rename that kept
// the old name.
func movedCode(r *run, cfg config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		body := inner(tokens(c.file.g, c.body, c.file.src))
		callers := map[*callable]bool{}
		for _, s := range r.sites(c) {
			callers[s.caller] = true
		}
		if len(callers) != 1 || len(body) < cfg.MovedCode.Smallest() {
			continue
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
			continue
		}
		a := from[0]
		if c.before == a.base.sym && c.file.g.statements(a.target.body) == 1 {
			continue
		}
		out = append(out, found{c: c, move: &Move{Helper: c.sym, From: a.target.sym, Origin: a.base.sym, Depth: a.depth},
			detail: fmt.Sprintf("%.0f%% of its %d tokens are code this change deleted from `%s`", 100*best, len(body), a.target.sym.DisplayName())})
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
