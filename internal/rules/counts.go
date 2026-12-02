package rules

// Counts is count(f) for the file, cached by content under key: identifier
// counts and other per-file tallies cross-file rules sum.
func (f *File) Counts(key string, count func(*File) map[string]int) map[string]int {
	return f.Memo(key, func() any { return count(f) }).(map[string]int)
}

// SumCounts sums a per-file tally over the context's files, once per run.
func (c *Context) SumCounts(key string, per func(*File) map[string]int) map[string]int {
	return c.Memo(key, func() any {
		out := map[string]int{}
		for _, f := range c.Files {
			for k, v := range per(f) {
				out[k] += v
			}
		}
		return out
	}).(map[string]int)
}
