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

// The Legato hook reads .codeeval.json from the merge-base with the
// default branch: with complexity debt off there, a cognitive-26 function
// passes. Off only in a commit the branch had when the agent started (the
// seed), or in the agent's own change, it is still blocked.
func TestLegatoStopReadsTheDefaultBranchRepoConfig(t *testing.T) {
	off := `{"configVersion": 1, "rules": {"debt/complexity": "off"}}`
	a := newLegatoAgent(t)
	a.write(".codeeval.json", off)
	a.commit("config")
	a.git("update-ref", "refs/remotes/origin/main", "HEAD")
	a.start()
	a.write("b.go", "package m\n"+branchy("Big", 26))
	a.want(a.stop(false), 0, "complexity debt off on the default branch")

	s := newLegatoAgent(t)
	s.write(".codeeval.json", off)
	s.commit("config")
	s.start()
	s.write("b.go", "package m\n"+branchy("Big", 26))
	r := s.stop(false)
	s.want(r, 2, "complexity debt off in the seed, not on the default branch")
	if !strings.Contains(r.stderr, "**Configuration revision:** `.codeeval.json` is read at `") {
		t.Errorf("the report should name the configuration revision:\n%s", r.stderr)
	}

	b := newLegatoAgent(t)
	b.write(".codeeval.json", off)
	b.write("b.go", "package m\n"+branchy("Big", 26))
	r = b.stop(false)
	b.want(r, 2, "complexity debt off only in the agent's own change")
	if !strings.Contains(r.stderr, "Configuration edited:** the change adds `.codeeval.json`") {
		t.Errorf("the report should say the edit is not in effect:\n%s", r.stderr)
	}
}

// branchOff puts the session on a branch of its own, with origin/main (and
// origin/HEAD) at the current commit.
func (h *hookRepo) branchOff() {
	h.git("update-ref", "refs/remotes/origin/main", "HEAD")
	h.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	h.git("checkout", "-q", "-B", "feature")
}

// put copies files of a fixture variant into the work tree.
func (h *hookRepo) put(scenario, variant string, files ...string) {
	h.t.Helper()
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(scenarios[scenario].Dir, variant, f))
		if err != nil {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.dir, f), data, 0o644); err != nil {
			h.t.Fatal(err)
		}
	}
}

// The Claude Code hook moves its base to HEAD at each stop that passes, but
// reads .codeeval.json from the merge-base with the default branch (with
// none, from the session's start): a relaxation the agent commits does not
// apply to its next turn.
func TestStopHookReadsTheConfigFromTheDefaultBranch(t *testing.T) {
	for _, onBranch := range []bool{true, false} {
		h := newHookRepo(t, "repo-config", "base", "CODEEVAL_DEFECTS_FAIL_ON=gate")
		if onBranch {
			h.branchOff()
		} else {
			h.git("remote", "remove", "origin")
			h.git("checkout", "-q", "-B", "main")
		}
		h.start("s", "startup")
		h.put("repo-config", "relax", ".codeeval.json")
		h.git("commit", "-q", "-am", "relax")
		if r := h.stop("s"); r.code != 0 || h.state("s", "checked-base") != h.git("rev-parse", "HEAD") {
			t.Fatalf("on a branch %v: the relaxing commit should pass and move the base: exit %d\n%s", onBranch, r.code, r.stderr)
		}
		h.put("repo-config", "relax", "svc/svc.go")
		r := h.stop("s")
		if r.code != 2 || !strings.Contains(r.stderr, "lost-errors/log-and-continue") ||
			!strings.Contains(r.stderr, "**Configuration revision:** `.codeeval.json` is read at `") {
			t.Errorf("on a branch %v: the committed relaxation must not apply: exit %d\n%s", onBranch, r.code, r.stderr)
		}
	}
}

