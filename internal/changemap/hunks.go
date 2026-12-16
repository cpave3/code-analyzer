package changemap

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/textdiff"
)

// fileInfo is one changed file with its hunks.
type fileInfo struct {
	fc       *change.FileChange
	path     string // target path, or the base path for a deleted file
	oldPath  string
	oldLines [][]byte
	newLines [][]byte
	hunks    []*Hunk
	syms     []*change.SymbolChange // changed symbols declared in it (either side)
}

func (f *fileInfo) code() bool {
	return f.fc.Supported && (f.fc.Class == model.ClassSource || f.fc.Class == model.ClassGenerated)
}

func (f *fileInfo) test() bool { return f.fc.Class == model.ClassTest }

var tokenRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*|[0-9]+|[^\sA-Za-z0-9_]`)
var identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func tokens(lines [][]byte, r [2]int) []string {
	var out []string
	for l := r[0]; l <= r[1] && l <= len(lines); l++ {
		out = append(out, tokenRe.FindAllString(string(lines[l-1]), -1)...)
	}
	return out
}

// buildFiles reads every changed text file and splits it into hunks.
func buildFiles(cs *change.Set, base, target *index.Snapshot) ([]*fileInfo, error) {
	var out []*fileInfo
	for i := range cs.Files {
		fc := &cs.Files[i]
		if fc.Binary {
			continue
		}
		f := &fileInfo{fc: fc, path: fc.Path, oldPath: fc.Path}
		if fc.OldPath != "" {
			f.oldPath = fc.OldPath
		}
		oldB, newB, err := contents(fc, f.oldPath, base, target)
		if err != nil {
			return nil, err
		}
		f.oldLines, f.newLines = textdiff.SplitLines(oldB), textdiff.SplitLines(newB)
		hs, _ := textdiff.Hunks(oldB, newB)
		for _, h := range hs {
			f.hunks = append(f.hunks, newHunk(f, h))
		}
		out = append(out, f)
	}
	return out, nil
}

func contents(fc *change.FileChange, oldPath string, base, target *index.Snapshot) (oldB, newB []byte, err error) {
	// A side the snapshot lacks (added, deleted, or a symlink side of a
	// type change) reads as empty.
	if fc.Status != change.Added && base.Files[oldPath] != nil {
		if oldB, err = base.Content(oldPath); err != nil {
			return nil, nil, fmt.Errorf("read %s at base: %w", oldPath, err)
		}
	}
	if fc.Status != change.Deleted && target.Files[fc.Path] != nil {
		if newB, err = target.Content(fc.Path); err != nil {
			return nil, nil, fmt.Errorf("read %s at target: %w", fc.Path, err)
		}
	}
	return oldB, newB, nil
}

func newHunk(f *fileInfo, r textdiff.Hunk) *Hunk {
	h := &Hunk{File: f.path, Old: [2]int{r.Old.Start, r.Old.End}, New: [2]int{r.New.Start, r.New.End}, file: f}
	h.Added, h.Deleted = max(0, r.New.End-r.New.Start+1), max(0, r.Old.End-r.Old.Start+1)
	h.oldToks, h.newToks = tokens(f.oldLines, h.Old), tokens(f.newLines, h.New)
	h.idents = map[string]bool{}
	for _, t := range append(append([]string{}, h.oldToks...), h.newToks...) {
		if identRe.MatchString(t) {
			h.idents[t] = true
		}
	}
	return h
}

// attachSymbols gives each hunk the innermost changed symbols it overlaps,
// on either side.
func attachSymbols(files []*fileInfo, cs *change.Set) {
	byNew, byOld := map[string][]*change.SymbolChange{}, map[string][]*change.SymbolChange{}
	for i := range cs.Symbols {
		sc := &cs.Symbols[i]
		if sc.Target != nil {
			byNew[sc.Target.File] = append(byNew[sc.Target.File], sc)
		}
		if sc.Base != nil {
			byOld[sc.Base.File] = append(byOld[sc.Base.File], sc)
		}
	}
	for _, f := range files {
		f.syms = unionSyms(byNew[f.path], byOld[f.oldPath])
		for _, h := range f.hunks {
			// Each side is narrowed in its own line numbers.
			target := overlapping(byNew[f.path], h.New, func(sc *change.SymbolChange) *model.Symbol { return sc.Target })
			base := overlapping(byOld[f.oldPath], h.Old, func(sc *change.SymbolChange) *model.Symbol { return sc.Base })
			h.Symbols = innermost(base, innermost(target, nil))
		}
	}
}

func unionSyms(a, b []*change.SymbolChange) []*change.SymbolChange {
	seen := map[*change.SymbolChange]bool{}
	var out []*change.SymbolChange
	for _, sc := range append(append([]*change.SymbolChange{}, a...), b...) {
		if !seen[sc] {
			seen[sc] = true
			out = append(out, sc)
		}
	}
	return out
}

type symHit struct {
	sc   *change.SymbolChange
	span [2]int
}

func overlapping(scs []*change.SymbolChange, r [2]int, side func(*change.SymbolChange) *model.Symbol) []symHit {
	if r[1] < r[0] {
		return nil
	}
	var out []symHit
	for _, sc := range scs {
		s := side(sc)
		if s.StartLine <= r[1] && r[0] <= s.EndLine {
			out = append(out, symHit{sc, [2]int{s.StartLine, s.EndLine}})
		}
	}
	return out
}

// innermost appends to out the hits that strictly contain no other hit
// (a method, not its class), as symbol node ids. Hits must share one
// side's line numbers.
func innermost(hits []symHit, out []string) []string {
	seen := map[string]bool{}
	for _, id := range out {
		seen[id] = true
	}
	for i, h := range hits {
		if containsOther(i, hits) {
			continue
		}
		id := symID(h.sc)
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func containsOther(i int, hits []symHit) bool {
	for j, o := range hits {
		a, b := hits[i].span, o.span
		if j != i && o.sc != hits[i].sc && a[0] <= b[0] && b[1] <= a[1] && a != b {
			return true
		}
	}
	return false
}

func symID(sc *change.SymbolChange) string { return "s:" + sc.Primary().Key }

// changedLine reports whether a line carries code: not blank, not only a
// comment.
func changedLine(b []byte) bool {
	t := strings.TrimSpace(string(bytes.TrimSpace(b)))
	if t == "" {
		return false
	}
	for _, p := range []string{"//", "/*", "*", "#", "<!--"} {
		if strings.HasPrefix(t, p) {
			return false
		}
	}
	return true
}
