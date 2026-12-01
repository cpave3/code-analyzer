package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Claude Code Stop hook checks the working tree against the session
// base, so the base's .codeeval.json judges it: an agent that turns
// log-and-continue off in its own edit of the file is still blocked by it,
// and told that its edit takes effect only once merged.
func TestStopHookUsesTheBaseRepoConfig(t *testing.T) {
	h := newHookRepo(t, "repo-config", "base", "CODEEVAL_DEFECTS_FAIL_ON=gate")
	h.start("s", "startup")
	if r := h.stop("s"); r.code != 0 {
		t.Fatalf("no changes: exit %d %s", r.code, r.stderr)
	}
	for _, f := range []string{".codeeval.json", "svc/svc.go"} {
		data, err := os.ReadFile(filepath.Join(scenarios["repo-config"].Dir, "relax", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.dir, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := h.stop("s")
	if r.code != 2 || !strings.Contains(r.stderr, "lost-errors/log-and-continue") ||
		!strings.Contains(r.stderr, "**Configuration edited:** the change changes `.codeeval.json`; that takes effect only after it is merged.") {
		t.Errorf("exit %d:\n%s", r.code, r.stderr)
	}
}

// The Legato hook reads the seed's .codeeval.json: with complexity debt
// off there, a cognitive-26 function passes; an agent that turns it off in
// its own change is still blocked.
func TestLegatoStopUsesTheSeedRepoConfig(t *testing.T) {
	off := `{"configVersion": 1, "rules": {"debt/complexity": "off"}}`
	a := newLegatoAgent(t)
	a.write(".codeeval.json", off)
	a.commit("config")
	a.start()
	a.write("b.go", "package m\n"+branchy("Big", 26))
	a.want(a.stop(false), 0, "complexity debt off in the seed's configuration")

	b := newLegatoAgent(t)
	b.write(".codeeval.json", off)
	b.write("b.go", "package m\n"+branchy("Big", 26))
	r := b.stop(false)
	b.want(r, 2, "complexity debt off only in the agent's own change")
	if !strings.Contains(r.stderr, "Configuration edited:** the change adds `.codeeval.json`") {
		t.Errorf("the report should say the edit is not in effect:\n%s", r.stderr)
	}
}
