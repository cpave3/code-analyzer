package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// legatoAgent is an agent Legato started in a work tree with the managed
// hook: the hook runs as Legato runs it, from a copy of its folder, with
// hook.env's variables and Legato's stdin.
type legatoAgent struct {
	t                       *testing.T
	work, hook, state, seed string
	env                     []string
}

func newLegatoAgent(t *testing.T) *legatoAgent {
	t.Helper()
	root := t.TempDir()
	a := &legatoAgent{t: t, work: filepath.Join(root, "work"), hook: filepath.Join(root, "hook", "codeeval"),
		state: filepath.Join(root, "state"), seed: filepath.Join(root, "seed.json")}
	if err := os.MkdirAll(a.work, 0o755); err != nil {
		t.Fatal(err)
	}
	a.git("init", "-q", "-b", "main")
	a.write("go.mod", "module example.com/m\n\ngo 1.22\n")
	a.write("a.go", "package m\n")
	a.commit("base")
	a.git("update-ref", "refs/remotes/origin/main", "HEAD")
	mustRun(t, root, "hook", "install", "--tool", "legato", "--copy", "--dir", a.hook)
	a.start()
	return a
}

// start records the seed, as Legato does at each launch.
func (a *legatoAgent) start() {
	a.t.Helper()
	os.RemoveAll(a.state)
	if err := os.MkdirAll(a.state, 0o755); err != nil {
		a.t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"version": 1, "head": a.git("rev-parse", "HEAD"), "branch": "main", "work_dir": a.work})
	if err := os.WriteFile(a.seed, b, 0o644); err != nil {
		a.t.Fatal(err)
	}
}

