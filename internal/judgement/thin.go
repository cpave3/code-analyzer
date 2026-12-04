package judgement

import (
	"fmt"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/model"
)

// thinWrappers finds new private callables that are called once, hold no more
// than a statement or two, and have no test that names them.
func thinWrappers(r *run, cfg config.Judgement) []found {
	var out []found
	for _, c := range r.fresh {
		g := c.file.g
		n := g.statements(c.body)
		if !g.private(c.sym) || !cfg.ThinWrapper.Tiny(n, len(tokens(g, c.body, c.file.src))) || r.named(c.sym, model.ClassTest) > 0 || namedPredicate(c) {
			continue
		}
		// Any other use of the name (a value, a same-named method) may be
		// another caller.
		sites := r.sites(c)
		if len(sites) != 1 || r.named(c.sym, model.ClassSource) != 1 {
			continue
		}
		out = append(out, found{c: c, detail: fmt.Sprintf("new private function, called only by `%s`, with %d statement(s) and no test of its own", sites[0].caller.sym.DisplayName(), n)})
	}
	return out
}

// named counts the uses of a private symbol's name where it can be used.
func (r *run) named(s *model.Symbol, class model.FileClass) int {
	n := 0
	lang := r.in.Target.Files[s.File].Language
	for _, p := range r.in.Target.Paths {
		f := r.in.Target.Files[p]
		if f.Language != lang || f.Class != class || !f.Supported() {
			continue
		}
		here := f.Adapter.PackageOf(p) == s.Package
		if class == model.ClassSource && lang == tsGrammar.id {
			here = p == s.File
		}
		if here {
			n += f.Parsed.Refs[s.Name]
		}
	}
	return n
}
