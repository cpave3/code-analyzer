package judgement

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/model"
)

// divergentClones finds production callables whose body the change edited
// while, in the base, they had structural copies (the clone groups of
// duplication debt) that the change left as they were: the same code still
// exists elsewhere without the edit. A rename, a move, a formatting-only touch
// or an edit that keeps the structure is not an edit here, and copies edited
// the same way are not left behind.
func divergentClones(r *run, _ config.Judgement) []found {
	var cl *clones
	var out []found
	for _, sc := range r.in.Change.Symbols {
		if !r.restructured(sc) {
			continue
		}
		if cl == nil {
			cl = newClones(r.in)
		}
		group := cl.group(sc.Base)
		left := cl.left(group, sc.Base)
		if c := r.callable(r.in.Target, sc.Target); c != nil && len(left) > 0 {
			out = append(out, diverged(c, sc.Base, group, left, len(cl.after[cloneKey(sc.Base)])))
		}
	}
	return out
}

// restructured: the change edited a production callable's structure in place,
// not by a rename or a move.
func (r *run) restructured(sc change.SymbolChange) bool {
	b, t := sc.Base, sc.Target
	return sc.Status == change.SymModified && b.StructFP != t.StructFP && r.in.Renamed[t.Key] == b &&
		r.in.Base.Files[b.File].Class == model.ClassSource && r.in.Target.Files[t.File].Class == model.ClassSource
}

// diverged is the finding for callable c, edited from base symbol b, whose
// copies left are still in the target, beside after members of its group.
func diverged(c *callable, b *model.Symbol, group []*model.Symbol, left []Place, after int) found {
	detail := "this change edited it and left its structural copy as it was"
	if len(left) > 1 {
		detail = fmt.Sprintf("this change edited it and left its %d structural copies as they were", len(left))
	}
	// Alone: the others are as they were, and nothing joined them.
	alone := len(left) == len(group)-1 && after == len(left)
	return found{c: c, detail: detail, related: left,
		question: fmt.Sprintf("The same code exists at %s: does this change apply there too?", places(left)),
		diverged: &Divergence{Edited: b, Members: group, Alone: alone}}
}

// clones are the structural clone groups on both sides of a change.
type clones struct {
	before, after map[string][]*model.Symbol
	now           map[string]*model.Symbol // target symbols by key
}

func newClones(in Input) *clones {
	cl := &clones{before: byStructure(in.Base, in.Config.Duplication), after: byStructure(in.Target, in.Config.Duplication), now: map[string]*model.Symbol{}}
	for _, s := range in.Target.Symbols {
		cl.now[s.Key] = s
	}
	return cl
}

// group is the base clone group of b (nil when it has no copy).
func (cl *clones) group(b *model.Symbol) []*model.Symbol {
	g := cl.before[cloneKey(b)]
	if len(g) < 2 || !slices.Contains(g, b) {
		return nil
	}
	return g
}

// left are b's copies whose text the change did not touch, where they are in
// the target.
func (cl *clones) left(group []*model.Symbol, b *model.Symbol) []Place {
	var out []Place
	for _, m := range group {
		if t := cl.now[m.Key]; m != b && t != nil && t.ExactFP == m.ExactFP {
			out = append(out, Place{File: t.File, Symbol: t.DisplayName(), StartLine: t.StartLine, EndLine: t.EndLine})
		}
	}
	slices.SortFunc(out, func(x, y Place) int {
		return cmp.Or(strings.Compare(x.File, y.File), cmp.Compare(x.StartLine, y.StartLine))
	})
	return out
}

// byStructure groups a snapshot's callables by cloneKey as duplication debt
// counts them: at least minTokens tokens, in production source (and tests
// when duplication includes them). A group of two or more is a clone group.
func byStructure(snap *index.Snapshot, dup config.Duplication) map[string][]*model.Symbol {
	all := map[string][]*model.Symbol{}
	for _, s := range snap.Symbols {
		if s.Callable() && s.StructFP != "" && s.Tokens >= dup.MinTokens && !s.InErrorRegion && fingerprinted(snap.Files[s.File], dup) {
			all[cloneKey(s)] = append(all[cloneKey(s)], s)
		}
	}
	return all
}

// fingerprinted: duplication compares the callables of this file.
func fingerprinted(f *index.File, dup config.Duplication) bool {
	if f == nil || !f.Supported() || !lang.Has(f.Adapter, lang.CapFingerprints) {
		return false
	}
	return f.Class == model.ClassSource || dup.IncludeTests && f.Class == model.ClassTest
}

func cloneKey(s *model.Symbol) string { return s.Kind + ":" + s.StructFP }

// places names code as `symbol` (file:start-end), joined by commas.
func places(ps []Place) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = fmt.Sprintf("`%s` (%s:%d-%d)", p.Symbol, p.File, p.StartLine, p.EndLine)
	}
	return strings.Join(out, ", ")
}