func (a *legatoAgent) git(args ...string) string {
	a.t.Helper()
	c := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...) // no background maintenance: tests snapshot .git
	c.Dir = a.work
	out, err := c.CombinedOutput()
	if err != nil {
		a.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (a *legatoAgent) write(name, body string) {
	a.t.Helper()
	if err := os.WriteFile(filepath.Join(a.work, name), []byte(body), 0o644); err != nil {
		a.t.Fatal(err)
	}
}

func (a *legatoAgent) commit(msg string) {
	a.t.Helper()
	a.git("add", "-A")
	a.git("commit", "-q", "-m", msg)
}

// branchy is a Go function of the given cyclomatic complexity.
// branchy is a function of cog sequential ifs: cognitive complexity cog, so
// complexity debt cog − 15 at the default threshold.
func branchy(name string, cog int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nfunc %s(n int) int {\n", name)
	for i := 1; i <= cog; i++ {
		fmt.Fprintf(&b, "\tif n == %d {\n\t\treturn %d\n\t}\n", i, i*7)
	}
	return b.String() + "\treturn 0\n}\n"
}

// stop is the agent ending its turn. Legato's JSON is compact, with Go's
// escapes, and the hook's own folder is the current directory.
func (a *legatoAgent) stop(stopHookActive bool, env ...string) run {
	a.t.Helper()
	in, _ := json.Marshal(map[string]any{
		"session_id": "s", "cwd": "/nonexistent", "stop_hook_active": stopHookActive,
		"last_assistant_message": `done: "work_dir": "/wrong"`,
		"legato":                 map[string]any{"version": 1, "event": "stop", "work_dir": a.work, "seed": a.seed, "state_dir": a.state},
	})
	return a.stopWith(string(in), env...)
}

func (a *legatoAgent) stopWith(input string, env ...string) run {
	a.t.Helper()
	c := exec.Command("/bin/sh", "-c", "./stop-analyze.sh")
	c.Dir = a.hook
	c.Stdin = strings.NewReader(input)
	c.Env = append(os.Environ(), "LEGATO_HOOK_NAME=codeeval", "LEGATO_HOOK_DIR="+a.hook, "LEGATO_HOOK_STATE_DIR="+a.state,
		"LEGATO_HOOK_SEED="+a.seed, "LEGATO_HOOK_PATH_CODEEVAL="+filepath.Dir(binary), "LEGATO_HOOK_RESOURCE_CODEEVAL=", "CODEEVAL_GH=no-such-gh",
		"CODEEVAL_BIN=", "CODEEVAL_BASE=", "CODEEVAL_CONFIG=", "CODEEVAL_PATHS=", "CODEEVAL_DEBT_BUDGET=", "CODEEVAL_HOOK_MAX_BLOCKS=")
	c.Env = append(append(c.Env, a.env...), env...)
	var out, errb strings.Builder
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	r := run{stdout: out.String(), stderr: errb.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		a.t.Fatal(err)
	}
	return r
}

func (a *legatoAgent) want(r run, code int, what string) {
	a.t.Helper()
	if r.code != code {
		a.t.Fatalf("%s: exit %d, want %d\nstdout: %s\nstderr: %s", what, r.code, code, r.stdout, r.stderr)
	}
}

// tree is every file under dir with its content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = fmt.Sprintf("%x", sha256.Sum256(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, h := range after {
		if before[p] != h {
			t.Errorf("%s was written", p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("%s was removed", p)
		}
	}
}

// A function past the debt budget since the agent started blocks once; the
// same tree passes, and so does the refactored one. With the tally off (the
// default) the hook writes nothing in the work tree.
func TestLegatoStopBlocksOnceUntilFixed(t *testing.T) {
	a := newLegatoAgent(t)
	a.want(a.stop(false), 0, "no changes")

	a.write("b.go", "package m\n"+branchy("Big", 36))
	a.commit("big")
	a.write("a.go", "package m\n\nvar dirty = 1\n")
	before, status := tree(t, a.work), a.git("status", "--porcelain")
	r := a.stop(false)
	a.want(r, 2, "a cognitive-26 function committed since the seed")
	if !strings.Contains(r.stderr, "Big") || !strings.Contains(r.stderr, "Base: ") {
		t.Errorf("the report should name the function and the base:\n%s", r.stderr)
	}
	a.want(a.stop(true), 0, "the same tree again")
	sameTree(t, before, tree(t, a.work))
	if got := a.git("status", "--porcelain"); got != status {
		t.Errorf("git status changed: %q -> %q", status, got)
	}
	if len(tree(t, a.state)) == 0 {
		t.Error("the state folder holds nothing")
	}

	a.write("b.go", "package m\n"+branchy("Big", 10))
	a.want(a.stop(true), 0, "after the refactor")
	a.write("c.go", "package m\n"+branchy("Other", 37))
	a.want(a.stop(true), 2, "a new failure while stop_hook_active")
}

// Under CODEEVAL_DEBT_FAIL_ON=net-debt, debt may rise by
// CODEEVAL_DEBT_BUDGET points, 10 unless set: a cognitive-20 function adds
// 5. Under the default, structure, it is guidance: new and below twice the
// threshold.
func TestLegatoStopDebtBudget(t *testing.T) {
	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Twenty", 20))
	a.want(a.stop(false, "CODEEVAL_DEBT_FAIL_ON=net-debt"), 0, "cognitive 20 within the default budget")
	a.want(a.stop(false, "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0"), 2, "cognitive 20 with no budget")
	a.want(a.stop(false, "CODEEVAL_DEBT_BUDGET=0"), 0, "cognitive 20 under structure, whatever the budget")
	b := newLegatoAgent(t) // a fresh execution: the same factor already blocked a's
	b.write("b.go", "package m\n"+branchy("Twenty", 31))
	r := b.stop(false)
	b.want(r, 2, "cognitive 31, new: structure (b)")
	if !strings.Contains(r.stderr, "FAIL: debt: fail-on structure: b: `Twenty` (new callable far above the threshold)") || !strings.Contains(r.stderr, "**Blocking** (fail-on structure)") {
		t.Errorf("the block names the case:\n%s", r.stderr)
	}
}

func TestLegatoStopCutsTheReport(t *testing.T) {
	a := newLegatoAgent(t)
	var b strings.Builder
	for i := range 30 {
		b.WriteString(branchy(fmt.Sprintf("Function%sWithALongName%d", strings.Repeat("Very", 40), i), 18+i))
	}
	a.write("b.go", "package m\n"+b.String())
	r := a.stop(false)
	a.want(r, 2, "many hotspots")
	if n := len(r.stderr); n > 9000 || n < 4000 {
		t.Errorf("the reason is %d bytes, want a full report of at most 9000", n)
	}
	if !strings.Contains(r.stderr, "cut") {
		t.Errorf("a cut report should say so:\n…%s", r.stderr[len(r.stderr)-300:])
	}
}

// After a rebase or reset the seed's commit is no longer in HEAD's history:
// only the branch's own work is judged.
func TestLegatoStopJudgesOwnWorkAfterARebase(t *testing.T) {
	a := newLegatoAgent(t)
	a.git("checkout", "-q", "-b", "feature")
	a.write("mine.go", "package m\n"+branchy("Mine", 11))
	a.commit("mine")
	a.start()
	start := a.git("rev-parse", "HEAD")
	// Somebody else's debt lands on main, and the agent rebases onto it.
	a.git("checkout", "-q", "main")
	a.write("theirs.go", "package m\n"+branchy("Theirs", 36))
	a.commit("theirs")
	a.git("update-ref", "refs/remotes/origin/main", "HEAD")
	a.git("checkout", "-q", "feature")
	a.git("rebase", "-q", "main")
	a.want(a.stop(false), 0, "rebased onto upstream debt")

	a.write("more.go", "package m\n"+branchy("More", 38))
	r := a.stop(false)
	a.want(r, 2, "the branch's own debt after the rebase")
	if strings.Contains(r.stderr, "Theirs") || !strings.Contains(r.stderr, "More") {
		t.Errorf("only the branch's own work should be reported:\n%s", r.stderr)
	}
	for _, want := range []string{a.git("rev-parse", "main")[:12], start[:12], "merge-base", "rewritten"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("the report should say which base was used and why (%q):\n%s", want, r.stderr)
		}
	}
	// A reset to before the start.
	a.git("reset", "-q", "--hard", "main")
	a.write("later.go", "package m\n"+branchy("Later", 39))
	a.want(a.stop(false), 2, "new work after a reset")
}

