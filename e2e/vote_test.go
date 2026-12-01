package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cameron/code-evaluator/internal/tally"
)

// cliEnv runs codeeval in dir with the agent variables cleared, then env.
func cliEnv(t *testing.T, dir string, env []string, args ...string) run {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "CLAUDE_CODE_SESSION_ID=", "LEGATO_EXECUTION_ID=", "AGENT_MODEL=", "AGENT_HARNESS="), env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	r := run{stdout: out.String(), stderr: errb.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return r
}

// votesIn reads a clone's votes file.
func votesIn(t *testing.T, common string) []tally.Vote {
	t.Helper()
	var out []tally.Vote
	data, _ := os.ReadFile(filepath.Join(common, "codeeval", "votes.jsonl"))
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var v tally.Vote
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		out = append(out, v)
	}
	return out
}

// A vote from any worktree of a clone goes in one file in the common git
// directory, with HEAD, the time, the agent's session, model and harness;
// the work trees are untouched.
func TestVoteIsRecordedInTheCommonGitDir(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "a.go", "package a\n", "init")
	head := commit(t, dir, ".codeeval.json", tallyOnJSON, "tally on") // read from HEAD
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, dir, "worktree", "add", "-q", "-b", "side", wt)
	before := git(t, dir, "status", "--porcelain")

	r := cliEnv(t, wt, []string{"CLAUDE_CODE_SESSION_ID=sess-1", "AGENT_MODEL=m", "AGENT_HARNESS=h"},
		"vote", "judgement/thin-wrapper", "down", "--reason", "a named constructor", "--finding", "j-1a2b3c4d")
	if r.code != 0 || !strings.Contains(r.stdout, "A vote changes nothing by itself") {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	r = cliEnv(t, dir, []string{"LEGATO_EXECUTION_ID=ex-2"}, "vote", "--repo", wt, "lost-errors/log-and-continue", "up", "--reason", "caught a real one")
	if r.code != 0 {
		t.Fatalf("exit %d %s", r.code, r.stderr)
	}
	votes := votesIn(t, filepath.Join(dir, ".git"))
	if len(votes) != 2 {
		t.Fatalf("votes %+v", votes)
	}
	v := votes[0]
	if when, err := time.Parse(time.RFC3339, v.Time); err != nil || !strings.HasSuffix(v.Time, "Z") || time.Since(when) > time.Hour {
		t.Errorf("time %q: %v", v.Time, err)
	}
	v.Time = ""
	if v != (tally.Vote{V: 1, Check: "judgement/thin-wrapper", Vote: "down", Reason: "a named constructor", Finding: "j-1a2b3c4d", Commit: head, Session: "sess-1", Model: "m", Harness: "h"}) {
		t.Errorf("vote %+v", v)
	}
	if votes[1].Session != "ex-2" || votes[1].Vote != "up" {
		t.Errorf("second vote %+v", votes[1])
	}
	if after := git(t, dir, "status", "--porcelain"); after != before || git(t, wt, "status", "--porcelain") != "" {
		t.Errorf("work trees changed: %q, %q", after, git(t, wt, "status", "--porcelain"))
	}
}

// A vote needs a known check, up or down, and a reason; nothing is written
// otherwise.
func TestVoteIsValidated(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "a.go", "package a\n", "init")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"dead-code/unused-imports", "down", "--reason", "x"}, `unknown check "dead-code/unused-imports"; nearest: "dead-code/unused-import"`},
		{[]string{"dead-code", "down", "--reason", "x"}, `"dead-code" is a category`},
		{[]string{"dead-code/unused-import", "meh", "--reason", "x"}, "usage: codeeval vote"},
		{[]string{"dead-code/unused-import", "down"}, "usage: codeeval vote"},
		{[]string{"dead-code/unused-import", "down", "--reason", "  "}, "usage: codeeval vote"},
	} {
		r := cliEnv(t, dir, nil, append([]string{"vote"}, c.args...)...)
		if r.code != 2 || !strings.Contains(r.stderr, c.want) {
			t.Errorf("%v: exit %d %s", c.args, r.code, r.stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "codeeval")); !os.IsNotExist(err) {
		t.Errorf("a refused vote wrote: %v", err)
	}
}
