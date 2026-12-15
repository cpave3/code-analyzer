package changemap

import (
	"hash/fnv"
	"sort"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/textdiff"
)

// MinRelabelFiles is how many files must make the same token-pair
// replacement before it counts as a relabel.
const MinRelabelFiles = 3

// maxPairTokens bounds the token diff of one hunk; a larger hunk is never a
// relabel.
const maxPairTokens = 6000

// folder assigns hunks to folds.
type folder struct {
	folds  map[string]*Group
	status map[string]string // symbol node id → change status
	spans  map[string][2][2]int
}

func newFolder(cs *change.Set) *folder {
	fo := &folder{folds: map[string]*Group{}, status: map[string]string{}, spans: map[string][2][2]int{}}
	for i := range cs.Symbols {
		sc := &cs.Symbols[i]
		id := symID(sc)
		fo.status[id] = sc.Status
		var sp [2][2]int
		if sc.Base != nil {
			sp[0] = [2]int{sc.Base.StartLine, sc.Base.EndLine}
		}
		if sc.Target != nil {
			sp[1] = [2]int{sc.Target.StartLine, sc.Target.EndLine}
		}
		fo.spans[id] = sp
	}
	return fo
}

func (fo *folder) add(kind, label string, h *Hunk) *Group {
	id := "fold:" + kind
	if kind == "relabel" {
		id += ":" + label
	}
	g := fo.folds[id]
	if g == nil {
		g = &Group{ID: id, Kind: kind, Label: label}
		fo.folds[id] = g
	}
	h.Owner = id
	g.Hunks = append(g.Hunks, h.ID)
	return g
}

// symbolFolds folds hunks that only move, rename or reformat symbols, and
// hunks whose tokens are unchanged (layout only).
func (fo *folder) symbolFolds(files []*fileInfo) {
	for _, f := range files {
		for _, h := range f.hunks {
			if equalTokens(h.oldToks, h.newToks) {
				fo.add("formatting", "layout only", h)
				continue
			}
			if st := fo.onlyStatus(h); st != "" {
				fo.add(st, foldLabels[st], h)
			}
		}
	}
}

var foldLabels = map[string]string{
	change.SymMoved:      "moved, body unchanged",
	change.SymRenamed:    "renamed, body unchanged",
	change.SymFormatting: "formatting only",
}

// onlyStatus is moved, renamed or formatting_only when every symbol the
// hunk touches has that status and every code line of the hunk lies inside
// one of them; "" otherwise.
func (fo *folder) onlyStatus(h *Hunk) string {
	if len(h.Symbols) == 0 {
		return ""
	}
	st := fo.status[h.Symbols[0]]
	if foldLabels[st] == "" {
		return ""
	}
	for _, id := range h.Symbols[1:] {
		if fo.status[id] != st {
			return ""
		}
	}
	if !fo.covered(h, h.file.oldLines, h.Old, 0) || !fo.covered(h, h.file.newLines, h.New, 1) {
		return ""
	}
	return st
}

func (fo *folder) covered(h *Hunk, lines [][]byte, r [2]int, side int) bool {
	for l := r[0]; l <= r[1]; l++ {
		if l > len(lines) || !changedLine(lines[l-1]) {
			continue
		}
		if !fo.inSome(h.Symbols, l, side) {
			return false
		}
	}
	return true
}

func (fo *folder) inSome(ids []string, l, side int) bool {
	for _, id := range ids {
		sp := fo.spans[id][side]
		if sp[0] <= l && l <= sp[1] {
			return true
		}
	}
	return false
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) || len(a) == 0 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// relabelFolds finds token-pair replacements made in at least
// MinRelabelFiles files and folds every hunk made only of such pairs. A
// hunk with any other edit is impure and stays out.
func (fo *folder) relabelFolds(files []*fileInfo) {
	pairs, seenIn := candidatePairs(files)
	frequent := func(p string) bool { return len(seenIn[p]) >= MinRelabelFiles }
	uf := newUnionFind()
	var pure []*Hunk
	for _, f := range files {
		for _, h := range f.hunks {
			if ps, ok := pairs[h]; ok && all(ps, frequent) {
				pure = append(pure, h)
				joinPairs(uf, ps)
			}
		}
	}
	for _, h := range pure {
		h.Pairs = pairs[h]
		g := fo.add("relabel", uf.find(h.Pairs[0]), h)
		g.Pairs = appendNew(g.Pairs, h.Pairs...)
	}
	fo.labelRelabels(seenIn)
}

// candidatePairs diffs every unclaimed hunk into its replacement pairs and
// records the files each pair is made in.
func candidatePairs(files []*fileInfo) (map[*Hunk][]string, map[string]map[string]bool) {
	pairs := map[*Hunk][]string{}
	seenIn := map[string]map[string]bool{}
	for _, f := range files {
		for _, h := range f.hunks {
			if h.Owner != "" {
				continue
			}
			ps, ok := pairsOf(h)
			if !ok {
				continue
			}
			pairs[h] = ps
			for _, p := range ps {
				addTo(seenIn, p, f.path)
			}
		}
	}
	return pairs, seenIn
}

// joinPairs puts a pure hunk's pairs in one fold, with every other pair
// that renames to the same term.
func joinPairs(uf *unionFind, ps []string) {
	for _, p := range ps {
		uf.union(ps[0], p)
		uf.union(p, "→"+newSide(p))
	}
}