// mainMoves is other people's debt landing on the default branch, which the
// agent's clone has fetched; the agent is back on its own branch.
func (a *legatoAgent) mainMoves() {
	a.t.Helper()
	branch := a.git("rev-parse", "--abbrev-ref", "HEAD")
	a.git("checkout", "-q", "main")
	a.write("theirs.go", "package m\n"+branchy("Theirs", 36))
	a.commit("theirs")
	a.git("update-ref", "refs/remotes/origin/main", "HEAD")
	a.git("checkout", "-q", branch)
}

// wantOwnWork: the stop passes as it is, and once the agent adds debt, the
// report names that alone, with the base and why.
func (a *legatoAgent) wantOwnWork(base, why string) {
	a.t.Helper()
	a.want(a.stop(false), 0, "the agent's own change is within the budget")
	a.write("more.go", "package m\n"+branchy("More", 38))
	r := a.stop(false)
	a.want(r, 2, "the agent's own debt")
	if strings.Contains(r.stderr, "Theirs") || !strings.Contains(r.stderr, "More") {
		a.t.Errorf("only the agent's own work should be reported:\n%s", r.stderr)
	}
	if want := "Base: " + a.git("rev-parse", base)[:12] + " (" + why + ")"; !strings.Contains(r.stderr, want) {
		a.t.Errorf("the report should say %q:\n%s", want, r.stderr)
	}
}

