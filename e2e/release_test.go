package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// script runs scripts/NAME in dir with env added and returns its stdout
// and exit code.
func script(t *testing.T, dir string, env []string, name string, args ...string) (string, int) {
	t.Helper()
	path, _ := filepath.Abs(filepath.Join("..", "scripts", name))
	c := exec.Command("bash", append([]string{path}, args...)...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	out, err := c.Output()
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out), ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

func TestNextVersion(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.hooksPath=/dev/null"}, args...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "base")
	next := func(bump string) string {
		t.Helper()
		out, code := script(t, repo, nil, "next-version.sh", bump)
		if code != 0 {
			t.Fatalf("next-version.sh %s exited %d", bump, code)
		}
		return strings.TrimSpace(out)
	}

	// No tag yet: the base is 0.9.3.
	for bump, want := range map[string]string{"patch": "0.9.4", "minor": "0.10.0", "major": "1.0.0"} {
		if got := next(bump); got != want {
			t.Errorf("untagged %s = %s, want %s", bump, got, want)
		}
	}

	// The highest tag by number, not by text; other tags are ignored.
	for _, tag := range []string{"v1.2.9", "v1.10.0", "v1.9.3", "v2.0.0-rc1", "latest", "v3"} {
		git("tag", tag)
	}
	for bump, want := range map[string]string{"patch": "1.10.1", "minor": "1.11.0", "major": "2.0.0"} {
		if got := next(bump); got != want {
			t.Errorf("%s = %s, want %s", bump, got, want)
		}
	}

	if _, code := script(t, repo, nil, "next-version.sh", "huge"); code != 2 {
		t.Errorf("an unknown bump exited %d, want 2", code)
	}
}

func TestChangelogStampAndNotes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "CHANGELOG.md")
	const original = "# Changelog\n\n## Unreleased\n\n- New thing.\n\n- Fixed thing.\n\n## 1.0.0 (2026-12-01)\n\n- First.\n"
	if err := os.WriteFile(file, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"CHANGELOG=" + file}

	if out, code := script(t, "", env, "changelog.sh", "notes"); code != 0 || out != "- New thing.\n\n- Fixed thing.\n" {
		t.Errorf("unreleased notes = %q (exit %d)", out, code)
	}
	if _, code := script(t, "", env, "changelog.sh", "stamp", "1.1.0", "2026-12-04"); code != 0 {
		t.Fatalf("stamp exited %d", code)
	}
	b, _ := os.ReadFile(file)
	want := "# Changelog\n\n## Unreleased\n\n## 1.1.0 (2026-12-04)\n\n- New thing.\n\n- Fixed thing.\n\n## 1.0.0 (2026-12-01)\n\n- First.\n"
	if string(b) != want {
		t.Errorf("stamped changelog:\n%s\nwant:\n%s", b, want)
	}
	if out, code := script(t, "", env, "changelog.sh", "notes", "1.1.0"); code != 0 || out != "- New thing.\n\n- Fixed thing.\n" {
		t.Errorf("1.1.0 notes = %q (exit %d)", out, code)
	}
	if out, code := script(t, "", env, "changelog.sh", "notes", "1.0.0"); code != 0 || out != "- First.\n" {
		t.Errorf("1.0.0 notes = %q (exit %d)", out, code)
	}

	// Nothing to release, and a version that is already there, both refuse.
	if _, code := script(t, "", env, "changelog.sh", "notes"); code != 1 {
		t.Errorf("empty unreleased notes exited %d, want 1", code)
	}
	if _, code := script(t, "", env, "changelog.sh", "stamp", "1.1.0", "2026-12-05"); code != 1 {
		t.Errorf("stamping 1.1.0 twice exited %d, want 1", code)
	}
}
