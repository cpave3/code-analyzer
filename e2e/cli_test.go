// Package e2e exercises the real codeeval binary as a subprocess against
// fixture Git repositories built from testdata/fixtures.
package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/fixturerepo"
)

var (
	binary    string
	fixtures  = filepath.Join("..", "testdata", "fixtures")
	repos     = map[string]string{} // scenario -> repo path
	refs      = map[string]map[string]string{}
	scenarios = map[string]fixturerepo.Scenario{}
	workDir   string
)

func TestMain(m *testing.M) {
	code, err := setup(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "setup:", err)
		code = 1
	}
	if workDir != "" {
		os.RemoveAll(workDir)
	}
	os.Exit(code)
}

func setup(m *testing.M) (int, error) {
	var err error
	workDir, err = os.MkdirTemp("", "codeeval-e2e-")
	if err != nil {
		return 1, err
	}
	binary = filepath.Join(workDir, "codeeval")
	build := exec.Command("go", "build", "-o", binary, "../cmd/codeeval")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return 1, fmt.Errorf("build: %w", err)
	}
	list, err := fixturerepo.Load(fixtures)
	if err != nil {
		return 1, err
	}
	for _, s := range list {
		dst := filepath.Join(workDir, "repos", s.Name)
		r, err := s.BuildRepo(dst)
		if err != nil {
			return 1, fmt.Errorf("%s: %w", s.Name, err)
		}
		repos[s.Name], refs[s.Name], scenarios[s.Name] = dst, r, s
	}
	return m.Run(), nil
}

type run struct {
	code   int
	stdout string
	stderr string
}

func cli(t *testing.T, args ...string) run {
	t.Helper()
	cmd := exec.Command(binary, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return run{code, out.String(), errb.String()}
}

// lineOf returns the 1-based line of the first occurrence of needle in a
// fixture file, so evidence assertions track the fixture source.
func lineOf(t *testing.T, path, needle string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range strings.Split(string(data), "\n") {
		if strings.Contains(l, needle) {
			return i + 1
		}
	}
	t.Fatalf("%q not in %s", needle, path)
	return 0
}

func TestFixtureVariantsPreserveBehaviour(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test in every fixture variant")
	}
	for name, s := range scenarios {
		for _, v := range append([]string{"base"}, s.Variants...) {
			if reason := s.NoCompile(v); reason != "" {
				t.Logf("%s/%s: not built by design: %s", name, v, reason)
				continue
			}
			t.Run(name+"/"+v, func(t *testing.T) {
				dir := t.TempDir()
				if err := s.Materialize(v, dir); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("go", "test", "./...")
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("go test failed: %v\n%s", err, out)
				}
			})
		}
	}
}

// repoState fingerprints everything a mutation could touch.
func repoState(t *testing.T, dir string) string {
	t.Helper()
	h := sha256.New()
	for _, args := range [][]string{{"rev-parse", "HEAD"}, {"for-each-ref"}, {"status", "--porcelain=v1", "--untracked-files=all"}, {"stash", "list"}, {"worktree", "list", "--porcelain"}} {
		cmd := exec.Command("git", append([]string{"--no-optional-locks"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		h.Write(out)
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, _ := d.Info()
		data, _ := os.ReadFile(p)
		fmt.Fprintf(h, "%s %d %s\n", p, info.ModTime().UnixNano(), sha256.Sum256(data))
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}

func gitT(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.invalid", "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-02T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-02T00:00:00Z", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
