package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// transcript writes the agent's transcript, and one of a subagent, that show
// them editing these files, and returns its path.
func (a *legatoAgent) transcript(own, subagent []string) string {
	a.t.Helper()
	path := filepath.Join(filepath.Dir(a.work), "s.jsonl")
	log := func(p string, files []string) {
		var b strings.Builder
		b.WriteString(`{"type":"user","message":{"content":"go"}}` + "\n")
		for _, f := range files {
			fmt.Fprintf(&b, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":%q}}]}}`+"\n", filepath.Join(a.work, f))
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			a.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
			a.t.Fatal(err)
		}
	}
	log(path, own)
	log(filepath.Join(filepath.Dir(a.work), "s", "subagents", "agent-1.jsonl"), subagent)
	return path
}

// stopAs is a stop whose input names a transcript, as Claude Code's does.
func (a *legatoAgent) stopAs(transcript string, env ...string) run {
	a.t.Helper()
	in, _ := json.Marshal(map[string]any{"session_id": "s", "transcript_path": transcript, "stop_hook_active": true,
		"legato": map[string]any{"work_dir": a.work, "seed": a.seed, "state_dir": a.state}})
	return a.stopWith(string(in), env...)
}

// In a checkout agents share (on the default branch), agent A answers for the
// files its transcript shows it or its subagents editing, and not for what
// agent B committed or left uncommitted since A started.
func TestLegatoStopInASharedCheckout(t *testing.T) {
	a := newLegatoAgent(t)
	theirs := func() {
		a.write("theirs.go", "package m\n"+branchy("Theirs", 36))
		a.commit("agent B's commit")
		a.write("wip.go", "package m\n"+branchy("TheirsUncommitted", 41))
	}
	theirs()
	a.want(a.stopAs(a.transcript(nil, nil)), 0, "A has edited nothing")

	a.write("mine.go", "package m\n"+branchy("Mine", 5))
	a.want(a.stopAs(a.transcript([]string{"mine.go"}, nil)), 0, "A's own edit is fine")

	a.write("mine.go", "package m\n"+branchy("Mine", 38))
	a.write("sub.go", "package m\n"+branchy("BySubagent", 44))
	a.commit("agent A's commit")
	r := a.stopAs(a.transcript([]string{"mine.go"}, []string{"sub.go"}))
	a.want(r, 2, "A's own debt")
	if strings.Contains(r.stderr, "Theirs") || !strings.Contains(r.stderr, "Mine") || !strings.Contains(r.stderr, "BySubagent") {
		t.Errorf("only A's and its subagent's work should be reported:\n%s", r.stderr)
	}
	if !strings.Contains(r.stderr, "transcript") {
		t.Errorf("the report should say how the files were chosen:\n%s", r.stderr)
	}
}

// On a branch of its own the agent answers for everything on it, the files a
// shell command wrote among them, whatever its transcript shows.
func TestLegatoStopOnABranchIgnoresTheTranscript(t *testing.T) {
	a := newLegatoAgent(t)
	a.git("checkout", "-q", "-b", "feature")
	a.write("generated.go", "package m\n"+branchy("FromAShell", 36))
	a.want(a.stopAs(a.transcript(nil, nil)), 2, "written by a shell command")
}

// In a shared checkout without a transcript, the base is where the agent last
// stopped, so what others committed before that is left out from then on.
func TestLegatoStopSharedWithoutATranscript(t *testing.T) {
	a := newLegatoAgent(t)
	a.write("theirs.go", "package m\n"+branchy("Theirs", 12))
	a.commit("agent B's commit")
	a.want(a.stopAs("/nonexistent.jsonl"), 0, "within the thresholds")
	last := a.git("rev-parse", "HEAD")[:12]
	a.write("mine.go", "package m\n"+branchy("Mine", 38))
	a.commit("agent A's commit")
	r := a.stopAs("")
	a.want(r, 2, "A's own debt")
	if want := "Base: " + last + " (last passing stop"; !strings.Contains(r.stderr, want) {
		t.Errorf("the report should say %q:\n%s", want, r.stderr)
	}
}

// A change too large to analyse never blocks the agent, and is not passed
// over in silence.
func TestStopHooksLetATooLargeChangeThrough(t *testing.T) {
	a := newLegatoAgent(t)
	a.write("b.go", "package m\n"+branchy("Big", 36))
	r := a.stop(false, "CODEEVAL_MAX_MEMORY=1")
	a.want(r, 0, "past the memory budget")
	var out struct{ SystemMessage, Decision string }
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil || out.Decision != "" || !strings.Contains(out.SystemMessage, "too large to analyse") {
		t.Errorf("the stop should say it was not checked: %v %q", err, r.stdout)
	}
	a.want(a.stop(false), 2, "the same change with room to analyse it")

	h := newHookRepo(t, "rename", "base")
	h.start("s", "startup")
	r = h.stop("s", "CODEEVAL_MAX_MEMORY=1")
	if r.code != 0 || !strings.Contains(r.stdout, "too large to analyse") {
		t.Errorf("Claude Code hook: exit %d %q", r.code, r.stdout)
	}
}
