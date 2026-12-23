package e2e

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// gitRepo is a repository at main, with files written into it by write.
func gitRepo(t *testing.T) (dir string, write func(p, s string)) {
	t.Helper()
	dir = t.TempDir()
	write = func(p, s string) {
		t.Helper()
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitT(t, dir, "init", "-q", "-b", "main")
	return dir, write
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", msg)
}

// Memory follows the code in the change, not the size of the checkout: 120
// MB of assets and data, a third of it modified, cost next to nothing.
func TestMemoryDoesNotFollowTheCheckout(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Maxrss is in kilobytes on Linux only")
	}
	dir, write := gitRepo(t)
	blob := make([]byte, 1<<20)
	rand.Read(blob)
	data := func(seed int) string {
		var b strings.Builder
		for i := range 40000 {
			fmt.Fprintf(&b, "  \"key%d\": %d,\n", i, i*seed)
		}
		return b.String()
	}
	for i := range 90 {
		write(fmt.Sprintf("assets/%d.part", i), fmt.Sprint(i)+string(blob))
	}
	for i := range 40 {
		write(fmt.Sprintf("data/%d.json", i), data(i+1))
	}
	write("a.go", "package m\n")
	commitAll(t, dir, "base")
	for i := range 40 {
		write(fmt.Sprintf("data/%d.json", i), data(i+1000))
	}
	write("a.go", "package m\n\nvar x = 1\n")
	c := exec.Command(binary, "analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--checks", "quick", "--no-cache", "--format", "none")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	peak := c.ProcessState.SysUsage().(*syscall.Rusage).Maxrss >> 10
	if peak > 100 {
		t.Errorf("peak memory %d MB for a one-line change in a 130 MB checkout", peak)
	}
}

// tooLarge runs analyze on dir's working tree and checks that it was skipped
// as too large: exit 5, said on stderr and in both formats, and not a pass.
func tooLarge(t *testing.T, reason, why string, env []string, args ...string) {
	t.Helper()
	summary := filepath.Join(t.TempDir(), "s.md")
	c := exec.Command(binary, append([]string{"analyze", "--base", "HEAD", "--working-tree", "--no-cache", "--format", "json", "--summary", summary}, args...)...)
	c.Env = append(os.Environ(), env...)
	var stdout, stderr strings.Builder
	c.Stdout, c.Stderr = &stdout, &stderr
	c.Run()
	if code := c.ProcessState.ExitCode(); code != 5 {
		t.Fatalf("exit %d, want 5\n%s%s", code, stdout.String(), stderr.String())
	}
	var r struct {
		Schema  string
		Failed  bool
		Skipped struct{ Reason, Message string }
	}
	if err := json.Unmarshal([]byte(stdout.String()), &r); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	if r.Schema != "codeeval.analysis/v1" || r.Failed || r.Skipped.Reason != reason || !strings.Contains(r.Skipped.Message, why) {
		t.Errorf("report: %+v", r)
	}
	md, _ := os.ReadFile(summary)
	for where, text := range map[string]string{"stderr": stderr.String(), "Markdown": string(md)} {
		if !strings.Contains(text, "too large to analyse") || !strings.Contains(text, why) || strings.Contains(text, "PASS") {
			t.Errorf("%s should say the change was too large, and why:\n%s", where, text)
		}
	}
}

// A change past the limits on source files or changed lines is skipped, and
// says so. Files CodeEval cannot analyse, and those out of --path, are free.
func TestChangeSizeLimit(t *testing.T) {
	dir, write := gitRepo(t)
	write("go.mod", "module m\n\ngo 1.22\n")
	write(".codeeval.json", `{"configVersion": 1, "limits": {"maxFiles": 3, "maxLines": 40}}`)
	commitAll(t, dir, "base")
	for i := range 9 {
		write(fmt.Sprintf("notes/%d.json", i), strings.Repeat("[]\n", 100))
	}
	for i := range 3 {
		write(fmt.Sprintf("p%d/a.go", i), fmt.Sprintf("package p%d\n", i))
	}
	if r := cli(t, "analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--no-cache"); r.code != 0 {
		t.Fatalf("at the limit: exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	write("p3/a.go", "package p3\n")
	tooLarge(t, "too-large", "4 changed source files (the limit is 3", nil, "--repo", dir)
	if r := cli(t, "analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--no-cache", "--path", "p3"); r.code != 0 {
		t.Errorf("one file in scope: exit %d\n%s", r.code, r.stderr)
	}
	os.Remove(filepath.Join(dir, "p3/a.go"))
	write("p2/a.go", "package p2\n"+strings.Repeat("\n// a line\n", 30))
	tooLarge(t, "too-large", "changed source lines (the limit is 40", nil, "--repo", dir)
}

// Past its memory budget an analysis ends with the same "too large" result
// as a change past the size limits, rather than growing.
func TestMemoryBudget(t *testing.T) {
	dir, write := gitRepo(t)
	write("go.mod", "module m\n\ngo 1.22\n")
	commitAll(t, dir, "base")
	write("a.go", "package m\n")
	tooLarge(t, "memory", "CODEEVAL_MAX_MEMORY", []string{"CODEEVAL_MAX_MEMORY=1"}, "--repo", dir)
	for value, want := range map[string]int{"0": 0, "": 0, "512": 0, "lots": 2, "-1": 2} {
		c := exec.Command(binary, "analyze", "--repo", dir, "--base", "HEAD", "--working-tree", "--no-cache")
		c.Env = append(os.Environ(), "CODEEVAL_MAX_MEMORY="+value)
		if c.Run(); c.ProcessState.ExitCode() != want {
			t.Errorf("CODEEVAL_MAX_MEMORY=%q: exit %d, want %d", value, c.ProcessState.ExitCode(), want)
		}
	}
	// Every other command has the ceiling too.
	c := exec.Command(binary, "score", "--repo", dir, "--rev", "HEAD", "--no-cache")
	c.Env = append(os.Environ(), "CODEEVAL_MAX_MEMORY=1")
	if out, _ := c.CombinedOutput(); c.ProcessState.ExitCode() != 5 || !strings.Contains(string(out), "CODEEVAL_MAX_MEMORY") {
		t.Errorf("score: exit %d\n%s", c.ProcessState.ExitCode(), out)
	}
}
