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

// releaseIn installs a release in root: scripts/release.sh's folder, reached
// through a `current` link as the operator's is.
func releaseIn(t *testing.T, root string) (bin string) {
	t.Helper()
	script, _ := filepath.Abs(filepath.Join("..", "scripts", "release.sh"))
	c := exec.Command("bash", script, filepath.Join(root, "abc123"))
	c.Env = append(os.Environ(), "CODEEVAL_RELEASE_BIN="+binary)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("release.sh: %v\n%s", err, out)
	}
	if err := os.Symlink("abc123", filepath.Join(root, "current")); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, "current", "codeeval")
}

// standardRoot is where releases go: what a release's HOOK.yaml requires.
func standardRoot(home string) string {
	return filepath.Join(home, ".local", "share", "codeeval")
}

// requiredPath is the one path of a manifest's requires, in the shape
// Legato documents for requires.paths (LEG-730), in a hook's manifest or a
// plugin's. A path with characters of its own is a JSON string, which is
// YAML too.
func requiredPath(t *testing.T, manifest string) string {
	t.Helper()
	b, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^requires:\n  paths:\n    - name: codeeval\n      path: (.+)\n(?:[a-z]|  commands:)`).FindSubmatch(b)
	if m == nil {
		t.Fatalf("%s has no requires.paths:\n%s", manifest, b)
	}
	var path string
	if json.Unmarshal(m[1], &path) != nil {
		path = string(m[1])
	}
	return path
}

func runBin(t *testing.T, bin, home string, args ...string) run {
	t.Helper()
	old := binary
	binary = bin
	defer func() { binary = old }()
	return runIn(t, home, args...)
}

// A release does not know where it will be installed: its manifest requires
// the standard place, not the folder it was built in.
func TestReleaseShipsTheLegatoHook(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	releaseIn(t, root)
	mustRun(t, home, "hook", "install", "--tool", "legato", "--copy")
	want, err := os.ReadFile(filepath.Join(legatoFolder(home), "stop-analyze.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "abc123", "legato-hook", "stop-analyze.sh")
	got, err := os.ReadFile(script)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("the release's stop-analyze.sh is not what the command writes (%v)", err)
	}
	if fi, err := os.Stat(script); err != nil || fi.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("the release's stop-analyze.sh is not executable: %v", err)
	}
	if got := requiredPath(t, filepath.Join(root, "abc123", "legato-hook", "HOOK.yaml")); got != "~/.local/share/codeeval/current" {
		t.Errorf("the release requires %s", got)
	}
	// The release copies HOOK.yaml verbatim from the source: it must not
	// regain an agent_tools allowlist in packaging.
	if release, err := os.ReadFile(filepath.Join(root, "abc123", "legato-hook", "HOOK.yaml")); err != nil || regexp.MustCompile(`(?m)^agent_tools:`).Match(release) {
		t.Errorf("the release's HOOK.yaml restricts agent_tools (%v):\n%s", err, release)
	}
}

// The files an install writes require the install they came from.
func TestLegatoHookRequiresTheInstall(t *testing.T) {
	for _, c := range []struct {
		name string
		// install makes an install under root; its binary, and what the
		// manifest should require.
		install func(t *testing.T, root string) (bin, want string)
		args    []string
	}{
		// Not its folder: Legato makes what a hook requires read-only, and
		// agents build there.
		{"a build requires its binary alone", func(t *testing.T, root string) (string, string) {
			bin := filepath.Join(root, "bin", "codeeval")
			if out, err := exec.Command("install", "-D", binary, bin).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			return bin, bin
		}, nil},
		{"a build reached through a link requires the binary it leads to", func(t *testing.T, root string) (string, string) {
			bin := filepath.Join(root, "codeeval")
			if out, err := exec.Command("cp", binary, bin).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			link := filepath.Join(t.TempDir(), "codeeval")
			if err := os.Symlink(bin, link); err != nil {
				t.Fatal(err)
			}
			return link, bin
		}, nil},
		{"a release requires its current link", func(t *testing.T, root string) (string, string) {
			return releaseIn(t, root), filepath.Join(root, "current")
		}, nil},
		{"a release that is not current requires its own folder", func(t *testing.T, root string) (string, string) {
			releaseIn(t, root)
			os.Remove(filepath.Join(root, "current"))
			return filepath.Join(root, "abc123", "codeeval"), filepath.Join(root, "abc123")
		}, nil},
		{"a binary of another name is required itself", func(t *testing.T, root string) (string, string) {
			bin := filepath.Join(root, "codeeval-next")
			if out, err := exec.Command("cp", binary, bin).CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			return bin, bin
		}, nil},
		{"--bin is required itself", func(t *testing.T, root string) (string, string) {
			return binary, binary
		}, []string{"--bin", binary}},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Characters YAML gives a meaning.
			root := filepath.Join(t.TempDir(), "o'ne: #two")
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatal(err)
			}
			root, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			bin, want := c.install(t, root)
			home := t.TempDir()
			if r := runBin(t, bin, home, append([]string{"hook", "install", "--tool", "legato"}, c.args...)...); r.code != 0 {
				t.Fatal(r.stderr)
			} else if !strings.Contains(r.stdout, want) {
				t.Errorf("the command does not say what the hook needs:\n%s", r.stdout)
			}
			if fi, err := os.Lstat(legatoFolder(home)); err != nil || !fi.IsDir() {
				t.Fatalf("the files were not written: %v", err)
			}
			got := requiredPath(t, filepath.Join(legatoFolder(home), "HOOK.yaml"))
			if got != want {
				t.Errorf("requires %s, want %s", got, want)
			}
		})
	}
}

func TestLegatoHookLinksAnInstalledRelease(t *testing.T) {
	home := t.TempDir()
	root := standardRoot(home)
	bin := releaseIn(t, root)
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
	if got := requiredPath(t, filepath.Join(dir, "HOOK.yaml")); got != filepath.Join(root, "current") {
		t.Errorf("--copy requires %s", got)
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
	home := t.TempDir()
	bin := releaseIn(t, standardRoot(home))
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
	// No agent_tools allowlist: Legato's documented default when it is
	// absent is every compatible adapter, so the hook runs on all of them
	// unless opted out in Legato. Re-adding one would silently drop
	// adapters such as Pi that CodeEval has never listed.
	if regexp.MustCompile(`(?m)^agent_tools:`).Match(b) {
		t.Errorf("HOOK.yaml restricts agent_tools; the default (every compatible adapter) should apply:\n%s", b)
	}
	// The duplicate detection that used to live beside the allowlist is
	// kept: yields_to still names the Claude Code and Chimera hooks.
	for _, want := range []string{
		`  claude_code_command:`,
		`  chimera_hook:`,
	} {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(want)).Match(b) {
			t.Errorf("HOOK.yaml no longer yields to %q:\n%s", want, b)
		}
	}
	// Legato turns a hook off when a resource it names is not defined.
	if regexp.MustCompile(`(?m)^resources:`).Match(b) {
		t.Errorf("the manifest names a resource:\n%s", b)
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
	home := t.TempDir()
	bin := releaseIn(t, standardRoot(home))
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
