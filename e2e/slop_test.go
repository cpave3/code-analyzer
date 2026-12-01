package e2e

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/rules"
)

// slopFindings are the findings base → target introduced, as
// "rule file:line".
func slopFindings(t *testing.T, target string, rule string) []string {
	t.Helper()
	r := cli(t, "defects", "--repo", repos["slop"], "--base", "base", "--target", target, "--rule", rule, "--format", "json", "--no-cache")
	var rep rules.Report
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatalf("decode: %v\n%s", err, r.stdout)
	}
	var out []string
	for _, f := range rep.Findings {
		out = append(out, f.Rule+" "+f.File+":"+strconv.Itoa(f.Line))
	}
	slices.Sort(out)
	return out
}

func TestSlopComments(t *testing.T) {
	want := []string{
		"comments/change-narration order/order.go:14",
		"comments/change-narration web/src/total.ts:8",
		"comments/restates-code order/order.go:20",
		"comments/restates-code web/src/total.ts:13",
	}
	if got := slopFindings(t, "bad", "comments"); !slices.Equal(got, want) {
		t.Errorf("comment findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	r := cli(t, "analyze", "--repo", repos["slop"], "--base", "base", "--target", "bad", "--checks", "quick", "--no-cache")
	head, _, _ := strings.Cut(r.stdout, "## Summary")
	if r.code != 0 || strings.Count(head, ". Rewrite or delete the comment: ") != 4 {
		t.Errorf("advisory, never failing; each comment is an action (exit %d):\n%s", r.code, head)
	}
}

func TestSlopStubs(t *testing.T) {
	want := []string{"incomplete/stub-body order/order.go:25", "incomplete/stub-body web/src/total.ts:17"}
	if got := slopFindings(t, "bad", "incomplete"); !slices.Equal(got, want) {
		t.Errorf("stub findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	r := cli(t, "analyze", "--repo", repos["slop"], "--base", "base", "--target", "bad", "--checks", "quick", "--no-cache")
	head, _, _ := strings.Cut(r.stdout, "## Summary")
	if r.code != 0 || !strings.Contains(head, "1. Implement or remove: `Refund` is a stub") {
		t.Errorf("a stub is an action, before comments, and never fails (exit %d):\n%s", r.code, head)
	}
}
