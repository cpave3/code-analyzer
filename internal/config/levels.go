package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Level is how a named check is applied.
type Level string

// Levels. Defect rules take off, advisory or gate; judgement detectors off
// or advisory (they must never fail a check); debt components off or on.
const (
	Off      Level = "off"
	Advisory Level = "advisory"
	Gate     Level = "gate"
	On       Level = "on"
)

// Categories of the checks that are not defect rules: judgement/<detector>
// and debt/<component>.
const (
	JudgementCategory = "judgement"
	DebtCategory      = "debt"
)

// Debt components (scoring/v2).
const (
	DebtComplexity   = "complexity"
	DebtParameters   = "parameters"
	DebtLength       = "length"
	DebtDuplication  = "duplication"
	DebtArchitecture = "architecture"
)

// DebtComponents lists the debt components in report order.
var DebtComponents = []string{DebtComplexity, DebtParameters, DebtLength, DebtDuplication, DebtArchitecture}

// Check is a named check and its default level.
type Check struct {
	Name    string
	Default Level
}

// Checks is every named check: the defect rules given (by the rule
// registry, which this package cannot import), then judgement/<detector>
// and debt/<component>.
func Checks(defects []Check) []Check {
	out := append([]Check{}, defects...)
	for _, d := range slices.Sorted(slices.Values(judgeDetectors)) {
		out = append(out, Check{JudgementCategory + "/" + d, Advisory})
	}
	for _, c := range DebtComponents {
		out = append(out, Check{DebtCategory + "/" + c, On})
	}
	return out
}

// Category is the part of a check's name before its first slash; a
// category's own name is its category.
func Category(name string) string {
	c, _, _ := strings.Cut(name, "/")
	return c
}

// allowed lists the levels a check (or category) may be set to.
func allowed(name string) []Level {
	switch Category(name) {
	case JudgementCategory:
		return []Level{Off, Advisory}
	case DebtCategory:
		return []Level{Off, On}
	}
	return []Level{Off, Advisory, Gate}
}

// entry is one setting of a check or category in one configuration file.
type entry struct {
	name  string
	level Level
	layer int    // index into Config.files
	from  string // rules | defects.disable | judgement.disable
}

// addSettings records the levels one file sets. A file's disable lists
// replace those of the files below it, as the lists themselves do; its
// rules entries replace theirs name by name.
func (c *Config) addSettings(f *Config, layer int) error {
	mine, err := settingsOf(f, layer)
	if err != nil {
		return err
	}
	c.entries = slices.DeleteFunc(c.entries, func(e entry) bool {
		return e.from == "defects.disable" && f.Defects.Disable != nil || e.from == "judgement.disable" && f.Judgement.Disable != nil
	})
	c.entries = append(c.entries, mine...)
	return nil
}

// settingsOf lists the levels one file sets. Within one file a name may not
// get two different levels.
func settingsOf(f *Config, layer int) ([]entry, error) {
	var out []entry
	for _, n := range f.Defects.Disable {
		out = append(out, entry{n, Off, layer, "defects.disable"})
	}
	for _, d := range f.Judgement.Disable {
		out = append(out, entry{JudgementCategory + "/" + d, Off, layer, "judgement.disable"})
	}
	for _, n := range slices.Sorted(maps.Keys(f.Rules)) {
		if lvl := Level(f.Rules[n]); !slices.Contains(allowed(n), lvl) {
			return nil, fmt.Errorf("rules: %q cannot be %q (use %s)", n, f.Rules[n], levelList(allowed(n)))
		}
		out = append(out, entry{n, Level(f.Rules[n]), layer, "rules"})
	}
	seen := map[string]entry{}
	for _, e := range out {
		if o, ok := seen[e.name]; ok && o.level != e.level {
			return nil, fmt.Errorf("%s is %s in %s but %s in %s", e.name, o.level, o.from, e.level, e.from)
		}
		seen[e.name] = e
	}
	return out, nil
}

// layeredLevels is the level each name the configuration addresses gets
// (see Setting), when that differs from what the merged fields would give
// read as one file; nil when they agree.
func (c *Config) layeredLevels() map[string]Level {
	got := winners(c.entries)
	merged, err := settingsOf(c, 0)
	if err == nil && maps.Equal(got, winners(merged)) {
		return nil
	}
	return got
}

// winners maps each name to the level its highest setting gives it.
func winners(entries []entry) map[string]Level {
	out := map[string]Level{}
	layer := map[string]int{}
	for _, e := range entries {
		if l, ok := layer[e.name]; !ok || e.layer > l {
			out[e.name], layer[e.name] = e.level, e.layer
		}
	}
	return out
}

