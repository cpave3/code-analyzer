package engine_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/engine"
	"github.com/cameron/code-evaluator/internal/fixturerepo"
	"github.com/cameron/code-evaluator/internal/languages"
)

// changeSet is the change from base to a variant of the edge fixture.
func changeSet(t *testing.T, variant string) *change.Set {
	t.Helper()
	list, err := fixturerepo.Load("../../testdata/fixtures")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(s fixturerepo.Scenario) bool { return s.Name == "edge" })
	dir := t.TempDir()
	if _, err := list[i].BuildRepo(dir); err != nil {
		t.Fatal(err)
	}
	ev, err := engine.New(engine.Options{RepoPath: dir, Config: config.Default(), Langs: languages.Default()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ev.Close)
	_, base, err := ev.ResolveSnapshot("base")
	if err != nil {
		t.Fatal(err)
	}
	_, target, err := ev.ResolveSnapshot(variant)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := ev.ChangeSet(base, target)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// The statuses lineage, unrelated-churn and the structure gate rely on, no
// longer visible in any report's JSON: a renamed file moves every symbol in
// it, and a renamed function is renamed (from its old name), not deleted and
// added, while its caller is modified.
func TestChangeSetRenameStatuses(t *testing.T) {
	cs := changeSet(t, "rename-only")
	if len(cs.Files) != 1 || cs.Files[0].Status != "renamed" || cs.Files[0].OldPath != "util/util.go" {
		t.Fatalf("want one renamed file from util/util.go: %+v", cs.Files)
	}
	if len(cs.Symbols) == 0 {
		t.Fatal("a moved file's symbols must be listed as moved")
	}
	for _, s := range cs.Symbols {
		if s.Status != change.SymMoved || s.Base == nil || s.Target == nil || s.Base.File != "util/util.go" || s.Target.File == s.Base.File {
			t.Errorf("%s: %s (%v → %v), want moved", s.Primary().Name, s.Status, s.Base, s.Target)
		}
	}

	cs = changeSet(t, "rename-symbol")
	var got []string
	for _, s := range cs.Symbols {
		from := ""
		if s.Status == change.SymRenamed {
			from = " from " + s.Base.Name
		}
		got = append(got, s.Target.Name+" "+s.Status+from)
	}
	slices.Sort(got)
	if strings.Join(got, ", ") != "Greet modified, normalize renamed from helper" {
		t.Errorf("rename-symbol: %v", got)
	}
}
