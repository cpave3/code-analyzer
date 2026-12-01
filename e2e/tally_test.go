package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cameron/code-evaluator/internal/tally"
)

// runsIn reads a clone's raised file.
func runsIn(t *testing.T, common string) []tally.Run {
	t.Helper()
	var out []tally.Run
	data, _ := os.ReadFile(filepath.Join(common, "codeeval", "raised.jsonl"))
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var r tally.Run
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		out = append(out, r)
	}
	return out
}

// tallyOnJSON is a configuration that turns the tally on.
const tallyOnJSON = `{"configVersion": 1, "tally": {"enabled": true}}`

// tallyOn is a --config file that turns the tally on.
func tallyOn(t *testing.T) string { return writeConfig(t, tallyOnJSON) }

// tallyRepo is a repository, with the tally on, whose working tree adds a complexity factor, a
// gate finding and a suppressed one.
func tallyRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "go.mod", "module example.com/m\n\ngo 1.22\n", "init")
	commit(t, dir, ".codeeval.json", tallyOnJSON, "tally on")
	body := "package m\n" + branchy("Big", 36) + `
func A(err error) {
	if err != nil {
	}
}

func B(err error) {
	// codeeval-ignore lost-errors/empty-handler: tested elsewhere
	if err != nil {
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// analyze --tally appends one line per run with what it raised and
// suppressed, keyed without lines; without it nothing is written, and the
// report is the same either way.
func TestAnalyzeTally(t *testing.T) {
	dir := tallyRepo(t)
	args := []string{"analyze", "--repo", dir, "--no-cache", "--base", "HEAD", "--working-tree", "--checks", "quick", "--format", "json", "--top", "1"}
	plain := cli(t, args...)
	if _, err := os.Stat(filepath.Join(dir, ".git", "codeeval")); !os.IsNotExist(err) {
		t.Fatalf("analyze without --tally wrote: %v", err)
	}
	tallied := cli(t, append(args, "--tally", "s1")...)
	if tallied.code != plain.code || tallied.stdout != plain.stdout || tallied.stderr != "" {
		t.Errorf("--tally changed the report: exit %d/%d\n%s", tallied.code, plain.code, tallied.stderr)
	}
	runs := runsIn(t, filepath.Join(dir, ".git"))
	if len(runs) != 1 {
		t.Fatalf("runs %+v", runs)
	}
	r := runs[0]
	var raised, suppressed []string
	for _, it := range r.Raised {
		raised = append(raised, it.Check+" "+it.Key)
	}
	for _, it := range r.Suppressed {
		suppressed = append(suppressed, it.Check+" "+it.Key)
	}
	// --top 1 cuts the report, not the record.
	if r.V != 2 || r.Session != "s1" || r.Base != git(t, dir, "rev-parse", "HEAD") || !strings.HasSuffix(r.Time, "Z") ||
		strings.Join(raised, ", ") != "debt/complexity cog:b.go:Big, debt/length len:b.go:Big, lost-errors/empty-handler b.go|"+keyOf(t, args, "lost-errors/empty-handler") ||
		len(suppressed) != 1 || !strings.HasPrefix(suppressed[0], "lost-errors/empty-handler b.go|") {
		t.Errorf("run %+v\nraised %v\nsuppressed %v", r, raised, suppressed)
	}
	for _, bad := range [][]string{{"analyze", "--repo", dir, "--rev", "HEAD", "--tally", "s"}, {"analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--checks", "broad", "--tally", "s"}} {
		if r := cli(t, bad...); r.code != 2 || !strings.Contains(r.stderr, "--tally applies to change mode") {
			t.Errorf("%v: exit %d %s", bad, r.code, r.stderr)
		}
	}
}

// keyOf is the key of the first introduced finding of a rule.
func keyOf(t *testing.T, args []string, rule string) string {
	t.Helper()
	var out struct {
		Defects struct {
			Findings []struct{ Rule, Key string }
		}
	}
	r := cli(t, append(append([]string{}, args...), "--top", "0")...)
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatal(err)
	}
	for _, f := range out.Defects.Findings {
		if f.Rule == rule {
			return f.Key
		}
	}
	t.Fatalf("no %s finding", rule)
	return ""
}

// Both hooks record their foreground check under their session.
func TestHooksTallyTheirSession(t *testing.T) {
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0", "CODEEVAL_CONFIG="+tallyOn(t))
	h.start("sess-a", "startup")
	h.addOnePoint(false)
	h.stop("sess-a")
	runs := runsIn(t, filepath.Join(h.dir, ".git"))
	if len(runs) != 1 || runs[0].Session != "sess-a" || len(runs[0].Raised) == 0 || !strings.HasPrefix(runs[0].Raised[0].Check, "debt/") {
		t.Errorf("Claude Code hook runs %+v", runs)
	}

	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	a.stop(false, "LEGATO_EXECUTION_ID=ex-1", "CODEEVAL_CONFIG="+tallyOn(t))
	runs = runsIn(t, filepath.Join(a.work, ".git"))
	if len(runs) != 1 || runs[0].Session != "ex-1" || len(runs[0].Raised) != 2 || runs[0].Raised[0] != (tally.Item{Check: "debt/complexity", Key: "cog:b.go:Big", File: "b.go", Lang: "go"}) {
		t.Errorf("Legato hook runs %+v", runs)
	}
}

// The loop: a hook raises an item, the agent undoes it, a later stop no
// longer raises it (fixed); a vote is cast; votes reports both, the same
// way each time.
func TestVotesReport(t *testing.T) {
	on := tallyOn(t)
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0", "CODEEVAL_CONFIG="+on)
	if r := cliEnv(t, h.dir, nil, "votes"); r.code != 0 || !strings.Contains(r.stdout, "Nothing recorded yet") || !strings.Contains(r.stdout, "The tally is off for this repository") {
		t.Fatalf("empty: exit %d %s%s", r.code, r.stdout, r.stderr)
	}
	h.start("s", "startup")
	h.addOnePoint(false)
	if r := h.stop("s"); r.code != 2 {
		t.Fatalf("the point should block: %d", r.code)
	}
	h.git("reset", "-q", "--hard")
	if r := h.stop("s"); r.code != 0 {
		t.Fatalf("undone: %d %s", r.code, r.stderr)
	}
	runs := runsIn(t, filepath.Join(h.dir, ".git"))
	if len(runs) != 2 || len(runs[0].Raised) != 1 {
		t.Fatalf("runs %+v", runs)
	}
	check := runs[0].Raised[0].Check
	if r := cliEnv(t, h.dir, []string{"CLAUDE_CODE_SESSION_ID=s"}, "vote", "--config", on, check, "up", "--reason", "fair: the wrapper added nothing"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	js := cliEnv(t, h.dir, nil, "votes", "--format", "json", "--config", on)
	var s tally.Summary
	if err := json.Unmarshal([]byte(js.stdout), &s); err != nil || js.code != 0 {
		t.Fatalf("%v %d %s", err, js.code, js.stderr)
	}
	if s.Schema != "codeeval.votes/v1" || !s.Enabled || len(s.Checks) != 1 || s.Thresholds.OffRaised != 10 ||
		fmt.Sprintf("%+v", s.Checks[0]) != fmt.Sprintf("%+v", tally.Row{Check: check, Raised: 1, Fixed: 1, Up: 1, Sessions: 1, Reasons: []string{"fair: the wrapper added nothing"}}) {
		t.Errorf("summary %+v", s)
	}
	md := cliEnv(t, h.dir, nil, "votes")
	again := cliEnv(t, h.dir, nil, "votes")
	if md.stdout != again.stdout || !strings.Contains(md.stdout, "| `"+check+"` | 1 | 1 | 0 | 0 | 0 | 1 | 0 | 1 | fair: the wrapper added nothing |") || !strings.Contains(md.stdout, "## Suggestions (never applied)") {
		t.Errorf("markdown:\n%s", md.stdout)
	}
	if r := cliEnv(t, h.dir, nil, "votes", "--since", "yesterday"); r.code != 2 {
		t.Errorf("bad --since: %d", r.code)
	}
}

const voteHint = "vote <check> up|down --reason"

// With the tally on, each hook says once per session, with its first
// block, that the agent can vote; a later block does not repeat it, and a
// new session says it again. With the tally off, neither says it.
func TestHooksMentionVotingOnce(t *testing.T) {
	on := tallyOn(t)
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0", "CODEEVAL_CONFIG="+on)
	h.start("s", "startup")
	h.addOnePoint(false)
	first := h.stop("s")
	if err := os.MkdirAll(filepath.Join(h.dir, "extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.dir, "extra", "extra.go"), []byte("package extra\n"+branchy("Big", 36)), 0o644); err != nil {
		t.Fatal(err)
	}
	second := h.stop("s")
	h.start("s", "startup")
	third := h.stop("s")
	if first.code != 2 || second.code != 2 || third.code != 2 || strings.Count(first.stderr, voteHint) != 1 || strings.Contains(second.stderr, voteHint) ||
		!strings.Contains(third.stderr, voteHint) || !strings.Contains(first.stderr, "A vote changes nothing by itself") {
		t.Errorf("Claude Code hook: %d %d %d\n%s\n---\n%s", first.code, second.code, third.code, first.stderr, second.stderr)
	}

	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	r1 := a.stop(false, "CODEEVAL_CONFIG="+on)
	a.write("c.go", "package m\n"+branchy("Other", 37))
	r2 := a.stop(true, "CODEEVAL_CONFIG="+on)
	if r1.code != 2 || r2.code != 2 || strings.Count(r1.stderr, voteHint) != 1 || strings.Contains(r2.stderr, voteHint) {
		t.Errorf("Legato hook: %d %d\n%s\n---\n%s", r1.code, r2.code, r1.stderr, r2.stderr)
	}

	off := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0")
	off.start("s", "startup")
	off.addOnePoint(false)
	lo := newLegatoAgent(t)
	lo.write("b.go", "package m\n"+branchy("Big", 36))
	for name, r := range map[string]run{"Claude Code": off.stop("s"), "Legato": lo.stop(false)} {
		if r.code != 2 || strings.Contains(r.stderr, voteHint) {
			t.Errorf("%s hook, tally off: exit %d\n%s", name, r.code, r.stderr)
		}
	}
}

// With the tally off (the default), nothing is written to the repository:
// analyze --tally is a no-op, vote refuses and says how to turn it on,
// neither hook records a run, and votes says the tally is off.
func TestTallyOffWritesNothing(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "go.mod", "module example.com/m\n\ngo 1.22\n", "init")
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("package m\n"+branchy("Big", 36)), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, ".git", "codeeval")
	gone := func(what string) {
		t.Helper()
		if _, err := os.Stat(folder); !os.IsNotExist(err) {
			t.Fatalf("%s created %s: %v", what, folder, err)
		}
	}
	if r := cli(t, "analyze", "--repo", dir, "--no-cache", "--base", "HEAD", "--working-tree", "--checks", "quick", "--tally", "s"); r.code != 0 || r.stderr != "" {
		t.Errorf("analyze --tally: exit %d %s", r.code, r.stderr)
	}
	gone("analyze --tally")
	r := cliEnv(t, dir, nil, "vote", "debt/complexity", "down", "--reason", "noise")
	if r.code != 1 || strings.Count(strings.TrimSpace(r.stderr), "\n") != 0 || !strings.Contains(r.stderr, "the tally is off for this repository") || !strings.Contains(r.stderr, `"tally": {"enabled": true}`) {
		t.Errorf("vote: exit %d %q", r.code, r.stderr)
	}
	gone("vote")
	if r := cliEnv(t, dir, nil, "vote", "--enabled"); r.code != 1 {
		t.Errorf("vote --enabled, off: %d", r.code)
	}
	if r := cliEnv(t, dir, nil, "vote", "--enabled", "--config", tallyOn(t)); r.code != 0 {
		t.Errorf("vote --enabled, on in --config: %d", r.code)
	}
	gone("vote --enabled")

	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	a.stop(false)
	if _, err := os.Stat(filepath.Join(a.work, ".git", "codeeval")); !os.IsNotExist(err) {
		t.Errorf("the Legato hook wrote in the repository: %v", err)
	}
	h := newHookRepo(t, "rename", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0")
	h.start("s", "startup")
	h.addOnePoint(false)
	h.stop("s")
	for _, f := range []string{"raised.jsonl", "votes.jsonl"} { // the hook's own state is in codeeval/<session>/
		if _, err := os.Stat(filepath.Join(h.dir, ".git", "codeeval", f)); !os.IsNotExist(err) {
			t.Errorf("the Claude Code hook wrote %s: %v", f, err)
		}
	}
}

// A tally file that is not a regular file (here a FIFO no one reads) is
// refused without blocking, after the verdict: the report and the exit code
// are those of a run without --tally.
func TestTallyNeverHoldsUpTheVerdict(t *testing.T) {
	dir := tallyRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, ".git", "codeeval"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".git", "codeeval", "raised.jsonl"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"analyze", "--repo", dir, "--no-cache", "--base", "HEAD", "--working-tree", "--checks", "quick", "--defects-fail-on", "gate"}
	plain := cli(t, args...)
	cmd := exec.Command(binary, append(args, "--tally", "s")...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		t.Fatal("analyze --tally blocked on the FIFO")
	}
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	if plain.code != 3 || code != 3 || out.String() != plain.stdout || !strings.Contains(errb.String(), "--tally: not recorded:") || !strings.Contains(errb.String(), "not a regular file") {
		t.Errorf("exit %d (plain %d)\nstderr: %s", code, plain.code, errb.String())
	}
}

// A run that did not evaluate an item does not fix it: on the same source
// and base, quick defers the cross-file rule that all raised, and a run
// scoped to another folder does not see the file; votes says "not
// rechecked", not fixed.
func TestTallyFixedNeedsARecheck(t *testing.T) {
	for name, second := range map[string][]string{"quick": {"--checks", "quick"}, "other scope": {"--checks", "all", "--path", "elsewhere"}} {
		dir := tallyRepo(t)
		if err := os.WriteFile(filepath.Join(dir, "c.go"), []byte("package m\n\nfunc helper() int { return 1 }\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		args := []string{"analyze", "--repo", dir, "--no-cache", "--base", "HEAD", "--working-tree", "--tally", "s"}
		cli(t, append(args, "--checks", "all")...)
		cli(t, append(args, second...)...)
		runs := runsIn(t, filepath.Join(dir, ".git"))
		if len(runs) != 2 || runs[0].V != 2 || runs[0].Checks != "all" || runs[1].Config != runs[0].Config {
			t.Fatalf("%s: runs %+v", name, runs)
		}
		var s tally.Summary
		if err := json.Unmarshal([]byte(cli(t, "votes", "--repo", dir, "--format", "json").stdout), &s); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range s.Checks {
			if r.Check == "dead-code/unused-private-function" {
				found = true
				if r.Raised != 1 || r.Fixed != 0 || r.NotRechecked != 1 {
					t.Errorf("%s: %+v", name, r)
				}
			}
		}
		if !found {
			t.Errorf("%s: unused-private-function never raised: %+v", name, s.Checks)
		}
	}
}
