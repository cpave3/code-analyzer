package tally

import (
	"fmt"
	"strings"
	"testing"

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
	want := "[{debt/architecture cycle:a } {dead-code/x f.go|k } {judgement/thin-wrapper f.go|S j-1} {judgement/moved-code f.go|S j-1}] [{dead-code/x h.go|k2 } {judgement/thin-wrapper g.go|T }]"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
