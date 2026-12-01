package tally

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/judgement"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/scorev2"
)

func items(keys ...string) []Item {
	var out []Item
	for _, k := range keys {
		c, key, _ := strings.Cut(k, ":")
		out = append(out, Item{Check: c, Key: key})
	}
	return out
}

func TestOutcomes(t *testing.T) {
	runs := []Run{
		{Session: "A", Base: "b1", Raised: items("r:fixed", "r:kept", "r:muted", "r:moved", "r:back")},
		{Session: "B", Base: "x", Raised: items("r:fixed")}, // another session: its own last run
		{Session: "A", Base: "b1", Raised: items("r:kept", "r:moved"), Suppressed: items("r:muted", "r:back")},
		{Session: "A", Base: "b2", Raised: items("r:kept", "r:back")}, // the base moved on past "moved"
		{Session: "A", Base: "b2", Raised: items("r:kept")},           // "back" went away under b2
	}
	var got []string
	for _, o := range Outcomes(runs) {
		got = append(got, fmt.Sprintf("%s %s %s", o.Session, o.Item.Key, o.Outcome))
	}
	want := "A fixed fixed, A kept kept, A muted suppressed, A moved kept, A back fixed, B fixed kept"
	if strings.Join(got, ", ") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, ", "), want)
	}
}

// Items names each item by its check: debt factors by component, findings
// by rule, judgement items once per detector with their id; accepted items
// and suppressed findings are the suppressed list.
func TestItems(t *testing.T) {
	ck := &scorev2.CheckReport{Factors: []scorev2.Factor{{ID: "cycle:a", Kind: scorev2.KindCycle}},
		Judgement: &judgement.Section{
			Items:    []judgement.Item{{ID: "j-1", File: "f.go", Symbol: "S", Signals: []judgement.Signal{{Detector: "thin-wrapper"}, {Detector: "moved-code"}}}},
			Accepted: []judgement.Accepted{{Detector: "thin-wrapper", File: "g.go", Symbol: "T"}}}}
	d := &rules.Report{Findings: []rules.Finding{{Rule: "dead-code/x", File: "f.go", Key: "k"}}, Suppressed: []rules.Finding{{Rule: "dead-code/x", File: "h.go", Key: "k2"}}}
	raised, suppressed := Items(ck, d)
	got := fmt.Sprint(raised, suppressed)
	want := "[{debt/architecture cycle:a   } {dead-code/x f.go|k f.go  } {judgement/thin-wrapper f.go|S f.go  j-1} {judgement/moved-code f.go|S f.go  j-1}] [{dead-code/x h.go|k2 h.go  } {judgement/thin-wrapper g.go|T g.go  }]"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An item a later run did not evaluate is not fixed: a run of another tier
// that deferred its rule, of a scope without its file, or with another
// configuration leaves it "not rechecked"; a run that did evaluate it
// decides. Version 1 runs evaluated everything.
func TestOutcomesNeedARecheck(t *testing.T) {
	raised := func(check, file string) []Item { return []Item{{Check: check, Key: file + "|k", File: file}} }
	all := Run{V: 2, Session: "s", Base: "b", Checks: "all", Config: "c1", Raised: raised("dead-code/unused-private-function", "a/x.go")}
	all.Raised[0].Lang = "go"
	for name, c := range map[string]struct {
		later []Run
		want  string
	}{
		"quick defers the rule":    {[]Run{{V: 2, Session: "s", Base: "b", Checks: "quick", Config: "c1", Skipped: []string{"dead-code/unused-private-function"}}}, NotRechecked},
		"deferred in its language": {[]Run{{V: 2, Session: "s", Base: "b", Checks: "quick", Config: "c1", Skipped: []string{"dead-code/unused-private-function@go"}}}, NotRechecked},
		"deferred in another":      {[]Run{{V: 2, Session: "s", Base: "b", Checks: "quick", Config: "c1", Skipped: []string{"dead-code/unused-private-function@typescript"}}}, Fixed},
		"scope without the file":   {[]Run{{V: 2, Session: "s", Base: "b", Checks: "all", Config: "c1", Scope: []string{"b"}}}, NotRechecked},
		"rule off since":           {[]Run{{V: 2, Session: "s", Base: "b", Checks: "all", Config: "c2", Skipped: []string{"dead-code/unused-private-function"}}}, NotRechecked},
		"another configuration":    {[]Run{{V: 2, Session: "s", Base: "b", Checks: "all", Config: "c2"}}, NotRechecked},
		"rechecked later":          {[]Run{{V: 2, Session: "s", Base: "b", Checks: "quick", Config: "c1", Skipped: []string{"dead-code/unused-private-function"}}, {V: 2, Session: "s", Base: "b", Checks: "all", Config: "c1", Scope: []string{"a"}}}, Fixed},
		"base moved first":         {[]Run{{V: 2, Session: "s", Base: "b", Checks: "quick", Config: "c1", Skipped: []string{"dead-code/unused-private-function"}}, {V: 2, Session: "s", Base: "b2", Checks: "all", Config: "c1"}}, Kept},
		"version 1 run":            {[]Run{{V: 1, Session: "s", Base: "b"}}, Fixed},
	} {
		o := Outcomes(append([]Run{all}, c.later...))
		if len(o) != 1 || o[0].Outcome != c.want {
			t.Errorf("%s: %+v, want %s", name, o, c.want)
		}
	}
}

// A run's unevaluated checks: rules checked in no language, detectors off
// or absent, debt components off.
func TestUnevaluated(t *testing.T) {
	checks := []config.Check{{Name: "dead-code/a"}, {Name: "dead-code/b"}, {Name: "dead-code/c"}, {Name: "judgement/thin-wrapper"}, {Name: "judgement/moved-code"}, {Name: "debt/length"}, {Name: "debt/complexity"}}
	d := &rules.Report{Coverage: []rules.Coverage{{Rule: "dead-code/a", Language: "go", Status: "checked"}, {Rule: "dead-code/a", Language: "typescript", Status: "not_implemented"},
		{Rule: "dead-code/b", Language: "go", Status: rules.Deferred}}}
	ck := &scorev2.CheckReport{Judgement: &judgement.Section{Support: []judgement.Support{{Detector: "thin-wrapper"}, {Detector: "moved-code", Disabled: true}}}}
	ck.DebtOff = []string{"length"}
	if got := fmt.Sprint(Unevaluated(checks, ck, d)); got != "[dead-code/b dead-code/c judgement/moved-code debt/length dead-code/a@typescript]" {
		t.Errorf("unevaluated %s", got)
	}
}
