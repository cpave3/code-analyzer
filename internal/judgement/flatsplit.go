package judgement

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/cameron/code-evaluator/internal/config"
)

// chunking is the flat-split question: how to tell a meaningful split.
const chunking = "Are these pieces units a reader would name? Split at boundaries with a purpose: a phase (parse, validate, apply), a case, a loop body. " +
	"Each piece should do one thing, have a name that says what it does, take few parameters, and make sense without reading its caller. " +
	"If a piece needs most of the caller's locals, or you can only name it part/step/helper, keep it inline or choose a different boundary."

// flatSplits finds changed callables cut into new ones while the summed
// cognitive complexity of the callable and its pieces did not fall: the code
// was divided, not simplified. One item per callable, naming the pieces,
// with what makes a piece doubtful (many parameters, a placeholder name, a
// piece too small to stand alone). An extraction that lowered the sum
// (de-nesting) is not asked about.
func flatSplits(r *run, cfg config.Judgement) []found {
	var out []found
	for _, e := range r.extractions(cfg) {
		if !e.flat() {
			continue
		}
		before, after := e.sums()
		detail := fmt.Sprintf("split into %d functions; total cognitive complexity %d → %d, so nothing got simpler, the code was divided", len(e.callables())+1, before, after)
		if cues := e.cues(r.in.Config.Complexity.MaxParameters); len(cues) > 0 {
			detail += "; " + strings.Join(cues, "; ")
		}
		f := found{c: e.from.target, detail: detail, moves: e.moves()}
		for _, c := range e.callables() {
			f.related = append(f.related, Place{File: c.sym.File, Symbol: c.sym.DisplayName(), StartLine: c.sym.StartLine, EndLine: c.sym.EndLine})
			f.members = append(f.members, c)
			f.scope = append(f.scope, c.sym.File)
		}
		out = append(out, f)
	}
	return out
}

// weakName matches names that say a piece is a piece, not what it does.
var weakName = regexp.MustCompile(`(?i)^(helper|part|step|inner|impl|do)\d*$|^handle\d+$`)

// tinyPiece is fewer statements than a piece needs to stand alone.
const tinyPiece = 3

// cues are what makes the split's pieces doubtful: more parameters than the
// configured maximum, a placeholder name (helper, part, stepN, the
// original's name with a number), or a piece of fewer than tinyPiece
// statements with a single caller (every piece has one).
func (e *extraction) cues(maxParams int) []string {
	var out []string
	orig := bare(e.from.target.sym.DisplayName())
	for _, c := range e.callables() {
		name := c.sym.DisplayName()
		if n := c.sym.Metrics.Params; n > maxParams {
			out = append(out, fmt.Sprintf("`%s` needs %d of its caller's values", name, n))
		}
		if weak(bare(name), orig) {
			out = append(out, fmt.Sprintf("`%s` is named for its place, not its purpose", name))
		}
		if n := c.file.g.statements(c.body); n < tinyPiece {
			out = append(out, fmt.Sprintf("`%s` is %d statement(s) with one caller", name, n))
		}
	}
	return out
}

// bare drops a method's receiver: Type.name → name.
func bare(name string) string { return name[strings.LastIndex(name, ".")+1:] }

// weak reports whether a piece's name is a placeholder, or the original's
// name with a number.
func weak(name, orig string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(name), strings.ToLower(orig))
	return weakName.MatchString(name) || ok && rest != "" && strings.Trim(rest, "0123456789") == ""
}
