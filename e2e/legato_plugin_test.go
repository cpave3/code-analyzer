package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func pluginFolder(home string) string {
	return filepath.Join(home, ".legato", "plugins", "codeeval")
}

var pluginFiles = []string{"PLUGIN.yaml", "run.sh", "index.html"}

func TestLegatoPluginInstall(t *testing.T) {
	home := t.TempDir()
	dir := pluginFolder(home)

	r := mustRun(t, home, "plugin", "install", "--tool", "legato", "--dry-run")
	for _, f := range pluginFiles {
		if !strings.Contains(r.stdout, "would be created   "+filepath.Join(dir, f)) {
			t.Errorf("dry run does not list %s:\n%s", f, r.stdout)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".legato")); err == nil {
		t.Error("a dry run wrote files")
	}

	r = mustRun(t, home, "plugin", "install", "--tool", "legato")
	for _, f := range pluginFiles {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
	if fi, err := os.Stat(filepath.Join(dir, "run.sh")); err != nil || fi.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("run.sh missing or not executable: %v", err)
	}
	if !strings.Contains(r.stdout, "Settings > Agents > Plugins") {
		t.Errorf("the install does not say where the plugin is turned off:\n%s", r.stdout)
	}
	if r := mustRun(t, home, "plugin", "install", "--tool", "legato"); strings.Count(r.stdout, "unchanged") != len(pluginFiles) {
		t.Errorf("a second install should change nothing:\n%s", r.stdout)
	}

	// The plugin and the hook are separate installs.
	mustRun(t, home, "hook", "install", "--tool", "legato")
	mustRun(t, home, "plugin", "uninstall", "--tool", "legato")
	if _, err := os.Stat(dir); err == nil {
		t.Error("uninstall left the folder")
	}
	if _, err := os.Stat(filepath.Join(legatoFolder(home), "HOOK.yaml")); err != nil {
		t.Errorf("removing the plugin removed the hook: %v", err)
	}
}

