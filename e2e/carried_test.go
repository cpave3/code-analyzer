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

// What scoring/v1's scope and dependencies analyzers listed for a reviewer,
// check lists too: exported API added, removed (with the files that used
// it), renamed or re-signed, and internal dependencies added or removed.
// Information only: none of it fails a check.
func TestCheckListsAPIAndDependencyChanges(t *testing.T) {
	ck, r := checked(t, "layering", "base", "bad")
	if len(ck.API) != 1 || ck.API[0].Change != "added" || ck.API[0].Symbol != "Store.Dump" ||
		len(ck.Dependencies) != 1 || ck.Dependencies[0] != (scorev2.DependencyChange{Change: "added", Language: "go", From: "internal/store", To: "internal/cli", Location: ck.Dependencies[0].Location}) ||
		ck.Dependencies[0].Location.File != "internal/store/dump.go" || r.code != 0 {
		t.Errorf("layering bad: %+v %+v exit %d", ck.API, ck.Dependencies, r.code)
	}
	if ck, _ = checked(t, "cycle", "base", "decouple"); len(ck.Dependencies) != 1 || ck.Dependencies[0].Change != "removed" || ck.Dependencies[0].From != "a" {
		t.Errorf("decouple: %+v", ck.Dependencies)
	}
	ck, _ = checked(t, "edge", "base", "added-deleted")
	var got []string
	for _, a := range ck.API {
		got = append(got, a.Change+" "+a.Symbol)
	}
	if strings.Join(got, ", ") != "added Classify, removed Legacy" || ck.API[1].Location.File == "" {
		t.Errorf("added-deleted: %+v", ck.API)
	}
	md := cli(t, "check", "--repo", repos["layering"], "--base", "base", "--target", "bad", "--no-cache").stdout
	if !strings.Contains(md, "- **Exported API:** added `Store.Dump`") || !strings.Contains(md, "- **Dependencies:** added internal/store → internal/cli") {
		t.Errorf("markdown:\n%s", md)
	}
	if ck, _ = checked(t, "layering", "base", "bad", "--path", "internal/api"); len(ck.API)+len(ck.Dependencies) != 0 {
		t.Errorf("out of scope: %+v %+v", ck.API, ck.Dependencies)
	}
}
