package textdiff

// Hunk is one contiguous edit: Old lines replaced by New lines. A pure
// insertion has an empty Old range (End < Start, Start the line after which
// it was inserted plus one); a pure deletion has an empty New range.
type Hunk struct {
	Old, New Range
}

// Hunks diffs two texts line by line and returns the paired hunks, in order.
// Approximate is set when the edit distance exceeded the budget; the one
// hunk then spans everything between the common prefix and suffix.
func Hunks(oldText, newText []byte) ([]Hunk, bool) {
	a, b := hashLines(SplitLines(oldText)), hashLines(SplitLines(newText))
	pre, suf := commonEnds(a, b)
	am, bm := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(am) == 0 && len(bm) == 0 {
		return nil, false
	}
	ops, ok := myers(am, bm)
	if !ok {
		return []Hunk{{Old: Range{pre + 1, pre + len(am)}, New: Range{pre + 1, pre + len(bm)}}}, true
	}
	return hunksOf(ops, pre), false
}

func commonEnds(a, b []uint64) (pre, suf int) {
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	return pre, suf
}

// hunksOf groups an edit script into hunks; ai and bi start after the
// common prefix.
func hunksOf(ops []byte, pre int) []Hunk {
	var out []Hunk
	ai, bi := pre, pre
	open := false
	for _, op := range ops {
		if op == 'e' {
			ai++
			bi++
			open = false
			continue
		}
		if !open {
			out = append(out, Hunk{Old: Range{ai + 1, ai}, New: Range{bi + 1, bi}})
			open = true
		}
		h := &out[len(out)-1]
		if op == 'd' {
			ai++
			h.Old.End = ai
		} else {
			bi++
			h.New.End = bi
		}
	}
	return out
}

// Ops diffs two sequences of hashes and returns the edit script ('e' equal,
// 'd' delete from a, 'i' insert from b), or ok=false past the edit budget.
func Ops(a, b []uint64) ([]byte, bool) { return myers(a, b) }
