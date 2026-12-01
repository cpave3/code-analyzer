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
	s := Summarize(votes, runs, Since{}, summaryChecks)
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
		`lost-errors/log-and-continue: "rules": {"lost-errors/log-and-continue": "gate"}: advisory by default, raised 5 times and fixed every time (threshold 5)`,
		`judgement/thin-wrapper: "rules": {"judgement/thin-wrapper": "off"}: down votes from 3 sessions and no up votes (threshold 3)`,
	}
	if strings.Join(sg, "\n") != strings.Join(wantSg, "\n") {
		t.Errorf("suggestions:\n%s\nwant:\n%s", strings.Join(sg, "\n"), strings.Join(wantSg, "\n"))
	}
	var md strings.Builder
	WriteMarkdown(&md, s)
	if !strings.Contains(md.String(), "| `judgement/thin-wrapper` | 0 | 0 | 0 | 0 | 0 | 0 | 4 | 3 | newest line; same \\| time, earlier line |") {
		t.Errorf("markdown:\n%s", md.String())
	}
	// Since: only what was recorded from then on.
	late := Summarize(votes, runs, Since{time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC), "2026-11-03"}, summaryChecks)
	if late.Since != "2026-11-03" || late.Checks[0].Raised != 8 || len(late.Suggestions) != 0 {
		t.Errorf("since: %+v", late)
	}
}

// A cutoff keeps its precision: a vote at 10:00:00 is before 10:00:00.5,
// and the cutoff is reported as it was given.
func TestSinceKeepsPrecision(t *testing.T) {
	cut, _ := time.Parse(time.RFC3339, "2026-12-01T10:00:00.500Z")
	votes := []Vote{{Check: "c/a", Vote: Up, Reason: "before", Time: "2026-12-01T10:00:00Z"}, {Check: "c/b", Vote: Up, Reason: "after", Time: "2026-12-01T10:00:01Z"}}
	s := Summarize(votes, nil, Since{cut, "2026-12-01T10:00:00.500Z"}, nil)
	if len(s.Checks) != 1 || s.Checks[0].Check != "c/b" || s.Since != "2026-12-01T10:00:00.500Z" {
		t.Errorf("%+v", s)
	}
}

// Items not rechecked count for no suggestion: ten raised, five of them
// not rechecked, is five decided.
func TestSuggestionsLeaveOutItemsNotRechecked(t *testing.T) {
	if _, ok := suggest(Row{Check: "debt/complexity", Raised: 10, Kept: 5, NotRechecked: 5}, config.On); ok {
		t.Error("five decided items suggested off")
	}
	if sg, ok := suggest(Row{Check: "lost-errors/log-and-continue", Raised: 7, Fixed: 5, NotRechecked: 2}, config.Advisory); !ok || !strings.Contains(sg.Reason, "raised 5 times and fixed every time") {
		t.Errorf("five fixed of five decided: %+v %v", sg, ok)
	}
}
