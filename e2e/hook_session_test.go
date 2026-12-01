package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// hookRepo is a clone of a fixture repository with the Claude Code hook
// templates run against it the way Claude Code runs them.
type hookRepo struct {
	t     *testing.T
	dir   string
	env   []string
	hooks string
}

func newHookRepo(t *testing.T, scenario, rev string, env ...string) *hookRepo {
	t.Helper()
	h := &hookRepo{t: t, dir: t.TempDir()}
	h.hooks, _ = filepath.Abs(filepath.Join("..", "integrations", "claude-code", "hooks"))
	h.git("clone", "-q", repos[scenario], ".")
	h.git("checkout", "-q", rev)
	h.env = append(os.Environ(), "CLAUDE_PROJECT_DIR="+h.dir, "CODEEVAL_BIN="+binary, "CODEEVAL_STOP_CHECKS=quick", "CODEEVAL_DEFECTS_FAIL_ON=none")
	if cfg := scenarios[scenario].Config; cfg != "" {
		abs, _ := filepath.Abs(cfg)
		h.env = append(h.env, "CODEEVAL_CONFIG="+abs)
	}
	for _, e := range env {
		if e != "" {
			h.env = append(h.env, e)
		}
	}
	return h
}

func (h *hookRepo) git(args ...string) string {
	h.t.Helper()
	c := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...) // no background maintenance: tests snapshot .git
	c.Dir = h.dir
	out, err := c.CombinedOutput()
	if err != nil {
		h.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (h *hookRepo) run(name, input string, env ...string) run {
	h.t.Helper()
	c := exec.Command("bash", filepath.Join(h.hooks, name))
	c.Dir = h.dir
	c.Stdin = strings.NewReader(input)
	c.Env = append(append([]string{}, h.env...), env...)
	var r run
	out, err := c.Output()
	r.stdout = string(out)
	if ee, ok := err.(*exec.ExitError); ok {
		r.code, r.stderr = ee.ExitCode(), string(ee.Stderr)
	} else if err != nil {
		h.t.Fatal(err)
	}
	return r
}

func (h *hookRepo) start(session, source string) run {
	return h.run("codeeval-session-base.sh", `{"session_id":"`+session+`","source":"`+source+`"}`)
}

func (h *hookRepo) stop(session string, env ...string) run {
	return h.run("codeeval-stop-analyze.sh", `{"session_id":"`+session+`","stop_hook_active":false}`, env...)
}

func (h *hookRepo) state(session, file string) string {
	b, _ := os.ReadFile(filepath.Join(h.dir, ".git", "codeeval", session, file))
	return strings.TrimSpace(string(b))
}

// The agent's change: the rename fixture's wrapper variant, which adds one
// debt point to a renamed callable.
func (h *hookRepo) addOnePoint(commit bool) {
	h.git("checkout", "-q", "wrapper", "--", ".")
	if commit {
		h.git("commit", "-q", "-am", "wrapper")
	}
}

// CE-3: two sessions in one checkout keep their own base, block budget and
// shown findings.
func TestStopHookKeepsEachSessionsState(t *testing.T) {
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0")
	x := h.git("rev-parse", "HEAD")
	h.start("A", "startup")
	h.addOnePoint(true)
	if r := h.stop("A"); r.code != 2 {
		t.Fatalf("A's first stop should block on the added point: %d\n%s", r.code, r.stderr)
	}
	h.start("B", "startup")
	h.start("A", "resume")
	if got := h.state("A", "session-base"); got != x {
		t.Errorf("A's base after B started and A resumed = %s, want %s", got, x)
	}
	if r := h.stop("A"); r.code != 0 {
		t.Errorf("B's start must not clear A's shown findings: A blocked again\n%s", r.stderr)
	}
	if got := h.state("B", "session-base"); got != h.git("rev-parse", "HEAD") {
		t.Errorf("B's base = %q, want HEAD", got)
	}
}

// A stop that passes moves the session's base to HEAD, so a later turn is
// not blocked on committed work an earlier turn's check already passed.
func TestStopHookAdvancesTheBaseOnAPass(t *testing.T) {
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt")
	h.start("A", "startup")
	h.addOnePoint(true)
	if r := h.stop("A", "CODEEVAL_DEBT_BUDGET=5"); r.code != 0 {
		t.Fatalf("+1 within a budget of 5 should pass: %d\n%s", r.code, r.stderr)
	}
	if got, head := h.state("A", "checked-base"), h.git("rev-parse", "HEAD"); got != head {
		t.Fatalf("checked-base = %q, want HEAD %s", got, head)
	}
	// A later turn, with no budget: the committed point was already checked.
	if r := h.stop("A", "CODEEVAL_DEBT_BUDGET=0"); r.code != 0 {
		t.Errorf("a later turn must not be blocked on work an earlier pass covered: %d\n%s", r.code, r.stderr)
	}
	// A new session start forgets it.
	h.start("A", "startup")
	if got := h.state("A", "checked-base"); got != "" {
		t.Errorf("a startup should clear checked-base, got %s", got)
	}
}

// A stop that blocks keeps the base, so the next stop still sees the change.
func TestStopHookKeepsTheBaseOnABlock(t *testing.T) {
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0")
	h.start("A", "startup")
	h.addOnePoint(false)
	if r := h.stop("A"); r.code != 2 {
		t.Fatalf("should block: %d", r.code)
	}
	if got := h.state("A", "checked-base"); got != "" {
		t.Errorf("a blocked stop must not move the base, got %s", got)
	}
}

// Under CODEEVAL_DEBT_FAIL_ON=net-debt, the hook's default budget lets a
// change add a little debt. Under the default, structure, one point added to
// a function that was already a hotspot is guidance; it blocks (a) once the
// growth reaches complexity.blockGrowth (default 3, here set to 1).
func TestStopHookDefaultBudget(t *testing.T) {
	h := newHookRepo(t, "rename", "base")
	h.start("A", "startup")
	h.addOnePoint(false)
	if r := h.stop("A", "CODEEVAL_DEBT_FAIL_ON=net-debt"); r.code != 0 {
		t.Errorf("+1 is within the default budget: %d\n%s", r.code, r.stderr)
	}
	strict := "CODEEVAL_CONFIG=" + writeConfig(t, `{"configVersion": 1, "complexity": {"blockGrowth": 1}}`)
	if r := h.stop("A", strict); r.code != 2 || !strings.Contains(r.stderr, "existing callable grew as a hotspot") {
		t.Errorf("structure with blockGrowth 1, a grown hotspot: %d\n%s", r.code, r.stderr)
	}
	if r := h.stop("A"); r.code != 0 {
		t.Errorf("structure, one point on an existing hotspot is guidance: %d\n%s", r.code, r.stderr)
	}
}

// Once the branch's pull request is approved, a finding is reported to the
// user instead of sending the agent back to work.
func TestStopHookIsAdvisoryOnAnApprovedPR(t *testing.T) {
	fake := t.TempDir()
	gh := "#!/bin/sh\n[ \"$1 $2\" = \"pr view\" ] && echo \"$FAKE_DECISION\"\n"
	if err := os.WriteFile(filepath.Join(fake, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}
	ghEnv := "CODEEVAL_GH=" + filepath.Join(fake, "gh")
	for _, tc := range []struct {
		decision, mode string
		want           int
	}{
		{"APPROVED", "", 0},
		{"REVIEW_REQUIRED", "", 2},
		{"APPROVED", "CODEEVAL_HOOK_WHEN_APPROVED=block", 2},
	} {
		h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0", ghEnv, "FAKE_DECISION="+tc.decision, tc.mode)
		h.start("A", "startup")
		h.addOnePoint(false)
		r := h.stop("A")
		if r.code != tc.want {
			t.Errorf("%s %s: exit %d, want %d\n%s", tc.decision, tc.mode, r.code, tc.want, r.stderr)
			continue
		}
		if tc.want == 0 && (!strings.Contains(r.stdout, `"systemMessage"`) || !strings.Contains(r.stdout, "approved")) {
			t.Errorf("an advisory stop should tell the user: %q", r.stdout)
		}
		if tc.want == 0 && h.state("A", "hook-state.blocks") != "" {
			t.Error("an advisory stop is not a block")
		}
	}
}

// onFeature is a session on a branch of its own, with origin/main at the
// branch point.
func onFeature(t *testing.T, env ...string) *hookRepo {
	t.Helper()
	h := newHookRepo(t, "rename", "base", env...)
	h.git("checkout", "-q", "-B", "main")
	h.git("update-ref", "refs/remotes/origin/main", "HEAD")
	h.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	h.git("checkout", "-q", "-b", "feature")
	h.start("A", "startup")
	return h
}

func (h *hookRepo) commitFile(name, body string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, name), []byte("package delivery\n"+body), 0o644); err != nil {
		h.t.Fatal(err)
	}
	h.git("add", "-A")
	h.git("commit", "-q", "-m", name)
}

