package e2e

import (
	"os"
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
	if _, err := os.Stat(filepath.Join(dir, field(`    page: (\S+\.html)$`))); err != nil {
		t.Errorf("the page is missing: %v", err)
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
