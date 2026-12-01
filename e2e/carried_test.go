package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// checked runs check on a fixture change and decodes it.
func checked(t *testing.T, scenario, base, target string, extra ...string) (scorev2.CheckReport, run) {
	t.Helper()
	r := cli(t, append([]string{"check", "--repo", repos[scenario], "--base", base, "--target", target, "--format", "json", "--no-cache"}, extra...)...)
	var ck scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil {
		t.Fatalf("%s %s: %v\n%s", scenario, target, err, r.stderr)
	}
	return ck, r
}

// What scoring/v1 stated about a change that v2 states too: a changed file
// with syntax errors is named as not reliably measured, and test churn is
// context.
func TestCheckStatesSyntaxErrorsAndTestChurn(t *testing.T) {
	ck, _ := checked(t, "edge", "base", "parse-error")
	if strings.Join(ck.Size.SyntaxErrorFiles, ",") != "util/util.go" || ck.Size.ChangedTestFiles != 0 {
		t.Errorf("parse error: %+v", ck.Size)
	}
	md := cli(t, "check", "--repo", repos["edge"], "--base", "base", "--target", "parse-error", "--no-cache").stdout
	if !strings.Contains(md, "- **Not reliably measured:** util/util.go: syntax errors") {
		t.Errorf("markdown:\n%s", md)
	}
	ck, _ = checked(t, "complexity", "base", "good")
	if ck.Size.ChangedTestFiles != 1 || ck.Size.ChangedTestLines == 0 || len(ck.Size.SyntaxErrorFiles) != 0 {
		t.Errorf("test churn: %+v", ck.Size)
	}
	if ck, _ = checked(t, "edge", "base", "mixed"); ck.Size.ChangedTestFiles != 0 || len(ck.Size.SyntaxErrorFiles) != 0 {
		t.Errorf("neither: %+v", ck.Size)
	}
}