// Commits that came in from the default branch since the seed are never the
// agent's, however they came in.
func TestLegatoStopLeavesOutWhatMainBroughtIn(t *testing.T) {
	for _, c := range []struct {
		name   string
		before func(a *legatoAgent) // before Legato starts the agent
		update []string             // how the agent takes main in
	}{
		{"merge", nil, []string{"merge", "-q", "--no-edit", "main"}},
		{"rebase", nil, []string{"rebase", "-q", "main"}},
		{"merge into a branch begun before the agent", func(a *legatoAgent) {
			a.write("earlier.go", "package m\n"+branchy("Earlier", 12)) // not a clone of Mine
			a.commit("earlier")
		}, []string{"merge", "-q", "--no-edit", "main"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newLegatoAgent(t)
			a.git("checkout", "-q", "-b", "feature")
			if c.before != nil {
				c.before(a)
			}
			a.start()
			a.write("mine.go", "package m\n"+branchy("Mine", 11))
			a.commit("mine")
			a.mainMoves()
			a.git(c.update...)
			a.wantOwnWork("main", "merge-base: main merged in")
		})
	}
}

// While nothing came in from the default branch, the base is the seed.
func TestLegatoStopMeasuresFromTheSeed(t *testing.T) {
	a := newLegatoAgent(t)
	a.git("checkout", "-q", "-b", "feature")
	a.write("earlier.go", "package m\n"+branchy("Earlier", 36))
	a.commit("debt from before the agent")
	a.start()
	a.mainMoves() // fetched, not merged
	a.write("mine.go", "package m\n"+branchy("Mine", 11))
	a.commit("mine")
	a.wantOwnWork(a.git("rev-parse", "HEAD~1"), "seed")
}

// The default branch is origin/HEAD's, else main or master, on origin or else
// local. Without one, or with only the branch the agent is on, the seed is the
// base, so what the agent committed is still checked.
func TestLegatoStopFindsTheDefaultBranch(t *testing.T) {
	for _, c := range []struct {
		name string
		refs func(a *legatoAgent) // from a clone with origin/main and main
		why  string               // "" for a block on main's debt too
	}{
		{"origin/HEAD", func(a *legatoAgent) {
			a.git("branch", "-q", "-m", "main", "trunk")
			a.git("update-ref", "refs/remotes/origin/trunk", "trunk")
			a.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
			a.git("update-ref", "refs/remotes/origin/main", "trunk~1")
		}, "merge-base: trunk merged in"},
		{"origin/master", func(a *legatoAgent) {
			a.git("branch", "-q", "-m", "main", "trunk")
			a.git("update-ref", "refs/remotes/origin/master", "trunk")
			a.git("update-ref", "-d", "refs/remotes/origin/main")
		}, "merge-base: master merged in"},
		{"local main", func(a *legatoAgent) {
			a.git("update-ref", "-d", "refs/remotes/origin/main")
		}, "merge-base: main merged in"},
		{"none", func(a *legatoAgent) {
			a.git("branch", "-q", "-m", "main", "trunk")
			a.git("update-ref", "-d", "refs/remotes/origin/main")
		}, ""},
		{"only the branch the agent is on", func(a *legatoAgent) {
			a.git("update-ref", "-d", "refs/remotes/origin/main")
			a.git("checkout", "-q", "-B", "main")
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newLegatoAgent(t)
			a.git("checkout", "-q", "-b", "feature")
			a.mainMoves()
			a.git("merge", "-q", "--ff-only", "main")
			c.refs(a)
			if c.why != "" {
				a.wantOwnWork("HEAD", c.why)
				return
			}
			r := a.stop(false)
			a.want(r, 2, "no default branch to leave out")
			if !strings.Contains(r.stderr, " (seed)") || !strings.Contains(r.stderr, "Theirs") {
				t.Errorf("the base should be the seed:\n%s", r.stderr)
			}
		})
	}
}