// A release ships the plugin; installing from it links the release's folder,
// so moving `current` upgrades the plugin.
func TestLegatoPluginLinksAnInstalledRelease(t *testing.T) {
	home := t.TempDir()
	root := standardRoot(home)
	bin := releaseIn(t, root)
	if r := runBin(t, bin, home, "plugin", "install", "--tool", "legato"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	want := filepath.Join(root, "current", "legato-plugin")
	if got, err := os.Readlink(pluginFolder(home)); err != nil || got != want {
		t.Fatalf("link = %q (%v), want %s", got, err, want)
	}
	for _, f := range pluginFiles {
		if _, err := os.Stat(filepath.Join(want, f)); err != nil {
			t.Errorf("the release does not ship %s: %v", f, err)
		}
	}
	if got := requiredPath(t, filepath.Join(want, "PLUGIN.yaml")); got != "~/.local/share/codeeval/current" {
		t.Errorf("the release requires %s", got)
	}
	if r := runBin(t, bin, home, "plugin", "install", "--tool", "legato", "--copy"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if got := requiredPath(t, filepath.Join(pluginFolder(home), "PLUGIN.yaml")); got != filepath.Join(root, "current") {
		t.Errorf("--copy requires %s", got)
	}
}

func TestLegatoPluginLeavesOtherFilesAlone(t *testing.T) {
	home := t.TempDir()
	dir := pluginFolder(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(dir, "PLUGIN.yaml")
	os.WriteFile(theirs, []byte("name: codeeval\n"), 0o644)
	for _, action := range []string{"install", "uninstall"} {
		r := runIn(t, home, "plugin", action, "--tool", "legato")
		if r.code == 0 || !strings.Contains(r.stderr, "not written by codeeval") {
			t.Errorf("%s over somebody else's plugin: exit %d %s", action, r.code, r.stderr)
		}
	}
	if b, _ := os.ReadFile(theirs); string(b) != "name: codeeval\n" {
		t.Error("somebody else's PLUGIN.yaml was changed")
	}
}

// The manifest follows Legato's rules (internal/engine/plugins there).
func TestLegatoPluginManifest(t *testing.T) {
	home := t.TempDir()
	mustRun(t, home, "plugin", "install", "--tool", "legato", "--bin", binary)
	dir := pluginFolder(home)
	b, err := os.ReadFile(filepath.Join(dir, "PLUGIN.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	field := func(pattern string) string {
		t.Helper()
		m := regexp.MustCompile("(?m)^" + pattern).FindSubmatch(b)
		if m == nil {
			t.Fatalf("PLUGIN.yaml has no %s:\n%s", pattern, b)
		}
		return string(m[1])
	}
	if got := field(`name: (\S+)$`); got != filepath.Base(dir) {
		t.Errorf("name %q, want the folder's name", got)
	}
	if got := field(`    label: (.+)$`); len(got) > 24 {
		t.Errorf("label %q is over 24 characters", got)
	}
	page, err := os.ReadFile(filepath.Join(dir, field(`    page: (\S+\.html)$`)))
	if err != nil {
		t.Errorf("the page is missing: %v", err)
	}
	// Legato's frame loads nothing from the network, and a module script
	// there cannot import another file: the page holds its script and styles.
	if m := regexp.MustCompile(`<(script|link)\b[^>]*\b(src|href)=`).Find(page); m != nil {
		t.Errorf("the page loads a file (%s); build it with task web:plugin", m)
	}
	if !regexp.MustCompile(`<script type="module">`).Match(page) {
		t.Error("the page has no script of its own: build it with task web:plugin")
	}
	if got := field(`    command: \[(.*)\]$`); got != "./run.sh" {
		t.Errorf("command %q", got)
	}
	if n, err := strconv.Atoi(field(`    timeout: (\d+)`)); err != nil || n <= 0 || n > 600 {
		t.Errorf("timeout %d (%v), want at most 600", n, err)
	}
	for _, m := range regexp.MustCompile(`(?m)^      \w+: \{type: (\w+)`).FindAllSubmatch(b, -1) {
		if !slices.Contains([]string{"commit", "string", "bool", "choice"}, string(m[1])) {
			t.Errorf("argument type %s, which Legato refuses", m[1])
		}
	}
	// A pinned binary is the path the action requires: actions get none of
	// the environment, so the manifest's command stays as it is.
	if got := requiredPath(t, filepath.Join(dir, "PLUGIN.yaml")); got != binary {
		t.Errorf("--bin requires %s", got)
	}
}

// runAction runs the plugin's action as Legato does: from the plugin's
// folder, in the agent's work tree, with none of the environment but
// Legato's variables, and the arguments and context as JSON on stdin.
func runAction(t *testing.T, a *legatoAgent, codeeval string, args map[string]any) (run, map[string]any) {
	t.Helper()
	plugin := filepath.Join(t.TempDir(), "codeeval")
	mustRun(t, t.TempDir(), "plugin", "install", "--tool", "legato", "--copy", "--dir", plugin)
	// The context holds the same keys as the arguments: only args counts.
	in, _ := json.Marshal(map[string]any{"version": 1, "plugin": "codeeval", "action": "analyze", "args": args,
		"context": map[string]any{"work_tree": a.work, "base": "0000000000000000000000000000000000000000", "tree": true, "checks": "quick",
			"changes": map[string]any{"commits": []map[string]any{{"sha": "0123", "subject": `"from": "deadbeef", "to": "x"`}}}}})
	c := exec.Command(filepath.Join(plugin, "run.sh"))
	c.Dir = a.work
	c.Stdin = strings.NewReader(string(in))
	c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "GIT_OPTIONAL_LOCKS=0", "LEGATO_SANDBOXED=1",
		"LEGATO_PLUGIN_DIR=" + plugin, "LEGATO_PLUGIN_WORK_TREE=" + a.work, "LEGATO_PLUGIN_PATH_CODEEVAL=" + codeeval}
	var out, errb strings.Builder
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	r := run{stdout: out.String(), stderr: errb.String()}
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if r.code == 0 {
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
			t.Fatalf("the action's output is not JSON: %v\n%s", err, r.stdout)
		}
	}
	return r, report
}

func reportCommit(report map[string]any, side string) string {
	s, _ := report[side].(map[string]any)
	c, _ := s["commit"].(string)
	return c
}

func TestLegatoPluginAnalyzesARange(t *testing.T) {
	a := newLegatoAgent(t)
	from := a.git("rev-parse", "HEAD")
	a.write("b.go", "package m\n"+branchy("Branchy", 20))
	a.commit("add Branchy")
	to := a.git("rev-parse", "HEAD")
	a.write("c.go", "package m\n"+branchy("Later", 20)) // uncommitted: not in a commit range

	r, report := runAction(t, a, filepath.Dir(binary), map[string]any{"from": from, "to": to})
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.stderr)
	}
	if reportCommit(report, "base") != from || reportCommit(report, "target") != to {
		t.Errorf("analysed %s..%s, want %s..%s", reportCommit(report, "base"), reportCommit(report, "target"), from, to)
	}
	if report["checks"] != "all" {
		t.Errorf("checks %v, want all by default", report["checks"])
	}
	if out := r.stdout; !strings.Contains(out, "Branchy") || strings.Contains(out, "Later") {
		t.Error("the report is not of the commits asked for")
	}
}

func TestLegatoPluginAnalyzesTheWorkingTree(t *testing.T) {
	a := newLegatoAgent(t)
	from := a.git("rev-parse", "HEAD")
	a.write("b.go", "package m\n"+branchy("Uncommitted", 20))

	r, report := runAction(t, a, filepath.Join(filepath.Dir(binary), "codeeval"), map[string]any{"from": from, "tree": true, "checks": "quick"})
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.stderr)
	}
	if got := reportCommit(report, "target"); got != "WORKTREE" {
		t.Errorf("target %s, want the working tree", got)
	}
	if report["checks"] != "quick" || !strings.Contains(r.stdout, "Uncommitted") {
		t.Errorf("checks %v; the report should be the quick check of the uncommitted change", report["checks"])
	}
}

func TestLegatoPluginSaysHowToInstallCodeeval(t *testing.T) {
	a := newLegatoAgent(t)
	r, _ := runAction(t, a, filepath.Join(t.TempDir(), "missing"), map[string]any{"from": a.git("rev-parse", "HEAD")})
	if r.code != 127 || !strings.Contains(r.stderr, "codeeval plugin install --tool legato") {
		t.Errorf("exit %d, want 127 with how to install:\n%s", r.code, r.stderr)
	}
}