// addTo adds v to the set at m[k].
func addTo(m map[string]map[string]bool, k, v string) {
	if m[k] == nil {
		m[k] = map[string]bool{}
	}
	m[k][v] = true
}

// labelRelabels names each relabel fold after its most widespread pair.
func (fo *folder) labelRelabels(seenIn map[string]map[string]bool) {
	for _, g := range fo.folds {
		if g.Kind != "relabel" {
			continue
		}
		sort.SliceStable(g.Pairs, func(i, j int) bool {
			a, b := len(seenIn[g.Pairs[i]]), len(seenIn[g.Pairs[j]])
			return a > b || a == b && g.Pairs[i] < g.Pairs[j]
		})
		g.Label = clipWords(g.Pairs[0], 5)
	}
}

func newSide(p string) string {
	if i := strings.Index(p, " → "); i >= 0 {
		return p[i+len(" → "):]
	}
	return p
}

func all(ps []string, ok func(string) bool) bool {
	for _, p := range ps {
		if !ok(p) {
			return false
		}
	}
	return len(ps) > 0
}

func appendNew(list []string, xs ...string) []string {
	for _, x := range xs {
		found := false
		for _, y := range list {
			if y == x {
				found = true
				break
			}
		}
		if !found {
			list = append(list, x)
		}
	}
	return list
}

// pairsOf diffs a hunk's tokens and returns its replacements as
// "old → new". Change runs separated by a single equal word are merged
// ("Admin Manager" → "Listings Admin" is one pair); punctuation splits
// them, so an argument added after "(" stays an insertion. ok is false when the
// hunk has an edit that is not a word replacement: a pure insertion or
// deletion, or punctuation only.
func pairsOf(h *Hunk) ([]string, bool) {
	a, b := h.oldToks, h.newToks
	if len(a) == 0 || len(b) == 0 || len(a)+len(b) > maxPairTokens {
		return nil, false
	}
	ops, ok := textdiff.Ops(hashTokens(a), hashTokens(b))
	if !ok {
		return nil, false
	}
	var out []string
	var del, ins []string
	ai, bi := 0, 0
	flush := func() bool {
		if len(del) == 0 && len(ins) == 0 {
			return true
		}
		if len(del) == 0 || len(ins) == 0 || !hasWord(del) && !hasWord(ins) {
			return false
		}
		out = appendNew(out, strings.Join(del, " ")+" → "+strings.Join(ins, " "))
		del, ins = nil, nil
		return true
	}
	for i, op := range ops {
		switch op {
		case 'd':
			del = append(del, a[ai])
			ai++
		case 'i':
			ins = append(ins, b[bi])
			bi++
		default:
			if (len(del) > 0 || len(ins) > 0) && i+1 < len(ops) && ops[i+1] != 'e' && identRe.MatchString(a[ai]) {
				del, ins = append(del, a[ai]), append(ins, b[bi])
			} else if !flush() {
				return nil, false
			}
			ai++
			bi++
		}
	}
	if !flush() {
		return nil, false
	}
	return out, len(out) > 0
}

func hasWord(ts []string) bool {
	for _, t := range ts {
		if identRe.MatchString(t) {
			return true
		}
	}
	return false
}

func hashTokens(ts []string) []uint64 {
	out := make([]uint64, len(ts))
	for i, t := range ts {
		h := fnv.New64a()
		h.Write([]byte(t))
		out[i] = h.Sum64()
	}
	return out
}

// verifyPure re-diffs every relabel hunk and counts the ones with an edit
// outside their fold's pairs.
func verifyPure(folds []*Group, hunks map[string]*Hunk) int {
	bad := 0
	for _, g := range folds {
		if g.Kind != "relabel" {
			continue
		}
		allowed := map[string]bool{}
		for _, p := range g.Pairs {
			allowed[p] = true
		}
		pure := true
		for _, id := range g.Hunks {
			ps, ok := pairsOf(hunks[id])
			if !ok || !all(ps, func(p string) bool { return allowed[p] }) {
				bad++
				pure = false
			}
		}
		g.Pure = &pure
	}
	return bad
}

// docsFold claims the hunks of documentation and build files (manifests,
// lockfiles) that nothing else claimed.
func (fo *folder) docsFold(files []*fileInfo) {
	kinds := map[model.FileClass][2]string{model.ClassDocs: {"docs", "documentation"}, model.ClassBuild: {"build", "build files"}}
	for _, f := range files {
		k, ok := kinds[f.fc.Class]
		for _, h := range f.hunks {
			if ok && h.Owner == "" {
				fo.add(k[0], k[1], h)
			}
		}
	}
}

func clipWords(s string, n int) string {
	w := strings.Fields(s)
	if len(w) <= n {
		return s
	}
	return strings.Join(w[:n], " ") + "…"
}

// unionFind is a string union-find with deterministic roots (the smallest
// member).
type unionFind struct{ parent map[string]string }

func newUnionFind() *unionFind { return &unionFind{parent: map[string]string{}} }

func (u *unionFind) find(x string) string {
	p, ok := u.parent[x]
	if !ok {
		u.parent[x] = x
		return x
	}
	if p == x {
		return x
	}
	r := u.find(p)
	u.parent[x] = r
	return r
}

func (u *unionFind) union(a, b string) {
	ra, rb := u.find(a), u.find(b)
	if ra == rb {
		return
	}
	if rb < ra {
		ra, rb = rb, ra
	}
	u.parent[rb] = ra
}