func levelList(ls []Level) string {
	var s []string
	for _, l := range ls {
		s = append(s, `"`+string(l)+`"`)
	}
	return strings.Join(s, ", ")
}

// Setting is the level the configuration gives a check: the setting of its
// own name if there is one, else of its category, from the highest file
// that sets it. ok is false when no file addresses the check.
func (c *Config) Setting(name string) (lvl Level, from Origin, ok bool) {
	e, ok := c.winner(name)
	if !ok {
		return "", Origin{}, false
	}
	return e.level, c.files[e.layer], true
}

// winner is the entry that decides a check's level: the highest setting of
// its own name, else of its category.
func (c *Config) winner(name string) (entry, bool) {
	if c == nil {
		return entry{}, false
	}
	for _, key := range []string{name, Category(name)} {
		best := -1
		for i, e := range c.entries {
			if e.name == key && (best < 0 || e.layer > c.entries[best].layer) {
				best = i
			}
		}
		if best >= 0 {
			return c.entries[best], true
		}
	}
	return entry{}, false
}

// Level is a check's effective level: its setting, else def.
func (c *Config) Level(name string, def Level) Level {
	if l, _, ok := c.Setting(name); ok {
		return l
	}
	return def
}

// DebtOff reports whether a debt component is off.
func (c *Config) DebtOff(component string) bool {
	return c.Level(DebtCategory+"/"+component, On) == Off
}

// JudgementOff reports whether a judgement detector is off.
func (c *Config) JudgementOff(detector string) bool {
	return c.Level(JudgementCategory+"/"+detector, Advisory) == Off
}

// Validate checks every name the configuration sets a level for against
// the checks (see Checks) and their categories. An unknown name is an
// error naming the nearest known ones.
func (c *Config) Validate(checks []Check) error {
	known := map[string]bool{}
	var names []string
	for _, ch := range checks {
		for _, n := range []string{ch.Name, Category(ch.Name)} {
			if !known[n] {
				known[n] = true
				names = append(names, n)
			}
		}
	}
	for _, e := range c.entries {
		if !known[e.name] {
			return fmt.Errorf("%s: %s: unknown check %q; nearest: %s (`codeeval rules` lists them all)", c.files[e.layer], e.from, e.name, strings.Join(nearest(e.name, names, 3), ", "))
		}
	}
	return nil
}

// KnownCheck checks that name is one of checks, not a category: an unknown
// name is an error naming the nearest known ones, as in Validate.
func KnownCheck(name string, checks []Check) error {
	var names, in []string
	for _, ch := range checks {
		if ch.Name == name {
			return nil
		}
		names = append(names, ch.Name)
		if Category(ch.Name) == name {
			in = append(in, `"`+ch.Name+`"`)
		}
	}
	if len(in) > 0 {
		return fmt.Errorf("%q is a category; name one of its checks: %s", name, strings.Join(in, ", "))
	}
	return fmt.Errorf("unknown check %q; nearest: %s (`codeeval rules` lists them all)", name, strings.Join(nearest(name, names, 3), ", "))
}

// Resolved is a check's default and effective level, and what set it.
type Resolved struct {
	Name      string
	Default   Level
	Effective Level
	// Source is "default", or the file that set the level.
	Source string
}

// Resolve gives every check's effective level.
func (c *Config) Resolve(checks []Check) []Resolved {
	out := make([]Resolved, 0, len(checks))
	for _, ch := range checks {
		r := Resolved{Name: ch.Name, Default: ch.Default, Effective: ch.Default, Source: "default"}
		if l, from, ok := c.Setting(ch.Name); ok {
			r.Effective, r.Source = l, from.String()
		}
		out = append(out, r)
	}
	return out
}

// nearest returns the n names closest to s by edit distance.
func nearest(s string, names []string, n int) []string {
	type scored struct {
		name string
		d    int
	}
	var all []scored
	for _, name := range names {
		all = append(all, scored{name, distance(s, name)})
	}
	slices.SortFunc(all, func(a, b scored) int { return cmp.Or(cmp.Compare(a.d, b.d), strings.Compare(a.name, b.name)) })
	var out []string
	for _, x := range all[:min(n, len(all))] {
		out = append(out, `"`+x.name+`"`)
	}
	return out
}

// distance is the Levenshtein distance between a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			sub := prev[j-1]
			if a[i-1] != b[j-1] {
				sub++
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, sub)
		}
		prev = cur
	}
	return prev[len(b)]
}
