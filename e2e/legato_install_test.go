package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// runIn runs codeeval with HOME set to a scratch folder, so the default
// --dir lands there.
func runIn(t *testing.T, home string, args ...string) run {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home)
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

func legatoFolder(home string) string {
	return filepath.Join(home, ".legato", "managed-hooks", "codeeval")
}

func mustRun(t *testing.T, home string, args ...string) run {
	t.Helper()
	r := runIn(t, home, args...)
	if r.code != 0 {
		t.Fatalf("codeeval %v: exit %d\n%s", args, r.code, r.stderr)
	}
	return r
}

func TestLegatoHookInstall(t *testing.T) {
	home := t.TempDir()
	dir := legatoFolder(home)

	r := mustRun(t, home, "hook", "install", "--tool", "legato", "--dry-run")
	for _, f := range []string{"HOOK.yaml", "stop-analyze.sh"} {
		if !strings.Contains(r.stdout, "would be created   "+filepath.Join(dir, f)) {
			t.Errorf("dry run does not list %s:\n%s", f, r.stdout)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".legato")); err == nil {
		t.Error("a dry run wrote files")
	}

	mustRun(t, home, "hook", "install", "--tool", "legato")
	if _, err := os.Stat(filepath.Join(dir, "HOOK.yaml")); err != nil {
		t.Error(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "stop-analyze.sh")); err != nil || fi.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("stop-analyze.sh missing or not executable: %v", err)
	}
	if r := mustRun(t, home, "hook", "install", "--tool", "legato"); strings.Count(r.stdout, "unchanged") != 2 {
		t.Errorf("a second install should change nothing:\n%s", r.stdout)
	}

	other := filepath.Join(home, ".legato", "managed-hooks", "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun(t, home, "hook", "uninstall", "--tool", "legato", "--dry-run")
	if _, err := os.Stat(dir); err != nil {
		t.Error("a dry-run uninstall removed the folder")
	}
	mustRun(t, home, "hook", "uninstall", "--tool", "legato")
	if _, err := os.Stat(dir); err == nil {
		t.Error("uninstall left the folder")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("uninstall removed another hook's folder")
	}
}

// release is an installed release: scripts/release.sh's folder, reached
// through a `current` link as the operator's is.
func release(t *testing.T) (root, bin string) {
	t.Helper()
	root = t.TempDir()
	script, _ := filepath.Abs(filepath.Join("..", "scripts", "release.sh"))
	c := exec.Command("bash", script, filepath.Join(root, "abc123"))
	c.Env = append(os.Environ(), "CODEEVAL_RELEASE_BIN="+binary)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("release.sh: %v\n%s", err, out)
	}
	if err := os.Symlink("abc123", filepath.Join(root, "current")); err != nil {
		t.Fatal(err)
	}
	return root, filepath.Join(root, "current", "codeeval")
}

func runBin(t *testing.T, bin, home string, args ...string) run {
	t.Helper()
	old := binary
	binary = bin
	defer func() { binary = old }()
	return runIn(t, home, args...)
}

func TestReleaseShipsTheLegatoHook(t *testing.T) {
	root, _ := release(t)
	home := t.TempDir()
	mustRun(t, home, "hook", "install", "--tool", "legato", "--copy")
	for _, f := range []string{"HOOK.yaml", "stop-analyze.sh"} {
		want, err := os.ReadFile(filepath.Join(legatoFolder(home), f))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(root, "abc123", "legato-hook", f))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("the release's %s is not what the command writes (%v)", f, err)
		}
	}
}

func TestLegatoHookLinksAnInstalledRelease(t *testing.T) {
	root, bin := release(t)
	home := t.TempDir()
	dir := legatoFolder(home)
	install := func(args ...string) run {
		t.Helper()
		r := runBin(t, bin, home, append([]string{"hook", "install", "--tool", "legato"}, args...)...)
		if r.code != 0 {
			t.Fatalf("install %v: exit %d\n%s", args, r.code, r.stderr)
		}
		return r
	}
	install("--dry-run")
	if _, err := os.Lstat(dir); err == nil {
		t.Error("a dry run linked the folder")
	}
	install()
	want := filepath.Join(root, "current", "legato-hook")
	if got, err := os.Readlink(dir); err != nil || got != want {
		t.Fatalf("link = %q (%v), want %s", got, err, want)
	}
	if r := install(); !strings.Contains(r.stdout, "unchanged") {
		t.Errorf("a second install should change nothing:\n%s", r.stdout)
	}
	install("--copy")
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("--copy should replace the link with files: %v", err)
	}
	install()
	if _, err := os.Readlink(dir); err != nil {
		t.Errorf("installing again should replace CodeEval's own files with the link: %v", err)
	}
	if r := runBin(t, bin, home, "hook", "uninstall", "--tool", "legato"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if _, err := os.Lstat(dir); err == nil {
		t.Error("uninstall left the link")
	}
	if _, err := os.Stat(filepath.Join(want, "HOOK.yaml")); err != nil {
		t.Errorf("uninstall followed the link into the release: %v", err)
	}
}