// Where the base comes from when there is no seed head.
func TestLegatoStopBaseWithoutASeed(t *testing.T) {
	for _, seed := range []string{"", `{"version":1,"head":""}`, `{"head":"0123456789012345678901234567890123456789"}`} {
		a := newLegatoAgent(t)
		a.write("b.go", "package m\n"+branchy("Big", 36))
		a.commit("big")
		os.Remove(a.seed)
		if seed != "" {
			os.WriteFile(a.seed, []byte(seed), 0o644)
		}
		a.want(a.stop(false, "CODEEVAL_BASE=HEAD"), 0, "CODEEVAL_BASE")
		a.want(a.stop(false), 2, "merge-base with origin/main, seed "+seed)
		a.git("update-ref", "-d", "refs/remotes/origin/main")
		os.RemoveAll(a.state)
		os.MkdirAll(a.state, 0o755)
		a.want(a.stop(false), 0, "HEAD")
	}
}

// The binary is the path the hook requires (a file or a folder), else the
// resource of an older Legato (possibly several paths), else CODEEVAL_BIN,
// else PATH. Each is a fake that exits with its own code, which the report
// names, so a later place never wins over an earlier one.
func TestLegatoStopBinary(t *testing.T) {
	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	empty := t.TempDir()
	fake := func(code string) string {
		p := filepath.Join(t.TempDir(), "codeeval")
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit "+code+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	required, resource, chosen, onPath := fake("41"), fake("42"), fake("43"), fake("44")
	path := "PATH=" + filepath.Dir(onPath) + ":" + os.Getenv("PATH")
	for _, c := range []struct{ required, resource, chosen, want string }{
		{required, resource, chosen, "41"},
		{filepath.Dir(required), resource, chosen, "41"},
		{empty, resource, chosen, "42"},
		{"", resource, chosen, "42"},
		{"", filepath.Dir(resource), chosen, "42"},
		{"", empty + ":" + resource, chosen, "42"},
		{"", "", chosen, "43"},
		{empty, empty, "", "44"},
	} {
		r := a.stop(false, "LEGATO_HOOK_PATH_CODEEVAL="+c.required, "LEGATO_HOOK_RESOURCE_CODEEVAL="+c.resource, "CODEEVAL_BIN="+c.chosen, path)
		if a.want(r, 1, fmt.Sprintf("%+v", c)); !strings.Contains(r.stderr, "exited "+c.want) {
			t.Errorf("%+v ran another binary: %s", c, r.stderr)
		}
	}
	r := a.stop(false, "LEGATO_HOOK_PATH_CODEEVAL=", "PATH=/usr/bin:/bin")
	a.want(r, 1, "no binary")
	if !strings.Contains(r.stderr, "codeeval") {
		t.Errorf("a missing binary should say so: %q", r.stderr)
	}
}

// What cannot be checked fails open, with the reason recorded.
func TestLegatoStopFailsOpen(t *testing.T) {
	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	broken := filepath.Join(t.TempDir(), "codeeval")
	for _, code := range []string{"1", "2", "7"} {
		os.WriteFile(broken, []byte("#!/bin/sh\necho broken >&2\nexit "+code+"\n"), 0o755)
		r := a.stop(false, "LEGATO_HOOK_PATH_CODEEVAL="+broken)
		a.want(r, 1, "analyze exits "+code)
		if !strings.Contains(r.stderr, "broken") {
			t.Errorf("the failure's reason is lost: %q", r.stderr)
		}
	}
	a.want(a.stop(false, "LEGATO_HOOK_STATE_DIR="), 1, "no state folder")
	a.want(a.stop(false), 2, "a failed run is not a shown finding")
}

// The work tree is legato.work_dir, else cwd.
func TestLegatoStopWorkTree(t *testing.T) {
	a := newLegatoAgent(t)
	odd := filepath.Join(filepath.Dir(a.work), `w & "x" <y>`)
	if err := os.Rename(a.work, odd); err != nil {
		t.Fatal(err)
	}
	a.work = odd
	a.write("b.go", "package m\n"+branchy("Big", 36))
	a.want(a.stop(false), 2, "legato.work_dir with characters JSON escapes")
	a.start()
	in, _ := json.Marshal(map[string]any{"cwd": a.work, "stop_hook_active": false})
	a.want(a.stopWith(string(in)), 2, "cwd")
	a.start()
	a.want(a.stopWith(`{"cwd":`+fmt.Sprintf("%q", t.TempDir())+`}`), 0, "not a git work tree: nothing to check")
}

func TestLegatoStopBlockBudget(t *testing.T) {
	a := newLegatoAgent(t)
	for i := range 4 {
		a.write(fmt.Sprintf("f%d.go", i), "package m\n"+branchy(fmt.Sprintf("F%d", i), 36+i))
		want := 2
		if i >= 2 {
			want = 0
		}
		a.want(a.stop(true, "CODEEVAL_HOOK_MAX_BLOCKS=2"), want, fmt.Sprint("block ", i+1))
	}
	a.start() // a relaunch is a new execution, with a new state folder
	a.want(a.stop(false, "CODEEVAL_HOOK_MAX_BLOCKS=2"), 2, "a new execution")
}

// A Pi (bridge) stop carries no transcript_path and no nested legato
// block: the work tree comes from work_dir alone, and the seed and state
// come from Legato's environment (as stopWith sets them). The hook must
// still pass a clean tree and block on new debt. This is the payload
// shape the all-adapters default must not break: nothing in the shipped
// stop-analyze.sh reads transcript_path, so its absence is not an error.
func TestLegatoStopPiBridgePayloadWithoutTranscriptPath(t *testing.T) {
	a := newLegatoAgent(t)
	// On a feature branch, so the test exercises the seed base, not any
	// shared-checkout narrowing a transcript might drive (CE-13).
	a.git("checkout", "-q", "-b", "feature")
	a.start()
	payload, err := json.Marshal(map[string]any{
		"work_dir": a.work, "stop_hook_active": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "transcript_path") {
		t.Fatalf("the test payload must not carry transcript_path: %s", payload)
	}
	a.want(a.stopWith(string(payload)), 0, "Pi/bridge stop, no changes")
	a.write("b.go", "package m\n"+branchy("Big", 36))
	a.commit("big")
	r := a.stopWith(string(payload))
	a.want(r, 2, "Pi/bridge stop, new debt")
	if !strings.Contains(r.stderr, "Big") || !strings.Contains(r.stderr, "Base: ") {
		t.Errorf("the report should name the function and the base:\n%s", r.stderr)
	}
}

// CODEEVAL_HOOK=off is the Claude Code hook's switch; Legato has its own.
func TestLegatoStopIgnoresTheClaudeCodeSwitch(t *testing.T) {
	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	a.want(a.stop(false, "CODEEVAL_HOOK=off"), 2, "CODEEVAL_HOOK=off")
}

// Once the branch's pull request is approved the hook only reports.
func TestLegatoStopIsAdvisoryOnAnApprovedPR(t *testing.T) {
	gh := filepath.Join(t.TempDir(), "gh")
	os.WriteFile(gh, []byte("#!/bin/sh\n[ \"$1 $2\" = \"pr view\" ] && echo \"$FAKE_DECISION\"\n"), 0o755)
	for _, tc := range []struct {
		decision, mode string
		want           int
	}{{"APPROVED", "", 0}, {"REVIEW_REQUIRED", "", 2}, {"APPROVED", "block", 2}} {
		a := newLegatoAgent(t)
		a.write("b.go", "package m\n"+branchy("Big", 36))
		r := a.stop(false, "CODEEVAL_GH="+gh, "FAKE_DECISION="+tc.decision, "CODEEVAL_HOOK_WHEN_APPROVED="+tc.mode)
		a.want(r, tc.want, tc.decision+" "+tc.mode)
		if tc.want != 0 {
			continue
		}
		var msg struct{ SystemMessage, Decision string }
		if err := json.Unmarshal([]byte(r.stdout), &msg); err != nil || !strings.Contains(msg.SystemMessage, "approved") || msg.Decision != "" {
			t.Errorf("an advisory stop should report and not block: %v %q", err, r.stdout)
		}
	}
}
