package config

import (
	"fmt"
	"strings"
)

// Relaxation is a setting of a configuration file that makes CodeEval
// report less than its built-in defaults do.
type Relaxation struct {
	// Key names the setting and its value, never a line, so a change that
	// relaxes a setting further shows a new relaxation.
	Key string
	// Needle is text to find the setting's line by.
	Needle  string
	Message string
}

// Relaxations lists what c's files set below the built-in defaults: a check
// turned off or set below its default level (checks gives the defaults; see
// Checks), a threshold moved in the direction that reports less, an
// excluded path and an accepted judgement pattern.
func (c *Config) Relaxations(checks []Check) []Relaxation {
	var out []Relaxation
	for _, e := range c.entries {
		if r, ok := c.relaxed(e, checks); ok {
			out = append(out, r)
		}
	}
	out = append(out, c.relaxedThresholds()...)
	for _, g := range c.Exclude {
		out = append(out, Relaxation{"exclude|" + g, `"` + g + `"`, "excludes " + g + " from analysis (exclude)"})
	}
	for _, a := range c.Judgement.Accept {
		out = append(out, a.relaxation())
	}
	return out
}

// relaxation says what an accepted pattern keeps out of the questions.
func (a AcceptedPattern) relaxation() Relaxation {
	what := "every judgement item"
	if a.Detector != "" {
		what = "judgement/" + a.Detector + " items"
	}
	var where []string
	if a.Path != "" {
		where = append(where, "path "+a.Path)
	}
	if a.Symbol != "" {
		where = append(where, "symbol "+a.Symbol)
	}
	return Relaxation{"accept|" + a.Detector + "|" + a.Path + "|" + a.Symbol, `"accept"`,
		fmt.Sprintf("accepts %s matching %s (judgement.accept, reason: %q)", what, strings.Join(where, " and "), a.Reason)}
}

// rank orders levels by how much they report.
func rank(l Level) int {
	switch l {
	case Off:
		return 0
	case Advisory:
		return 1
	}
	return 2 // gate, on
}

// relaxed is the relaxation an entry makes: the checks it decides the level
// of (a name, or the checks of a category no name of theirs overrides) that
// it sets off or below their default. An entry every such check is shadowed
// from, or that weakens none, relaxes nothing; a category that weakens only
// some of its checks names them.
func (c *Config) relaxed(e entry, checks []Check) (Relaxation, bool) {
	def, all := Level(""), true
	var weakened []string
	for _, ch := range checks {
		if ch.Name != e.name && Category(ch.Name) != e.name {
			continue
		}
		if w, ok := c.winner(ch.Name); !ok || w.name != e.name || w.layer != e.layer || rank(e.level) >= rank(ch.Default) {
			all = false
			continue
		}
		weakened = append(weakened, ch.Name)
		if def == "" || rank(ch.Default) > rank(def) {
			def = ch.Default
		}
	}
	if len(weakened) == 0 {
		return Relaxation{}, false
	}
	needle := `"` + strings.TrimPrefix(e.name, JudgementCategory+"/") + `"`
	if e.from == "rules" {
		needle = `"` + e.name + `"`
	}
	which := ""
	if !all {
		which = " for " + strings.Join(weakened, ", ")
	}
	msg := fmt.Sprintf("turns %s off%s (%s)", e.name, which, e.from)
	if e.level != Off {
		msg = fmt.Sprintf("lowers %s from %s to %s%s (%s)", e.name, def, e.level, which, e.from)
	}
	return Relaxation{e.from + "|" + e.name + "|" + string(e.level), needle, msg}, true
}

// threshold is a configured value, its default, and which way reports less.
type threshold struct {
	name       string
	value, def float64
	higherLess bool // a higher value reports less
}

// relaxedThresholds are the thresholds set in the direction that reports
// less than the defaults.
func (c *Config) relaxedThresholds() []Relaxation {
	d, j, dj := Default(), c.Judgement, Judgement{}
	f := func(v int) float64 { return float64(v) }
	ts := []threshold{
		{"complexity.hotspotCognitive", f(c.Complexity.HotspotCognitive), f(d.Complexity.HotspotCognitive), true},
		{"complexity.maxParameters", f(c.Complexity.MaxParameters), f(d.Complexity.MaxParameters), true},
		{"complexity.maxLines", f(c.Complexity.MaxLines), f(d.Complexity.MaxLines), true},
		{"complexity.degradeAt", f(c.Complexity.DegradeAt), f(d.Complexity.DegradeAt), true},
		{"complexity.significantDegradeAt", f(c.Complexity.SignificantDegradeAt), f(d.Complexity.SignificantDegradeAt), true},
		{"duplication.minTokens", f(c.Duplication.MinTokens), f(d.Duplication.MinTokens), true},
		{"duplication.nearThreshold", c.Duplication.NearThreshold, d.Duplication.NearThreshold, true},
		{"duplication.degradeAt", f(c.Duplication.DegradeAt), f(d.Duplication.DegradeAt), true},
		{"duplication.significantDegradeAt", f(c.Duplication.SignificantDegradeAt), f(d.Duplication.SignificantDegradeAt), true},
		{"scope.formattingOnlyChurnAt", f(c.Scope.FormattingOnlyChurnAt), f(d.Scope.FormattingOnlyChurnAt), true},
		{"judgement.thinWrapper.maxStatements", f(j.ThinWrapper.Statements()), f(dj.ThinWrapper.Statements()), false},
		{"judgement.thinWrapper.maxTokens", f(j.ThinWrapper.Tokens()), f(dj.ThinWrapper.Tokens()), false},
		{"judgement.unrelatedTuple.minResults", f(j.UnrelatedTuple.Limit()), f(dj.UnrelatedTuple.Limit()), true},
		{"judgement.literalCheckLoop.minChecks", f(j.LiteralCheckLoop.Limit()), f(dj.LiteralCheckLoop.Limit()), true},
		{"judgement.movedCode.similarity", j.MovedCode.Threshold(), dj.MovedCode.Threshold(), true},
		{"judgement.movedCode.minTokens", f(j.MovedCode.Smallest()), f(dj.MovedCode.Smallest()), true},
	}
	var out []Relaxation
	for _, t := range ts {
		if t.value == t.def || (t.value > t.def) != t.higherLess {
			continue
		}
		dir := "raises"
		if !t.higherLess {
			dir = "lowers"
		}
		name := t.name[strings.LastIndex(t.name, ".")+1:]
		out = append(out, Relaxation{fmt.Sprintf("threshold|%s|%g", t.name, t.value), `"` + name + `"`,
			fmt.Sprintf("%s %s from %g to %g, so less is reported", dir, t.name, t.def, t.value)})
	}
	return out
}