func (h *hookRepo) passes() {
	h.t.Helper()
	if r := h.stop("A"); r.code != 0 || h.state("A", "checked-base") != h.git("rev-parse", "HEAD") {
		h.t.Fatalf("the stop should pass: %d\n%s", r.code, r.stderr)
	}
}

// mainMoves is other people's debt landing on the default branch.
func (h *hookRepo) mainMoves() {
	h.t.Helper()
	h.git("checkout", "-q", "main")
	h.commitFile("delivery/theirs.go", branchy("Theirs", 36))
	h.git("update-ref", "refs/remotes/origin/main", "HEAD")
	h.git("checkout", "-q", "feature")
}

// Commits that came in from the default branch are never the session's: the
// base is the later of the session's and the merge-base, and the merge-base
// once the session's has left HEAD's history.
func TestStopHookLeavesOutWhatMainBroughtIn(t *testing.T) {
	merge, rebase := []string{"merge", "-q", "--no-edit", "main"}, []string{"rebase", "-q", "main"}
	mine := func(h *hookRepo) { h.commitFile("delivery/mine.go", branchy("Mine", 11)) }
	for _, c := range []struct {
		name  string
		setup func(h *hookRepo)
		base  string
		why   string
	}{
		{"merge", func(h *hookRepo) { mine(h); h.mainMoves(); h.git(merge...) }, "main", "merge-base: main merged in"},
		{"rebase", func(h *hookRepo) { mine(h); h.mainMoves(); h.git(rebase...) }, "main", "merge-base: main merged in"},
		{"merge after a passing stop", func(h *hookRepo) {
			mine(h)
			h.passes()
			h.mainMoves()
			h.git(merge...)
		}, "main", "merge-base: main merged in"},
		{"rebase of a branch begun before the session", func(h *hookRepo) {
			mine(h)
			h.start("A", "startup")
			h.mainMoves()
			h.git(rebase...)
		}, "main", "merge-base: history rewritten"},
		{"main moves, not merged", func(h *hookRepo) { mine(h); h.mainMoves() }, "HEAD~1", "seed"},
		{"main moves after a passing stop, not merged", func(h *hookRepo) {
			mine(h)
			h.passes()
			h.mainMoves()
		}, "HEAD", "last passing stop"},
		// The last passing stop's commit is gone; the session's start is not.
		{"amended after a passing stop", func(h *hookRepo) {
			mine(h)
			h.passes()
			h.git("commit", "-q", "--amend", "-m", "mine, again")
		}, "HEAD~1", "seed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := onFeature(t)
			c.setup(h)
			base := h.git("rev-parse", c.base)[:12]
			h.commitFile("delivery/more.go", branchy("More", 38))
			r := h.stop("A")
			if r.code != 2 || strings.Contains(r.stderr, "Theirs") || !strings.Contains(r.stderr, "More") {
				t.Errorf("only the session's own work should be reported: exit %d\n%s", r.code, r.stderr)
			}
			if want := "base " + base + ", " + c.why; !strings.Contains(r.stderr, want) {
				t.Errorf("the report should say %q:\n%s", want, r.stderr)
			}
		})
	}
}

