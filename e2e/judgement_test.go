package e2e

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// judged runs `check` on a fixture variant and decodes the report.
func judged(t *testing.T, scenario, target string, extra ...string) (scorev2.CheckReport, run) {
	t.Helper()
	args := append([]string{"check", "--repo", repos[scenario], "--base", "base", "--target", target, "--no-cache", "--format", "json", "--fail-on", "none"}, extra...)
	r := cli(t, args...)
	var c scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &c); err != nil {
		t.Fatalf("%s %s: %v\n%s", scenario, target, err, r.stderr)
	}
	return c, r
}

// signals lists a report's judgement items as "symbol detector", sorted.
func signals(c scorev2.CheckReport, only ...string) []string {
	out := []string{}
	if c.Judgement == nil {
		return out
	}
	for _, it := range c.Judgement.Items {
		for _, s := range it.Signals {
			if len(only) == 0 || only[0] == s.Detector {
				out = append(out, it.Symbol+" "+s.Detector)
			}
		}
	}
	sort.Strings(out)
	return out
}

func wantSignals(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

// A new private function with one caller, a tiny body and no test of its own.
func TestJudgementThinWrapper(t *testing.T) {
	c, _ := judged(t, "judgement-go", "positive")
	wantSignals(t, "go", signals(c, "thin-wrapper"), "trimmed thin-wrapper")
	for _, it := range c.Judgement.Items {
		if it.Symbol == "trimmed" && (it.File != "thin/thin.go" || it.StartLine != 23 || !strings.Contains(it.Signals[0].Detail, "Resume") ||
			it.Signals[0].Question != "Did this name add meaning, or only move a line?") {
			t.Errorf("an item names the code, the signal and the question: %+v", it)
		}
	}
	c, _ = judged(t, "judgement-ts", "positive")
	wantSignals(t, "typescript", signals(c, "thin-wrapper"), "trimmed thin-wrapper", "Store.key thin-wrapper", "tail thin-wrapper")
	for _, sc := range []string{"judgement-go", "judgement-ts"} {
		c, _ = judged(t, sc, "near-miss")
		wantSignals(t, sc+" near miss", signals(c, "thin-wrapper"))
	}
}

// Several values computed from nothing in common.
func TestJudgementUnrelatedTuple(t *testing.T) {
	c, _ := judged(t, "judgement-go", "positive")
	wantSignals(t, "go", signals(c, "unrelated-tuple"), "extras unrelated-tuple")
	c, _ = judged(t, "judgement-ts", "positive")
	wantSignals(t, "typescript", signals(c, "unrelated-tuple"), "extras unrelated-tuple", "tail unrelated-tuple")
	for _, sc := range []string{"judgement-go", "judgement-ts"} {
		c, _ = judged(t, sc, "near-miss")
		wantSignals(t, sc+" near miss", signals(c, "unrelated-tuple"))
	}
}