func TestLegatoHookLeavesOtherFilesAlone(t *testing.T) {
	_, bin := release(t)
	home := t.TempDir()
	dir := legatoFolder(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(dir, "HOOK.yaml")
	os.WriteFile(theirs, []byte("name: codeeval\n"), 0o644)
	for _, args := range [][]string{{"install"}, {"install", "--copy"}, {"uninstall"}} {
		r := runBin(t, bin, home, append([]string{"hook", args[0], "--tool", "legato"}, args[1:]...)...)
		if r.code == 0 || !strings.Contains(r.stderr, "not written by codeeval") {
			t.Errorf("%v over somebody else's hook: exit %d %s", args, r.code, r.stderr)
		}
	}
	if b, _ := os.ReadFile(theirs); string(b) != "name: codeeval\n" {
		t.Error("somebody else's HOOK.yaml was changed")
	}

	os.Remove(theirs)
	mustRun(t, home, "hook", "install", "--tool", "legato", "--copy")
	note := filepath.Join(dir, "notes.txt")
	os.WriteFile(note, []byte("mine"), 0o644)
	if r := runBin(t, bin, home, "hook", "install", "--tool", "legato"); r.code == 0 {
		t.Error("linking must not drop a file CodeEval did not write")
	}
	mustRun(t, home, "hook", "uninstall", "--tool", "legato")
	if _, err := os.Stat(note); err != nil {
		t.Error("uninstall removed a file CodeEval did not write")
	}
}

func TestLegatoHookPinnedBinary(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "codeeval")
	mustRun(t, home, "hook", "install", "--tool", "legato", "--dir", dir, "--bin", binary)
	b, err := os.ReadFile(filepath.Join(dir, "HOOK.yaml"))
	if err != nil || !strings.Contains(string(b), `command: "CODEEVAL_BIN='`+binary+`' ./stop-analyze.sh"`) {
		t.Errorf("--bin is not in the manifest (%v):\n%s", err, b)
	}
}

// The manifest follows Legato's rules (internal/engine/managedhooks there).
func TestLegatoManifest(t *testing.T) {
	home := t.TempDir()
	mustRun(t, home, "hook", "install", "--tool", "legato")
	b, err := os.ReadFile(filepath.Join(legatoFolder(home), "HOOK.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	field := func(pattern string) string {
		t.Helper()
		m := regexp.MustCompile("(?m)^" + pattern).FindSubmatch(b)
		if m == nil {
			t.Fatalf("HOOK.yaml has no %s:\n%s", pattern, b)
		}
		return string(m[1])
	}
	if got, want := field(`name: (\S+)$`), filepath.Base(legatoFolder(home)); got != want {
		t.Errorf("name %q, want the folder's name %q", got, want)
	}
	if got := field(`agent_tools: \[(.*?)\]`); got != "claude-code, chimera" {
		t.Errorf("agent_tools %q", got)
	}
	if got := field(`resources: \[(.*?)\]`); got != "codeeval" {
		t.Errorf("resources %q", got)
	}
	if n, err := strconv.Atoi(field(`    timeout: (\d+)`)); err != nil || n <= 0 || n > 50 {
		t.Errorf("stop timeout %d (%v), want at most 50", n, err)
	}
	if got := field(`    command: (\S+)$`); got != "./stop-analyze.sh" {
		t.Errorf("command %q", got)
	}

	// A repository with the Claude Code hook has the same check: the pattern
	// matches every command that install writes.
	yields := regexp.MustCompile(field(`  claude_code_command: '(.*)'$`))
	project := t.TempDir()
	git(t, project, "init", "-q")
	mustRun(t, project, "hook", "install", "--tool", "claude-code", "--bin", binary)
	b, err = os.ReadFile(filepath.Join(project, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	commands := 0
	for event, groups := range settings.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				commands++
				if !yields.MatchString(h.Command) {
					t.Errorf("yields_to does not match the %s command %q", event, h.Command)
				}
			}
		}
	}
	if commands < 2 {
		t.Errorf("found %d commands in the generated settings.json", commands)
	}
}

// Without a HOOK.yaml of CodeEval's, a script in the folder is the user's.
func TestLegatoHookKeepsAScriptItDidNotWrite(t *testing.T) {
	_, bin := release(t)
	home := t.TempDir()
	dir := legatoFolder(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(dir, "stop-analyze.sh")
	os.WriteFile(theirs, []byte("#!/bin/sh\necho mine\n"), 0o644)
	for _, args := range [][]string{{"--copy"}, {"--copy", "--dry-run"}, {}, {"--dry-run"}} {
		r := runBin(t, bin, home, append([]string{"hook", "install", "--tool", "legato"}, args...)...)
		if r.code == 0 || !strings.Contains(r.stderr, "not written by codeeval") {
			t.Errorf("install %v over the user's script: exit %d %s", args, r.code, r.stderr)
		}
		b, _ := os.ReadFile(theirs)
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || string(b) != "#!/bin/sh\necho mine\n" {
			t.Fatalf("install %v changed the folder: %v %q", args, entries, b)
		}
	}
	// An empty folder holds nothing to lose.
	os.Remove(theirs)
	for _, args := range [][]string{{}, {"--copy"}} {
		if r := runBin(t, bin, home, append([]string{"hook", "install", "--tool", "legato"}, args...)...); r.code != 0 {
			t.Errorf("install %v: %s", args, r.stderr)
		}
	}
}
