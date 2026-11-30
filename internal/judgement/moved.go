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
	similarity, minTokens := cfg.MovedCode.Limits()
	var out []found
	for _, c := range r.fresh {
		body := inner(tokens(c.file.g, c.body, c.file.src))
		callers := map[*callable]bool{}
		for _, s := range r.sites(c) {
			callers[s.caller] = true
		}
		if len(callers) != 1 || len(body) < minTokens {
			continue
		}
		var from []ancestor
		best := 0.0
		for _, a := range r.ancestors(c) {
			if sim := similar(body, deleted(a.base, a.target)); sim >= similarity {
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
	type cell struct{ score, matches int32 }
	prev, cur := make([]cell, m+1), make([]cell, m+1)
	var best cell
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			c := prev[j-1]
			if body[i-1].text == from[j-1].text {
				c.score, c.matches = c.score+2, c.matches+1
			} else {
				c.score--
			}
			for _, gap := range []cell{prev[j], cur[j-1]} {
				if gap.score-1 > c.score {
					c = cell{gap.score - 1, gap.matches}
				}
			}
			if c.score <= 0 {
				c = cell{}
			}
			cur[j] = c
			if c.score > best.score {
				best = c
			}
		}
		prev, cur = cur, prev
	}
	return float64(best.matches) / float64(n)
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
	direct := true
	for level := []*callable{c}; len(level) > 0; direct = false {
		var next []*callable
		for _, x := range level {
			for _, s := range r.sites(x) {
				if seen[s.caller] {
					continue
				}
				seen[s.caller] = true
				if b := r.predecessor(s.caller); b != nil {
					a := ancestor{target: s.caller, base: b}
					if direct {
						a.depth = s.depth
					}
					out = append(out, a)
				} else {
					next = append(next, s.caller)
				}
			}
		}
		level = next
	}
	return out
}
