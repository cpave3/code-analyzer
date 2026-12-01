package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Relaxation is a setting of a configuration file that makes CodeEval
// report less than its built-in defaults do.
type Relaxation struct {
	// Key names the setting and its value, never a line, so a change that
	// relaxes a setting further shows a new relaxation.
	Key string
	// Path is where the setting is in the file (JSON object keys), and
	// Value, when set, the string in the list at Path; see Line.
	Path    []string
	Value   string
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
		out = append(out, Relaxation{"exclude|" + g, []string{"exclude"}, g, "excludes " + g + " from analysis (exclude)"})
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
	return Relaxation{"accept|" + a.Detector + "|" + a.Path + "|" + a.Symbol, []string{"judgement", "accept"}, "",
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
	path, value := strings.Split(e.from, "."), strings.TrimPrefix(e.name, JudgementCategory+"/") // a disable list
	if e.from == "rules" {
		path, value = []string{"rules", e.name}, ""
	}
	which := ""
	if !all {
		which = " for " + strings.Join(weakened, ", ")
	}
	msg := fmt.Sprintf("turns %s off%s (%s)", e.name, which, e.from)
	if e.level != Off {
		msg = fmt.Sprintf("lowers %s from %s to %s%s (%s)", e.name, def, e.level, which, e.from)
	}
	return Relaxation{e.from + "|" + e.name + "|" + string(e.level), path, value, msg}, true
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
	if c.Complexity.BlockNewAbove != 0 { // derived from hotspotCognitive unless set
		ts = append(ts, threshold{"complexity.blockNewAbove", f(c.Complexity.NewAbove()), f(d.Complexity.NewAbove()), true})
	}
	if c.Complexity.BlockGrowth != 0 {
		ts = append(ts, threshold{"complexity.blockGrowth", f(c.Complexity.Growth()), f(d.Complexity.Growth()), true})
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
		out = append(out, Relaxation{fmt.Sprintf("threshold|%s|%g", t.name, t.value), strings.Split(t.name, "."), "",
			fmt.Sprintf("%s %s from %g to %g, so less is reported", dir, t.name, t.def, t.value)})
	}
	return out
}

// Line is the 1-based line of a setting in a JSON document: of the key at
// path, or with value, of that string in the list at path. It is 1 when
// the document has no such setting or is not valid JSON.
func Line(data []byte, path []string, value string) int {
	w := setting{path, value}
	if off, ok := w.inValue(json.NewDecoder(bytes.NewReader(data)), nil); ok {
		return bytes.Count(data[:off], []byte("\n")) + 1
	}
	return 1
}

// setting is what Line looks for: the key at path, or value in the list
// at path.
type setting struct {
	path  []string
	value string
}

// inValue reads one JSON value at path cur and returns the offset just
// past the setting, if the value holds it.
func (w setting) inValue(dec *json.Decoder, cur []string) (int64, bool) {
	switch tok, _ := dec.Token(); tok {
	case json.Delim('{'):
		return w.inObject(dec, cur)
	case json.Delim('['):
		return w.inList(dec, cur)
	}
	return 0, false
}

func (w setting) inObject(dec *json.Decoder, cur []string) (int64, bool) {
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return 0, false
		}
		at := append(slices.Clip(cur), fmt.Sprint(key))
		if w.value == "" && slices.Equal(at, w.path) {
			return dec.InputOffset(), true
		}
		if off, ok := w.inValue(dec, at); ok {
			return off, true
		}
	}
	dec.Token() // }
	return 0, false
}

func (w setting) inList(dec *json.Decoder, cur []string) (int64, bool) {
	listed := w.value != "" && slices.Equal(cur, w.path)
	for dec.More() {
		if !listed {
			if off, ok := w.inValue(dec, cur); ok {
				return off, true
			}
			continue
		}
		v, err := dec.Token()
		if err != nil {
			return 0, false
		}
		if v == w.value {
			return dec.InputOffset(), true
		}
	}
	dec.Token() // ]
	return 0, false
}
