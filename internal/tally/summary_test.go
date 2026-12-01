package tally

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cameron/code-evaluator/internal/config"
)

var summaryChecks = []config.Check{{Name: "lost-errors/log-and-continue", Default: config.Advisory}, {Name: "dead-code/unused-import", Default: config.Gate},
	{Name: "judgement/thin-wrapper", Default: config.Advisory}, {Name: "debt/complexity", Default: config.On}}

// noisy: raised in 10 sessions, never fixed; promoted: an advisory rule
// fixed every time; judged: down-voted from 3 sessions; gate: fixed every
// time but already a gate.
func summaryInput() ([]Vote, []Run) {
	var runs []Run
	for i := range 10 {
		s := fmt.Sprint("s", i)
		at := fmt.Sprintf("2026-11-%02dT10:00:00Z", i+1)
		runs = append(runs, Run{Session: s, Time: at, Base: "b", Raised: items("debt/complexity:cog:f:F")})
		if i < 5 {
			runs = append(runs,
				Run{Session: s, Time: at, Base: "b", Raised: items("lost-errors/log-and-continue:f|k", "dead-code/unused-import:f|i")},
				Run{Session: s, Time: at, Base: "b", Raised: items("debt/complexity:cog:f:F")})
		}
	}
	votes := []Vote{
		{Check: "judgement/thin-wrapper", Vote: Down, Reason: "old", Session: "a", Time: "2026-11-01T00:00:00Z"},
		{Check: "judgement/thin-wrapper", Vote: Down, Reason: "same | time, earlier line", Session: "b", Time: "2026-11-03T00:00:00Z"},
		{Check: "judgement/thin-wrapper", Vote: Down, Reason: "newest\nline", Session: "c", Time: "2026-11-03T00:00:00Z"},
		{Check: "judgement/thin-wrapper", Vote: Down, Reason: "no session", Time: "2026-10-01T00:00:00Z"},
		{Check: "lost-errors/log-and-continue", Vote: Up, Reason: "real", Session: "a", Time: "2026-11-02T00:00:00Z"},
	}
	return votes, runs
}

func TestSummarize(t *testing.T) {
	votes, runs := summaryInput()
	s := Summarize(votes, runs, time.Time{}, summaryChecks)
	var rows []string
	for _, r := range s.Checks {
		rows = append(rows, fmt.Sprintf("%s %d/%d/%d/%d up%d down%d sessions%d %q", r.Check, r.Raised, r.Fixed, r.Kept, r.Suppressed, r.Up, r.Down, r.Sessions, r.Reasons))
	}
	want := []string{
		`debt/complexity 10/0/10/0 up0 down0 sessions0 []`,
		`dead-code/unused-import 5/5/0/0 up0 down0 sessions0 []`,
		`lost-errors/log-and-continue 5/5/0/0 up1 down0 sessions1 ["real"]`,
		`judgement/thin-wrapper 0/0/0/0 up0 down4 sessions3 ["newest\nline" "same | time, earlier line"]`,
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	var sg []string
	for _, x := range s.Suggestions {
		sg = append(sg, x.Check+": "+x.Rules+": "+x.Reason)
	}
	wantSg := []string{
		`debt/complexity: "rules": {"debt/complexity": "off"}: raised 10 times and never fixed (threshold 10)`,
		`lost-errors/log-and-continue: "rules": {"lost-errors/log-and-continue": "gate"}: advisory by default, raised 5 times and fixed every time (threshold 5): consider promoting it to gate`,
		`judgement/thin-wrapper: "rules": {"judgement/thin-wrapper": "off"}: down votes from 3 sessions and no up votes (threshold 3)`,
	}
	if strings.Join(sg, "\n") != strings.Join(wantSg, "\n") {
		t.Errorf("suggestions:\n%s\nwant:\n%s", strings.Join(sg, "\n"), strings.Join(wantSg, "\n"))
	}
	var md strings.Builder
	WriteMarkdown(&md, s)
	if !strings.Contains(md.String(), "| `judgement/thin-wrapper` | 0 | 0 | 0 | 0 | 0 | 4 | 3 | newest line; same \\| time, earlier line |") {
		t.Errorf("markdown:\n%s", md.String())
	}
	// Since: only what was recorded from then on.
	late := Summarize(votes, runs, time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), summaryChecks)
	if late.Since != "2026-11-03T00:00:00Z" || late.Checks[0].Raised != 8 || len(late.Suggestions) != 0 {
		t.Errorf("since: %+v", late)
	}
}
