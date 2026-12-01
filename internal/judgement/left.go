package judgement

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
)

// unitRefs are the name references of one unit (package, module) of one
// language, in production files and in tests.
type unitRefs struct{ prod, test map[string]int }

func refsOf(snap *index.Snapshot, unit, language string) unitRefs {
	out := unitRefs{prod: map[string]int{}, test: map[string]int{}}
	for _, p := range snap.Paths {
		f := snap.Files[p]
		if f.Parsed == nil || f.Language != language || f.Adapter.PackageOf(p) != unit {
			continue
		}
		dst := out.prod
		if f.Class == model.ClassTest {
			dst = out.test
		}
		for k, v := range f.Parsed.Refs {
			dst[k] += v
		}
	}
	return out
}

// leftUnused finds non-exported callables, in the units a change touched,
// that production code used before the change and does not use after it,
// left in place, where dead-code/unused-private-function does not already
// report them: one that only tests use now, and a Go method (that rule
// covers functions; a method may still satisfy an interface). References
// are matched by name.
func leftUnused(r *run, _ config.Judgement) []found {
	var out []found
	target := map[string]*model.Symbol{}
	for _, s := range r.in.Target.Symbols {
		target[s.Key] = s
	}
	for _, u := range touchedUnits(r.in.Change.Files, r.in.Base, r.in.Target) {
		before, after := refsOf(r.in.Base, u.unit, u.lang), refsOf(r.in.Target, u.unit, u.lang)
		for _, b := range r.in.Base.Symbols {
			if b.Package != u.unit || r.in.Base.Files[b.File].Language != u.lang || !leftCandidate(b) || before.prod[b.Name] == 0 {
				continue
			}
			t := target[b.Key]
			if t == nil || after.prod[t.Name] > 0 {
				continue
			}
			if f, ok := r.leftItem(t, before.prod[b.Name], after.test[t.Name], u.lang); ok {
				out = append(out, f)
			}
		}
	}
	return out
}

// leftCandidate: a non-exported production callable that is not an entry
// point.
func leftCandidate(s *model.Symbol) bool {
	return s.Callable() && !s.Exported && s.Name != "main" && s.Name != "init" && s.Name != "_"
}

// leftItem is the question about t, unless the dead-code rule already
// reports it (a function nothing uses, tests included).
func (r *run) leftItem(t *model.Symbol, was, tests int, language string) (found, bool) {
	method := t.Kind == model.KindMethod && language == "go"
	if tests == 0 && !method {
		return found{}, false
	}
	c := r.callable(r.in.Target, t)
	if c == nil {
		return found{}, false
	}
	detail := fmt.Sprintf("used %d time(s) in its package before this change; now only tests use it (%d time(s))", was, tests)
	if tests == 0 {
		detail = fmt.Sprintf("method used %d time(s) in its package before this change; nothing uses it now (it may still satisfy an interface)", was)
	}
	return found{c: c, detail: detail}, true
}

type touched struct{ unit, lang string }

// touchedUnits are the units of the supported files a change touched,
// sorted.
func touchedUnits(files []change.FileChange, base, target *index.Snapshot) []touched {
	seen := map[touched]bool{}
	for _, fc := range files {
		f := target.Files[fc.Path]
		if f == nil {
			f = base.Files[cmp.Or(fc.OldPath, fc.Path)]
		}
		if f == nil || !f.Supported() {
			continue
		}
		seen[touched{f.Adapter.PackageOf(f.Path), f.Language}] = true
	}
	return slices.SortedFunc(maps.Keys(seen), func(a, b touched) int {
		return cmp.Or(strings.Compare(a.unit, b.unit), strings.Compare(a.lang, b.lang))
	})
}
