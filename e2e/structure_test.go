package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// blocking runs check --fail-on structure and lists its blocking items as
// "case symbol-or-file".
func blocking(t *testing.T, repo, base, target string, wantCode int, extra ...string) []string {
	t.Helper()
	args := append([]string{"check", "--repo", repo, "--base", base, "--target", target, "--fail-on", "structure", "--no-cache", "--format", "json"}, extra...)
	r := cli(t, args...)
	var ck scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil || r.code != wantCode {
		t.Fatalf("%v: exit %d (want %d) %v %s", args, r.code, wantCode, err, r.stderr)
	}
	var out []string
	for _, b := range ck.Blocking {
		name := b.Location.Symbol
		if name == "" {
			name = b.Location.File
		}
		out = append(out, b.Case+" "+name)
	}
	return out
}

// fail-on structure fails on (a) an existing callable that grew as a
// hotspot, (c) a new structural clone and (d) a new dependency violation or
// cycle; a change that only moves or splits code passes.
func TestStructureCases(t *testing.T) {
	for _, c := range []struct {
		scenario, target string
		extra            []string
		code             int
		want             string
	}{
		{"rename", "wrapper", nil, 0, ""}, // one point on an existing hotspot: guidance
		{"rename", "wrapper", []string{"--config", writeConfig(t, `{"configVersion": 1, "complexity": {"blockGrowth": 1}}`)}, 3, "a Service.verifyPane"},
		{"complexity", "bad", nil, 3, "a Discount"},
		{"reuse", "bad", nil, 3, "c slugTag"},
		{"layering", "bad", []string{"--config", scenarios["layering"].Config}, 3, "d internal/store/dump.go"},
		{"cycle", "introduce", nil, 3, "d a, d b"},
		{"rename", "split", nil, 0, ""},
		{"complexity", "good", nil, 0, ""},
		{"layering", "bad", []string{"--config", writeConfig(t, `{"configVersion": 1, "architecture": {"rules": [{"name": "r", "from": "internal/store/**", "to": "internal/cli/**"}]}, "rules": {"debt/architecture": "off"}}`)}, 0, ""},
	} {
		got := strings.Join(blocking(t, repos[c.scenario], "base", c.target, c.code, c.extra...), ", ")
		if got != c.want {
			t.Errorf("%s/%s %v: %q, want %q", c.scenario, c.target, c.extra, got, c.want)
		}
	}
	// The default fail-on is unchanged and says nothing of blocking.
	r := cli(t, "check", "--repo", repos["rename"], "--base", "base", "--target", "wrapper", "--no-cache", "--format", "json")
	if strings.Contains(r.stdout, `"blocking"`) || !strings.Contains(r.stdout, `"failOn": "new-debt"`) {
		t.Errorf("default check: %d\n%s", r.code, r.stdout)
	}
}

// (b): a new callable fails above complexity.blockNewAbove, twice the
// hotspot threshold unless set; below it, it is guidance. A debt component
// that is off cannot fail.
func TestStructureNewCallables(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "go.mod", "module example.com/m\n\ngo 1.22\n", "init")
	write := func(cog int) {
		if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package m\n"+branchy("Big", cog)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wt := func(code int, extra ...string) string {
		args := append([]string{"analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--checks", "quick", "--debt-fail-on", "structure", "--no-cache"}, extra...)
		r := cli(t, args...)
		if r.code != code {
			t.Fatalf("%v: exit %d, want %d\n%s", args, r.code, code, r.stdout)
		}
		return r.stdout
	}
	write(31)
	md := wt(3)
	for _, want := range []string{"**FAIL: debt: fail-on structure: b: `Big` (new callable far above the threshold)**",
		"**Blocking** (fail-on structure)", "- (b) new callable far above the threshold: `Big` at b.go:", "new, cognitive complexity 31, above 30 for new code"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	if strings.Index(md, "**Blocking**") > strings.Index(md, "1. Simplify `Big`") {
		t.Errorf("blocking items come first in Do this first:\n%s", md)
	}
	wt(0, "--config", writeConfig(t, `{"configVersion": 1, "complexity": {"blockNewAbove": 40}}`))
	wt(0, "--config", writeConfig(t, `{"configVersion": 1, "rules": {"debt/complexity": "off"}}`))
	write(20)
	if md := wt(0); !strings.Contains(md, "**PASS**") || !strings.Contains(md, "Simplify `Big`") {
		t.Errorf("cognitive 20, new: passes with guidance:\n%s", md)
	}
	if r := cli(t, "analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--debt-fail-on", "sideways"); r.code != 2 || !strings.Contains(r.stderr, "structure") {
		t.Errorf("bad mode: %d %s", r.code, r.stderr)
	}
}

// gofile writes files into a repository's work tree.
func gofile(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// straight is a function of n straight-line statements.
func straight(name string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nfunc %s(x int) int {\n", name)
	for i := range n {
		fmt.Fprintf(&b, "\tx = x*%d + %d\n", i+3, i+1)
	}
	return b.String() + "\treturn x\n}\n"
}

// (c) and (d) follow what the change added: removing one clone (or
// violation) elsewhere in the same change does not cancel a new one, though
// the repository-wide net count is unchanged.
func TestStructureNewCloneOrViolationNotCancelled(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"d/small.go": "package d\n" + straight("SmallA", 20) + straight("SmallB", 20),
		"d/large.go": "package d\n" + straight("LargeA", 110)})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"d/small.go": "package d\n" + straight("SmallA", 20),
		"d/large.go": "package d\n" + straight("LargeA", 110) + straight("LargeB", 110)})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "swap a clone")
	if got := strings.Join(blocking(t, dir, "HEAD~1", "HEAD", 3), ", "); got != "c LargeA" {
		t.Errorf("a new clone, another removed: %q", got)
	}

	dir = t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	imp := func(pkg string) string {
		return "package store\n\nimport \"example.com/m/internal/" + pkg + "\"\n\nvar _ = " + pkg + ".X\n"
	}
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"internal/cli/cli.go": "package cli\n\nvar X = 1\n", "internal/api/api.go": "package api\n\nvar X = 2\n",
		"internal/store/store.go": imp("cli")})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"internal/store/store.go": imp("api")})
	git(t, dir, "commit", "-q", "-am", "swap a violation")
	got := blocking(t, dir, "HEAD~1", "HEAD", 3, "--config", scenarios["layering"].Config)
	if len(got) != 1 || !strings.HasPrefix(got[0], "d ") {
		t.Errorf("a new violation, another removed: %v", got)
	}
}