// Without a default branch the hook measures from the session's base.
func TestStopHookWithoutADefaultBranch(t *testing.T) {
	h := onFeature(t)
	h.mainMoves()
	h.git("merge", "-q", "--ff-only", "main")
	h.git("branch", "-q", "-m", "main", "trunk")
	for _, ref := range strings.Fields(h.git("for-each-ref", "--format=%(refname)", "refs/remotes/origin")) {
		h.git("update-ref", "--no-deref", "-d", ref)
	}
	if r := h.stop("A"); r.code != 2 || !strings.Contains(r.stderr, ", seed") || !strings.Contains(r.stderr, "Theirs") {
		t.Errorf("the base should be the session's: exit %d\n%s", r.code, r.stderr)
	}
}

// SessionStart tells the agent how to run the same check before it pushes,
// and the bar before it writes code.
func TestSessionStartGivesThePrePushCheck(t *testing.T) {
	h := newHookRepo(t, "rename", "base")
	r := h.start("A", "startup")
	for _, want := range []string{binary + "' analyze", "--working-tree", "--checks quick", "--debt-fail-on structure", "git merge-base HEAD",
		"The bar: keep functions flat.", "pull out a nested step with a narrow interface", "such a split is asked about, not blocked",
		"What blocks a stop: an existing function that grows as a hotspot", "Everything else", "is guidance"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("SessionStart output lacks %q:\n%s", want, r.stdout)
		}
	}
}