// A .codeeval.json that is not valid where the configuration is read from
// blocks every stop (not only the first, and outside the block budget),
// naming the file, its commit and the error: committing a broken file must
// not turn the hook off. One that is broken only in the working tree is a
// finding, as before.
func TestStopHookBlocksOnAnInvalidRepoConfig(t *testing.T) {
	h := newHookRepo(t, "repo-config", "broken", "CODEEVAL_HOOK_MAX_BLOCKS=1")
	h.branchOff()
	h.start("s", "startup")
	want := "CodeEval cannot check this stop: the repository's .codeeval.json at " + refs["repo-config"]["broken"][:12] + " (merge-base with main)"
	for i := 0; i < 2; i++ {
		r := h.stop("s")
		if r.code != 2 || !strings.Contains(r.stderr, want) || !strings.Contains(r.stderr, `cannot be "of"`) || strings.Count(strings.TrimSpace(r.stderr), "\n") != 0 {
			t.Errorf("stop %d: exit %d\n%s", i, r.code, r.stderr)
		}
	}
	// The retry right after a block (stop_hook_active) blocks too.
	if r := h.run("codeeval-stop-analyze.sh", `{"session_id":"s","stop_hook_active":true}`); r.code != 2 || !strings.Contains(r.stderr, want) {
		t.Errorf("stop_hook_active: exit %d\n%s", r.code, r.stderr)
	}

	w := newHookRepo(t, "repo-config", "base", "CODEEVAL_DEFECTS_FAIL_ON=any")
	w.branchOff()
	w.start("s", "startup")
	w.put("repo-config", "broken", ".codeeval.json")
	r := w.stop("s")
	if r.code != 2 || !strings.Contains(r.stderr, "CodeEval config is not valid") || strings.Contains(r.stderr, "cannot check") {
		t.Errorf("broken in the working tree: exit %d\n%s", r.code, r.stderr)
	}
	// Its retry passes: the configuration the hook reads is valid.
	if r := w.run("codeeval-stop-analyze.sh", `{"session_id":"s","stop_hook_active":true}`); r.code != 0 {
		t.Errorf("stop_hook_active with a valid configuration: exit %d\n%s", r.code, r.stderr)
	}
}

// The Legato hook blocks the same way, at every stop, on an invalid
// .codeeval.json on the default branch.
func TestLegatoStopBlocksOnAnInvalidRepoConfig(t *testing.T) {
	a := newLegatoAgent(t)
	a.write(".codeeval.json", `{"configVersion": 1, "rules": {"lost-errors/log-and-continue": "of"}}`)
	a.commit("broken")
	a.git("update-ref", "refs/remotes/origin/main", "HEAD")
	a.start()
	want := "CodeEval cannot check this stop: the repository's .codeeval.json at " + a.git("rev-parse", "--short=12", "HEAD") + " (merge-base with main)"
	for _, active := range []bool{false, true, true} {
		r := a.stop(active, "CODEEVAL_HOOK_MAX_BLOCKS=1")
		a.want(r, 2, "an invalid configuration on the default branch")
		if !strings.Contains(r.stderr, want) || !strings.Contains(r.stderr, `cannot be "of"`) {
			t.Errorf("stderr:\n%s", r.stderr)
		}
	}
}

// Without a default branch or a seed, the Legato hook's base is HEAD at
// each stop, so it reads .codeeval.json from the base of its first stop
// (config-base): a relaxation the agent commits later in the execution
// does not apply to it.
func TestLegatoStopPinsTheConfigWithoutSeedOrDefaultBranch(t *testing.T) {
	a := newLegatoAgent(t)
	a.git("checkout", "-q", "-b", "feature")
	a.git("branch", "-q", "-D", "main")
	a.git("update-ref", "-d", "refs/remotes/origin/main")
	if err := os.Remove(a.seed); err != nil {
		t.Fatal(err)
	}
	a.want(a.stop(false), 0, "first stop, nothing changed")
	a.write(".codeeval.json", `{"configVersion": 1, "rules": {"lost-errors/empty-handler": "off"}}`)
	a.commit("relax")
	a.write("h.go", "package m\n\nfunc F(err error) {\n\tif err != nil {\n\t}\n}\n")
	r := a.stop(false)
	a.want(r, 2, "an empty handler after a committed relaxation")
	if !strings.Contains(r.stderr, "lost-errors/empty-handler") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
}
