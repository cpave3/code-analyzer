package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// These tests reach, through check, score, analyze and defects, what the
// scoring/v1 tests (evaluate, history) reached before v1 was removed: the
// fixture scenarios, the edge cases of change detection, determinism, the
// read-only guarantee, working-tree mode and first-parent steps.

// factorAt is a short form of a factor: change, kind, file:line symbol.
func factorAt(f scorev2.Factor) string {
	return f.Change + " " + f.Kind + " " + f.Location.File + ":" + itoa(f.Location.StartLine) + " " + f.Location.Symbol
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func relatedSymbols(f scorev2.Factor) []string {
	var out []string
	for _, r := range f.Related {
		out = append(out, r.File+":"+itoa(r.StartLine)+" "+r.Symbol)
	}
	return out
}

// Reimplementing a helper is a new structural clone citing both copies at
// their declarations, in pinned revisions; calling it is not.
func TestReuseVersusReimplementation(t *testing.T) {
	bad, r := checked(t, "reuse", "base", "bad")
	slug := lineOf(t, filepath.Join(fixtures, "reuse/base/text/slug.go"), "func Slugify")
	tag := lineOf(t, filepath.Join(fixtures, "reuse/bad/tags/tags.go"), "func slugTag")
	if len(bad.Factors) != 1 || bad.Factors[0].Kind != "duplication" || bad.Factors[0].Change != "introduced" || r.code != 3 ||
		!slices.Equal(relatedSymbols(bad.Factors[0]), []string{"tags/tags.go:" + itoa(tag) + " slugTag", "text/slug.go:" + itoa(slug) + " Slugify"}) {
		t.Errorf("bad: exit %d %+v", r.code, bad.Factors)
	}
	if bad.Base.Commit != refs["reuse"]["base"] || bad.Target.Commit != refs["reuse"]["bad"] || bad.Base.Tree == "" {
		t.Errorf("revisions not pinned: %+v %+v", bad.Base, bad.Target)
	}
	if good, r := checked(t, "reuse", "base", "good"); len(good.Factors) != 0 || r.code != 0 {
		t.Errorf("good: exit %d %+v", r.code, good.Factors)
	}
}

// Consolidating copies into one shared function removes the clone group
// (base-side evidence); leaving the copies behind worsens it, and the
// dead-code rule reports both orphans as introduced.
func TestConsolidationVersusObsoleteCopies(t *testing.T) {
	good, _ := checked(t, "consolidate", "base", "good")
	fm := lineOf(t, filepath.Join(fixtures, "consolidate/base/orders/orders.go"), "func formatMoney")
	if len(good.Factors) != 0 || len(good.Improved) != 1 || good.Improved[0].Kind != "duplication" ||
		!slices.Contains(relatedSymbols(good.Improved[0]), "orders/orders.go:"+itoa(fm)+" formatMoney") || good.Ledger.Debt.Total >= 0 {
		t.Errorf("good: %+v / %+v", good.Factors, good.Improved)
	}
	// Consolidation into a renamed function is a rename, not a deletion
	// plus an addition: one copy became Format.
	if len(good.API) != 1 || good.API[0].Change != "renamed" || good.API[0].Symbol != "Format" {
		t.Errorf("good API: %+v", good.API)
	}
	bad, _ := checked(t, "consolidate", "base", "bad")
	if len(bad.Factors) != 1 || bad.Factors[0].Change != "worsened" || bad.Factors[0].Metrics["members"] != 3 {
		t.Errorf("bad: %+v", bad.Factors)
	}
	d := cli(t, "defects", "--repo", repos["consolidate"], "--base", "base", "--target", "bad", "--rule", "dead-code/unused-private-function", "--no-cache")
	for _, want := range []string{"invoices/invoices.go:15 (formatAmount)", "orders/orders.go:15 (formatMoney)", "2 (+2 / −0)"} {
		if !strings.Contains(d.stdout, want) {
			t.Errorf("defects missing %q:\n%s", want, d.stdout)
		}
	}
	if d := cli(t, "defects", "--repo", repos["consolidate"], "--base", "base", "--target", "good", "--rule", "dead-code/unused-private-function", "--no-cache"); !strings.Contains(d.stdout, "0 (+0 / −0)") {
		t.Errorf("good leaves no orphans:\n%s", d.stdout)
	}
}

// Extraction moves complexity into new helpers (the existing callable
// drops, the changed scope grows: not net removal); nesting makes the
// existing callable a hotspot.
func TestExtractionVersusNesting(t *testing.T) {
	good, _ := checked(t, "complexity", "base", "good")
	bad, _ := checked(t, "complexity", "base", "bad")
	if g := good.Changed; g.ModifiedCognitive != [2]int{3, 0} || g.Added != 3 || g.NetCognitive <= 0 || len(good.Factors) != 0 {
		t.Errorf("good: %+v %+v", g, good.Factors)
	}
	disc := lineOf(t, filepath.Join(fixtures, "complexity/bad/pricing/pricing.go"), "func Discount")
	if b := bad.Changed; b.ModifiedCognitive != [2]int{3, 17} || len(bad.Factors) != 1 ||
		factorAt(bad.Factors[0]) != "introduced complexity pricing/pricing.go:"+itoa(disc)+" Discount" || bad.Factors[0].Metrics["cyclomatic"] == 0 {
		t.Errorf("bad: %+v %+v", b, bad.Factors)
	}
}

// A configured layering rule: the violation cites the import line; without
// the configuration the same change is not judged on rules.
func TestArchitectureRuleViolation(t *testing.T) {
	bad, _ := checked(t, "layering", "base", "bad", "--config", scenarios["layering"].Config)
	imp := lineOf(t, filepath.Join(fixtures, "layering/bad/internal/store/dump.go"), `"example.com/layering/internal/cli"`)
	if len(bad.Factors) != 1 || factorAt(bad.Factors[0]) != "introduced rule_violation internal/store/dump.go:"+itoa(imp)+" " {
		t.Errorf("bad: %+v", bad.Factors)
	}
	if good, _ := checked(t, "layering", "base", "good", "--config", scenarios["layering"].Config); len(good.Factors) != 0 {
		t.Errorf("good: %+v", good.Factors)
	}
	if un, _ := checked(t, "layering", "base", "bad"); len(un.Factors) != 0 || un.Ledger.Debt.Architecture != 0 {
		t.Errorf("unconfigured rules must not produce violations: %+v", un.Factors)
	}
}

// A cycle introduced is two cycle factors; removing one is improvement.
func TestCycleIntroducedAndRemoved(t *testing.T) {
	in, _ := checked(t, "cycle", "base", "introduce")
	var got []string
	for _, f := range in.Factors {
		got = append(got, f.Change+" "+f.Kind+" "+f.Module)
	}
	if strings.Join(got, ", ") != "introduced cycle a, introduced cycle b" {
		t.Errorf("introduce: %v", got)
	}
	if dec, _ := checked(t, "cycle", "base", "decouple"); len(dec.Factors) != 0 {
		t.Errorf("decouple: %+v", dec.Factors)
	}
	rm, _ := checked(t, "cycle-removal", "base", "remove")
	if len(rm.Factors) != 0 || len(rm.Improved) != 2 || rm.Improved[0].Kind != "cycle" || rm.Ledger.Debt.Architecture >= 0 {
		t.Errorf("remove: %+v %+v", rm.Factors, rm.Improved)
	}
	before, after := snapshotV2(t, "cycle-removal", "base"), snapshotV2(t, "cycle-removal", "remove")
	if before.Codebase.Components.CycleUnits != 2 || after.Codebase.Components.CycleUnits != 0 {
		t.Errorf("units in cycles %d → %d", before.Codebase.Components.CycleUnits, after.Codebase.Components.CycleUnits)
	}
}

// Both scope variants fix the same bug; neither changes complexity or
// duplication (the unrelated churn is TestUnrelatedChurnIsAsked).
func TestFocusedVersusUnrelatedChurnStructure(t *testing.T) {
	for _, v := range []string{"good", "bad"} {
		if ck, r := checked(t, "scope", "base", v); len(ck.Factors)+len(ck.Improved) != 0 || ck.Ledger.Debt.Total != 0 || r.code != 0 {
			t.Errorf("%s: exit %d %+v %+v", v, r.code, ck.Factors, ck.Improved)
		}
	}
}

// The edge variants of change detection, through check.
func TestEdgeCases(t *testing.T) {
	quiet := func(t *testing.T, ck scorev2.CheckReport, r run) {
		t.Helper()
		if r.code != 0 || len(ck.Factors)+len(ck.Improved) != 0 || ck.Ledger.Debt.Total != 0 || ck.Changed.NetCognitive != 0 {
			t.Errorf("want nothing to report: exit %d %+v %+v %+v", r.code, ck.Factors, ck.Improved, ck.Changed)
		}
	}
	t.Run("unchanged", func(t *testing.T) {
		ck, r := checked(t, "edge", "base", "base")
		quiet(t, ck, r)
		if ck.Size.ChangedSourceFiles != 0 || ck.Changed.Modified+ck.Changed.Added+ck.Changed.Deleted != 0 || ck.Judgement != nil && len(ck.Judgement.Items) != 0 {
			t.Errorf("unchanged: %+v %+v", ck.Size, ck.Changed)
		}
	})
	t.Run("rename-only", func(t *testing.T) {
		ck, r := checked(t, "edge", "base", "rename-only")
		quiet(t, ck, r)
		if ck.Size.ChangedSupportedFiles != 1 || ck.Size.ChangedSupportedLines != 0 || len(ck.API) != 0 || ck.Changed.Added+ck.Changed.Deleted != 0 {
			t.Errorf("a moved file is not added and deleted code: %+v %+v %+v", ck.Size, ck.Changed, ck.API)
		}
	})
	t.Run("rename-symbol", func(t *testing.T) {
		ck, r := checked(t, "edge", "base", "rename-symbol")
		quiet(t, ck, r)
		if ck.Changed.Added+ck.Changed.Deleted != 0 || len(signals(ck)) != 0 {
			t.Errorf("renaming must not be penalised: %+v %v", ck.Changed, signals(ck))
		}
	})
	t.Run("added-deleted", func(t *testing.T) {
		ck, _ := checked(t, "edge", "base", "added-deleted")
		legacy := lineOf(t, filepath.Join(fixtures, "edge/base/util/util.go"), "func Legacy")
		if ck.Changed.Added != 1 || ck.Changed.Deleted != 1 || len(ck.API) != 2 ||
			ck.API[1] != (scorev2.APIChange{Change: "removed", Symbol: "Legacy", Location: scorev2.Location{File: "util/util.go", StartLine: legacy, EndLine: ck.API[1].Location.EndLine, Symbol: "Legacy"}}) {
			t.Errorf("deleted symbol needs its base location line %d: %+v %+v", legacy, ck.Changed, ck.API)
		}
	})
	t.Run("unsupported-only", func(t *testing.T) {
		ck, r := checked(t, "edge", "base", "unsupported-only")
		quiet(t, ck, r)
		if ck.Size.ChangedSupportedFiles != 0 || ck.Size.UnsupportedChangedFiles["kotlin"] != 1 {
			t.Errorf("kotlin must be counted as not measured: %+v", ck.Size)
		}
		md := cli(t, "check", "--repo", repos["edge"], "--base", "base", "--target", "unsupported-only", "--no-cache").stdout
		if !strings.Contains(md, "not measured: kotlin 1") {
			t.Errorf("markdown:\n%s", md)
		}
	})
	t.Run("odd-filename", func(t *testing.T) {
		ck, _ := checked(t, "edge", "base", "odd-filename")
		if len(ck.API) != 1 || ck.API[0].Symbol != "Shout" || ck.API[0].Location.File != "util/odd name ü.go" || ck.Changed.Added != 1 {
			t.Errorf("odd filename not preserved: %+v", ck.API)
		}
	})
	t.Run("mixed", func(t *testing.T) {
		ck, _ := checked(t, "edge", "base", "mixed")
		if ck.Size.ChangedSupportedFiles != 1 || ck.Size.UnsupportedChangedFiles["kotlin"] != 1 || ck.Changed.Added != 1 {
			t.Errorf("mixed change: Go measured, Kotlin counted: %+v %+v", ck.Size, ck.Changed)
		}
	})
}

// report decodes a command's JSON report and checks its schema and exit
// code, so that a command failing before it evaluated anything is not taken
// for a run.
func report(t *testing.T, what string, r run, code int, schema string) {
	t.Helper()
	var head struct {
		Schema string `json:"schema"`
	}
	if r.code != code || json.Unmarshal([]byte(r.stdout), &head) != nil || head.Schema != schema {
		t.Errorf("%s: exit %d (want %d), schema %q (want %s): %s", what, r.code, code, head.Schema, schema, r.stderr)
	}
}

// check and analyze print the same bytes from a cold cache, a warm one and
// no cache, and each run is a real evaluation (consolidate/bad fails check).
func TestDeterministicOutput(t *testing.T) {
	for _, c := range []struct {
		args   []string
		code   int
		schema string
	}{{[]string{"check"}, 3, "codeeval.check/v2"}, {[]string{"analyze", "--checks", "quick"}, 0, "codeeval.analysis/v1"}} {
		cache := t.TempDir()
		args := append(slices.Clone(c.args), "--repo", repos["consolidate"], "--base", "base", "--target", "bad", "--format", "json")
		cold := cli(t, append(args, "--cache-dir", cache)...)
		warm := cli(t, append(args, "--cache-dir", cache)...)
		none := cli(t, append(args, "--no-cache")...)
		for name, r := range map[string]run{"cold": cold, "warm": warm, "no cache": none} {
			report(t, c.args[0]+" "+name, r, c.code, c.schema)
		}
		if cold.stdout != warm.stdout || cold.stdout != none.stdout {
			t.Errorf("%s: output differs between cold, warm and no cache", c.args[0])
		}
		cmd := c.args
		if _, err := os.Stat(filepath.Join(cache, "index.sqlite")); err != nil {
			t.Errorf("%s: SQLite index not created: %v", cmd[0], err)
		}
	}
}

// No command writes to the repository it reads, and output or a cache
// inside it is refused.
func TestEvaluatedRepositoryIsNotModified(t *testing.T) {
	dir := repos["edge"]
	before := repoState(t, dir)
	for args, schema := range map[string]string{
		"check --base base --target mixed":         "codeeval.check/v2",
		"analyze --base base --target mixed":       "codeeval.analysis/v1",
		"defects --base base --target mixed":       "codeeval.defects/v1",
		"score --base base --target mixed --steps": "codeeval.delta/v2",
		"explain --rev mixed":                      "codeeval.explain/v2",
	} {
		r := cli(t, append(strings.Fields(args), "--repo", dir, "--format", "json", "--no-cache")...)
		report(t, args, r, 0, schema)
	}
	if after := repoState(t, dir); after != before {
		t.Fatal("evaluated repository changed")
	}
	r := cli(t, "check", "--repo", dir, "--base", "base", "--target", "mixed", "--output", filepath.Join(dir, "out.json"), "--no-cache")
	if r.code == 0 || !strings.Contains(r.stderr, "inside the evaluated repository") {
		t.Errorf("writing output inside the repo must be refused: %d %s", r.code, r.stderr)
	}
	if r = cli(t, "check", "--repo", dir, "--base", "base", "--target", "mixed", "--cache-dir", filepath.Join(dir, ".cache")); r.code == 0 {
		t.Error("cache inside the repo must be refused")
	}
	if after := repoState(t, dir); after != before {
		t.Fatal("evaluated repository changed by refused runs")
	}
}

// Working-tree mode: the target is the working tree, untracked files that
// are not ignored are read by default, ignored ones never, and
// --untracked=false reads tracked files only.
func TestWorkingTreeMode(t *testing.T) {
	dir := t.TempDir()
	if _, err := scenarios["edge"].BuildRepo(dir); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(filepath.Join(fixtures, "edge/added-deleted/util/util.go"))
	write := func(p, s string) {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("util/util.go", string(content))
	write("util/extra.go", "package util\n\nfunc UntrackedHelper(s string) string {\n\tif s == \"\" {\n\t\treturn \"x\"\n\t}\n\treturn s\n}\n")
	write("util/ignored.go", "package util\n\nfunc IgnoredSecretHelper() {}\n")
	write(".git/info/exclude", "util/ignored.go\n")
	write("private-notes.txt", "do-not-read-me")
	before := repoState(t, dir)
	api := func(extra ...string) (string, scorev2.CheckReport) {
		r := cli(t, append([]string{"check", "--repo", dir, "--base", "base", "--working-tree", "--format", "json", "--no-cache"}, extra...)...)
		var ck scorev2.CheckReport
		if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil {
			t.Fatalf("%v: %s", err, r.stderr)
		}
		var got []string
		for _, a := range ck.API {
			got = append(got, a.Change+" "+a.Symbol)
		}
		for _, leak := range []string{"IgnoredSecretHelper", "util/ignored.go", "private-notes", "do-not-read-me"} {
			if strings.Contains(r.stdout, leak) {
				t.Errorf("%v: %q leaked", extra, leak)
			}
		}
		slices.Sort(got)
		return strings.Join(got, ", "), ck
	}
	got, ck := api()
	if got != "added Classify, added UntrackedHelper, removed Legacy" {
		t.Errorf("default: %s", got)
	}
	if ck.Target.Commit != "WORKTREE" || !strings.HasPrefix(ck.Target.Tree, "worktree:") || ck.Base.Commit == "" {
		t.Errorf("worktree identity: %+v", ck.Target)
	}
	if got, _ = api("--untracked=false"); got != "added Classify, removed Legacy" {
		t.Errorf("--untracked=false: %s", got)
	}
	d := cli(t, "defects", "--repo", dir, "--base", "base", "--working-tree", "--format", "json", "--no-cache")
	if d.code > 3 || strings.Contains(d.stdout, "IgnoredSecretHelper") {
		t.Errorf("defects worktree: %d %s", d.code, d.stderr)
	}
	if after := repoState(t, dir); after != before {
		t.Fatal("worktree evaluation modified the repository")
	}
}

// score --steps attributes a range to its first-parent steps: a merge is
// one step carrying the whole branch, once.
func TestStepsFollowFirstParents(t *testing.T) {
	dir := t.TempDir()
	r, err := scenarios["edge"].BuildRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "checkout", "-q", "-B", "main", "base")
	gitT(t, dir, "checkout", "-q", "-b", "feature")
	content, _ := os.ReadFile(filepath.Join(fixtures, "edge/added-deleted/util/util.go"))
	os.WriteFile(filepath.Join(dir, "util/util.go"), content, 0o644)
	gitT(t, dir, "commit", "-qam", "feature: classify")
	os.WriteFile(filepath.Join(dir, "web/app.ts"), []byte("export const x = 1;\n"), 0o644)
	gitT(t, dir, "commit", "-qam", "feature: web")
	gitT(t, dir, "checkout", "-q", "main")
	gitT(t, dir, "merge", "-q", "--no-ff", "-m", "Merge feature", "feature")
	cur, _ := os.ReadFile(filepath.Join(dir, "util/util.go"))
	os.WriteFile(filepath.Join(dir, "util/util.go"), []byte(strings.ReplaceAll(string(cur), "helper", "normalize")), 0o644)
	gitT(t, dir, "commit", "-qam", "rename helper")
	head := gitT(t, dir, "rev-parse", "HEAD")

	d := deltaV2(t, dir, "", r["base"], head, "--steps")
	if len(d.Steps) != 2 {
		t.Fatalf("want 2 first-parent steps (merge, rename), got %d", len(d.Steps))
	}
	if d.Steps[0].Parent != r["base"] || d.Steps[0].Subject != "Merge feature" || d.Steps[1].Subject != "rename helper" || d.Steps[1].Commit != head {
		t.Errorf("steps: %+v / %+v", d.Steps[0], d.Steps[1])
	}
	if d.Base.Commit != r["base"] || d.Target.Commit != head {
		t.Errorf("net range unpinned: %+v %+v", d.Base, d.Target)
	}
	if d.Steps[0].Size.ChangedSourceFiles != 2 || d.Steps[1].Size.ChangedSourceFiles != 1 {
		t.Errorf("files per step: %d, %d", d.Steps[0].Size.ChangedSourceFiles, d.Steps[1].Size.ChangedSourceFiles)
	}
}

// Usage errors exit 2, an unresolvable revision 1, and an option-like
// revision is never passed to git.
func TestCLIContract(t *testing.T) {
	for _, cmd := range []string{"check", "analyze", "defects"} {
		if r := cli(t, cmd, "--repo", repos["edge"], "--target", "base"); r.code != 2 {
			t.Errorf("%s without --base: exit %d", cmd, r.code)
		}
		if r := cli(t, cmd, "--repo", repos["edge"], "--base", "base", "--target", "nope-not-a-ref", "--no-cache"); r.code != 1 || !strings.Contains(r.stderr, "cannot resolve") {
			t.Errorf("%s bad ref: %d %s", cmd, r.code, r.stderr)
		}
		if r := cli(t, cmd, "--repo", repos["edge"], "--base", "--upload-pack=x", "--target", "base", "--no-cache"); r.code == 0 || r.code == 3 {
			t.Errorf("%s: option-like revision must be rejected: %d", cmd, r.code)
		}
	}
	for cmd, use := range map[string]string{"evaluate": "use check", "history": "use score --steps", "analyzers": "use rules"} {
		if r := cli(t, cmd, "--repo", repos["edge"]); r.code != 2 || !strings.Contains(r.stderr, "removed with scoring/v1: "+use) {
			t.Errorf("%s: exit %d %s", cmd, r.code, r.stderr)
		}
	}
	langs := cli(t, "languages").stdout
	for _, want := range []string{"go ", "typescript ", "ts-adapter", "csharp", "dependencies", "never scored"} {
		if !strings.Contains(langs, want) {
			t.Errorf("languages output missing %q", want)
		}
	}
	md := cli(t, "check", "--repo", repos["reuse"], "--base", "base", "--target", "bad", "--no-cache").stdout
	for _, want := range []string{"scoring/v2-experimental", "tags/tags.go", "Slugify"} {
		if !strings.Contains(md, want) {
			t.Errorf("check markdown missing %q", want)
		}
	}
}

// The TypeScript scenarios: the clone pair, nesting versus extraction, and
// a directory cycle.
func TestTypeScriptScenarios(t *testing.T) {
	bad, _ := checked(t, "ts", "base", "reuse-bad")
	if len(bad.Factors) != 1 || !slices.Equal(relatedSymbols(bad.Factors[0]), []string{"src/tags/tags.ts:1 slugTag", "src/text/slug.ts:1 slugify"}) {
		t.Errorf("TS clone: %+v", bad.Factors)
	}
	if good, _ := checked(t, "ts", "base", "reuse-good"); len(good.Factors) != 0 {
		t.Errorf("TS reuse: %+v", good.Factors)
	}
	nest, _ := checked(t, "ts", "base", "nest-bad")
	extract, _ := checked(t, "ts", "base", "extract-good")
	if len(nest.Factors) != 1 || nest.Factors[0].Kind != "complexity" || nest.Factors[0].Change != "introduced" || len(extract.Factors) != 0 {
		t.Errorf("TS complexity pair: nest %+v extract %+v", nest.Factors, extract.Factors)
	}
	cyc, _ := checked(t, "ts", "base", "cycle")
	if len(cyc.Factors) != 2 || cyc.Factors[0].Kind != "cycle" || cyc.Factors[0].Language != "typescript" {
		t.Errorf("TS directory cycle: %+v", cyc.Factors)
	}
	// The snapshot sees the TypeScript clone too.
	g, b := snapshotV2(t, "ts", "reuse-good"), snapshotV2(t, "ts", "reuse-bad")
	if !(b.Codebase.Debt.Duplication > g.Codebase.Debt.Duplication) {
		t.Errorf("TS duplication debt: bad %.2f good %.2f", b.Codebase.Debt.Duplication, g.Codebase.Debt.Duplication)
	}
}