// waitBroad waits for session A's background check to finish.
func (h *hookRepo) waitBroad() {
	h.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for h.state("A", "broad/exit") == "" {
		if time.Now().After(deadline) {
			h.t.Fatal("background check did not finish")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// A background check that finished before main was merged in, or the branch
// rebased onto it, does not make the next one charge main's commits.
func TestStopHookBroadLeavesOutWhatMainBroughtIn(t *testing.T) {
	for _, update := range []string{"merge", "rebase"} {
		t.Run(update, func(t *testing.T) {
			h := onFeature(t, "CODEEVAL_STOP_CHECKS=tiered", "CODEEVAL_DEFECTS_FAIL_ON=gate")
			h.commitFile("delivery/mine.go", "\nfunc Mine() int { return 1 }\n")
			h.passes()
			h.waitBroad()
			h.git("checkout", "-q", "main")
			h.commitFile("delivery/theirs.go", "\nfunc unusedMainHelper() int { return 1 }\n")
			h.git("update-ref", "refs/remotes/origin/main", "HEAD")
			h.git("checkout", "-q", "feature")
			h.git(update, "-q", "main")
			h.passes() // consumes that check and starts the next
			h.waitBroad()
			h.commitFile("delivery/unused.go", "\nfunc unusedMine() int { return 2 }\n")
			h.passes() // reports the second check, and starts one that sees unusedMine
			h.waitBroad()
			if r := h.stop("A"); r.code != 2 || !strings.Contains(r.stderr, "unusedMine") || strings.Contains(r.stderr, "unusedMainHelper") {
				t.Errorf("only the session's own defect should be reported: exit %d\n%s", r.code, r.stderr)
			}
		})
	}
}

// The broad tier keeps its own checkpoint: commits made while a broad run is
// still in flight are covered by the next broad run, even though quick stops
// passed and moved the quick base past them.
func TestStopHookBroadCoversCommitsMadeWhileItRan(t *testing.T) {
	h := newHookRepo(t, "rename", "base", "CODEEVAL_STOP_CHECKS=tiered", "CODEEVAL_DEFECTS_FAIL_ON=gate")
	broad := filepath.Join(h.dir, ".git", "codeeval", "A", "broad")
	h.start("A", "startup")
	if r := h.stop("A"); r.code != 0 {
		t.Fatalf("stop 1: %d\n%s", r.code, r.stderr)
	}
	h.waitBroad()
	// A broad run is still in flight at the next stop.
	sleeper := exec.Command("sleep", "60")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	defer sleeper.Process.Kill()
	os.WriteFile(filepath.Join(broad, "pid"), []byte(strconv.Itoa(sleeper.Process.Pid)), 0o644)
	// Meanwhile the agent commits a cross-file defect the quick tier defers.
	os.WriteFile(filepath.Join(h.dir, "delivery", "extra.go"), []byte("package delivery\n\nfunc unusedHelper() int { return 1 }\n"), 0o644)
	h.git("add", ".")
	h.git("commit", "-q", "-m", "helper")
	if r := h.stop("A"); r.code != 0 {
		t.Fatalf("stop 2 (quick passes, no broad run starts): %d\n%s", r.code, r.stderr)
	}
	sleeper.Process.Kill()
	sleeper.Wait()
	if r := h.stop("A"); r.code != 0 {
		t.Fatalf("stop 3 (starts the next broad run): %d\n%s", r.code, r.stderr)
	}
	h.waitBroad()
	r := h.stop("A")
	if r.code != 2 || !strings.Contains(r.stderr, "unusedHelper") {
		t.Errorf("stop 4 should report the committed unused helper from the broad run: %d\n%s", r.code, r.stderr)
	}
}
