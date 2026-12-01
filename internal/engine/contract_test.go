package engine_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/engine"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/languages"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/report"
	"github.com/cameron/code-evaluator/internal/scorev2"
)

// toyAdapter is a minimal second language: each "def NAME" line is a
// function. It declares only the symbols capability, so nothing that needs
// complexity, fingerprints or dependencies measures it.
type toyAdapter struct{}

func (toyAdapter) ID() string           { return "toy" }
func (toyAdapter) Version() string      { return "toy/1" }
func (toyAdapter) Extensions() []string { return []string{".toy"} }
func (toyAdapter) Capabilities() map[lang.Capability]string {
	return map[lang.Capability]string{lang.CapSymbols: "def lines"}
}
func (toyAdapter) Limits() []string          { return []string{"toy"} }
func (toyAdapter) IsTestPath(string) bool    { return false }
func (toyAdapter) PackageOf(p string) string { return p }
func (toyAdapter) Parse(src []byte) (*model.ParsedFile, error) {
	pf := &model.ParsedFile{}
	for i, l := range strings.Split(string(src), "\n") {
		if name, ok := strings.CutPrefix(l, "def "); ok {
			pf.Symbols = append(pf.Symbols, model.Symbol{Name: name, Kind: model.KindFunction, StartLine: i + 1, EndLine: i + 1, ExactFP: name})
		}
	}
	return pf, nil
}
func (toyAdapter) BuildGraph(lang.GraphInput) (*lang.Graph, []model.Diagnostic) { return nil, nil }

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// A language registered through the public API is indexed and measured by
// scoring v2 for the capabilities it declares, and counted in coverage,
// without any change to the scoring code; a duplicate registration fails.
func TestLanguageRegistrationContract(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q")
	write("go.mod", "module example.com/toy\n\ngo 1.22\n")
	write("a/a.go", "package a\n\nfunc A() int { return 1 }\n")
	write("lib/x.toy", "def alpha\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "base")
	git(t, dir, "tag", "base")
	write("lib/x.toy", "def alpha\ndef beta\n")
	write("a/a.go", "package a\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n")
	git(t, dir, "commit", "-qam", "target")

	langs := languages.Default()
	if err := langs.Register(toyAdapter{}); err != nil {
		t.Fatal(err)
	}
	if err := langs.Register(toyAdapter{}); err == nil {
		t.Fatal("duplicate language registration must fail")
	}
	cfg := config.Default()
	ev, err := engine.New(engine.Options{RepoPath: dir, Config: cfg, Langs: langs})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	_, base, err := ev.ResolveSnapshot("base")
	if err != nil {
		t.Fatal(err)
	}
	_, target, err := ev.ResolveSnapshot("HEAD")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := ev.ChangeSet(base, target)
	if err != nil {
		t.Fatal(err)
	}
	var added []string
	for _, sc := range cs.Symbols {
		if sc.Status == "added" {
			added = append(added, sc.Target.Name)
		}
	}
	slices.Sort(added)
	if strings.Join(added, ",") != "B,beta" {
		t.Fatalf("the change should see Go and toy symbols added: %v", added)
	}
	a := scorev2.Analyze(target, cfg, scorev2.DefaultWeights())
	var toy bool
	for _, l := range a.Coverage.Languages {
		toy = toy || l.Language == "toy" && l.Supported && l.Files == 1
	}
	if !toy {
		t.Fatalf("toy coverage missing: %+v", a.Coverage)
	}
	// The toy file declares no complexity: its callables are not measured
	// as changed callables, and nothing fails on them.
	ck := scorev2.NewCheckReport("toy", cfg.Hash(), report.Revision{Ref: "base"}, report.Revision{Ref: "HEAD"}, base, target,
		scorev2.Analyze(base, cfg, scorev2.DefaultWeights()), a, cs, scorev2.Scope{}, "new-debt")
	if ck.Changed.Added != 1 || ck.Failed {
		t.Fatalf("check over a toy change: %+v failed=%v", ck.Changed, ck.Failed)
	}
}
