package e2e

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// checked runs check on a fixture change and decodes it.
func checked(t *testing.T, scenario, base, target string, extra ...string) (scorev2.CheckReport, run) {
	t.Helper()
	r := cli(t, append([]string{"check", "--repo", repos[scenario], "--base", base, "--target", target, "--format", "json", "--no-cache"}, extra...)...)
	var ck scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &ck); err != nil {
		t.Fatalf("%s %s: %v\n%s", scenario, target, err, r.stderr)
	}
	return ck, r
}

// What scoring/v1 stated about a change that v2 states too: a changed file
// with syntax errors is named as not reliably measured, and test churn is
// context.
func TestCheckStatesSyntaxErrorsAndTestChurn(t *testing.T) {
	ck, _ := checked(t, "edge", "base", "parse-error")
	if strings.Join(ck.Size.SyntaxErrorFiles, ",") != "util/util.go" || ck.Size.ChangedTestFiles != 0 {
		t.Errorf("parse error: %+v", ck.Size)
	}
	md := cli(t, "check", "--repo", repos["edge"], "--base", "base", "--target", "parse-error", "--no-cache").stdout
	if !strings.Contains(md, "- **Not reliably measured:** util/util.go: syntax errors") {
		t.Errorf("markdown:\n%s", md)
	}
	ck, _ = checked(t, "complexity", "base", "good")
	if ck.Size.ChangedTestFiles != 1 || ck.Size.ChangedTestLines == 0 || len(ck.Size.SyntaxErrorFiles) != 0 {
		t.Errorf("test churn: %+v", ck.Size)
	}
	if ck, _ = checked(t, "edge", "base", "mixed"); ck.Size.ChangedTestFiles != 0 || len(ck.Size.SyntaxErrorFiles)+len(ck.Size.BaseSyntaxErrorFiles) != 0 {
		t.Errorf("neither: %+v", ck.Size)
	}
	// The reverse change fixes the syntax error: the before measurements
	// were the unreliable ones.
	ck, _ = checked(t, "edge", "parse-error", "base")
	if len(ck.Size.SyntaxErrorFiles) != 0 || strings.Join(ck.Size.BaseSyntaxErrorFiles, ",") != "util/util.go" {
		t.Errorf("fixed parse error: %+v", ck.Size)
	}
	a := cli(t, "analyze", "--repo", repos["edge"], "--base", "parse-error", "--target", "base", "--no-cache").stdout
	if !strings.Contains(a, "| Not reliably measured | util/util.go in the base: syntax errors") {
		t.Errorf("analyze:\n%s", a)
	}
	// A broken file the change deletes exists only in the base.
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"p/ok.go": "package p\n\n// A is one.\nfunc A() int { return 1 }\n", "p/broken.go": "package p\n\nfunc B() int { return (\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "rm", "-q", "p/broken.go")
	got, _ := judgedIn(t, dir)
	if strings.Join(got.Size.BaseSyntaxErrorFiles, ",") != "p/broken.go" || len(got.Size.SyntaxErrorFiles) != 0 {
		t.Errorf("deleted broken file: %+v", got.Size)
	}
}

// What scoring/v1's scope and dependencies analyzers listed for a reviewer,
// check lists too: exported API added, removed (with the files that used
// it), renamed or re-signed, and internal dependencies added or removed.
// Information only: none of it fails a check.
func TestCheckListsAPIAndDependencyChanges(t *testing.T) {
	ck, r := checked(t, "layering", "base", "bad")
	if len(ck.API) != 1 || ck.API[0].Change != "added" || ck.API[0].Symbol != "Store.Dump" ||
		len(ck.Dependencies) != 1 || ck.Dependencies[0] != (scorev2.DependencyChange{Change: "added", Language: "go", From: "internal/store", To: "internal/cli", Location: ck.Dependencies[0].Location}) ||
		ck.Dependencies[0].Location.File != "internal/store/dump.go" || r.code != 0 {
		t.Errorf("layering bad: %+v %+v exit %d", ck.API, ck.Dependencies, r.code)
	}
	if ck, _ = checked(t, "cycle", "base", "decouple"); len(ck.Dependencies) != 1 || ck.Dependencies[0].Change != "removed" || ck.Dependencies[0].From != "a" {
		t.Errorf("decouple: %+v", ck.Dependencies)
	}
	ck, _ = checked(t, "edge", "base", "added-deleted")
	var got []string
	for _, a := range ck.API {
		got = append(got, a.Change+" "+a.Symbol)
	}
	if strings.Join(got, ", ") != "added Classify, removed Legacy" || ck.API[1].Location.File == "" {
		t.Errorf("added-deleted: %+v", ck.API)
	}
	md := cli(t, "check", "--repo", repos["layering"], "--base", "base", "--target", "bad", "--no-cache").stdout
	if !strings.Contains(md, "- **Exported API:** added `Store.Dump`") || !strings.Contains(md, "- **Dependencies:** added internal/store → internal/cli") {
		t.Errorf("markdown:\n%s", md)
	}
	if ck, _ = checked(t, "layering", "base", "bad", "--path", "internal/api"); len(ck.API)+len(ck.Dependencies) != 0 {
		t.Errorf("out of scope: %+v %+v", ck.API, ck.Dependencies)
	}
}

// scoring/v1's unrelated-churn signal, now a question: reformatted (or
// renamed, moved) code in units not within two dependency hops of the
// change's main units. The scope fixture fixes billing and reformats
// report and notify; its good variant fixes billing alone.
func TestUnrelatedChurnIsAsked(t *testing.T) {
	c, _ := judged(t, "scope", "bad")
	wantSignals(t, "scope bad", signals(c, "unrelated-churn"), "Header unrelated-churn", "Subject unrelated-churn")
	c, _ = judged(t, "scope", "good")
	wantSignals(t, "scope good", signals(c, "unrelated-churn"))

	// Near misses: a reformatted package one import away from the change,
	// and an unrelated package that also changed behaviour.
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	pkg := func(name, body string) string { return "package " + name + "\n" + body }
	fn := func(name, ret string) string {
		return "\n// " + name + " is a value.\nfunc " + name + "() int {\n\treturn " + ret + "\n}\n"
	}
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a/a.go": "package a\n\nimport \"example.com/m/b\"\n" + fn("A", "b.B()"),
		"b/b.go": pkg("b", fn("B", "1")), "c/c.go": pkg("c", fn("C", "2"))})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"a/a.go": "package a\n\nimport \"example.com/m/b\"\n" + fn("A", "b.B() + 1"),
		"b/b.go": pkg("b", "\n// B is a value.\nfunc B() int {\n\n\treturn 1\n}\n"), "c/c.go": pkg("c", fn("C", "3"))})
	got, _ := judgedIn(t, dir)
	wantSignals(t, "near misses", signals(got, "unrelated-churn"))
	// The control: c only reformatted, far from a, is asked about.
	gofile(t, dir, map[string]string{"c/c.go": pkg("c", "\n// C is a value.\nfunc C() int {\n\n\treturn 2\n}\n")})
	got, _ = judgedIn(t, dir)
	wantSignals(t, "c reformatted", signals(got, "unrelated-churn"), "C unrelated-churn")
}

// scoring/v1's obsolete analyzer flagged private callables production used
// before a change and does not after, left in place. A function nothing
// uses any more is dead-code/unused-private-function's (introduced, in
// change mode); judgement/left-unused asks about the rest: a function only
// tests call now, and a Go method no longer called.
func TestLeftUnusedIsAskedWhereDeadCodeIsSilent(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	body := func(run string) string {
		return `package p

// T steps.
type T struct{ n int }

func (t T) step() int { return t.n + 1 }

func helper(x int) int { return x * 2 }

func gone(x int) int { return x - 1 }

func kept(x int) int { return x + 3 }

// Run runs.
func Run(t T, x int) int {
	` + run + `
}
`
	}
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"p/p.go":      body("return t.step() + helper(x) + gone(x) + kept(x)"),
		"p/p_test.go": "package p\n\nimport \"testing\"\n\nfunc TestHelper(t *testing.T) {\n\tif helper(2) != 4 {\n\t\tt.Fatal()\n\t}\n}\n\n// fake's step shares a name with T.step: test code is never asked about.\ntype fake struct{}\n\nfunc (fake) step() int { return 0 }\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"p/p.go": body("return t.n + x + kept(x)")})
	got, _ := judgedIn(t, dir)
	// gone is the dead-code rule's; kept is still used.
	wantSignals(t, "left unused", signals(got, "left-unused"), "T.step left-unused", "helper left-unused")
	d := cli(t, "defects", "--repo", dir, "--base", "HEAD", "--working-tree", "--no-cache")
	if !strings.Contains(d.stdout, "gone is never referenced") || strings.Contains(d.stdout, "helper is never referenced") {
		t.Errorf("dead-code must report gone and not helper:\n%s", d.stdout)
	}
	for _, it := range got.Judgement.Items {
		if it.Symbol == "helper" && !strings.Contains(it.Signals[0].Detail, "now only tests use it") {
			t.Errorf("helper detail: %+v", it.Signals[0])
		}
	}
}

// Churn on a type is churn: a behaviour change in a.A and a reformatted
// struct in an unrelated package b.
func TestUnrelatedChurnCountsTypes(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a/a.go": "package a\n\n// A is a value.\nfunc A() int {\n\treturn 1\n}\n",
		"b/b.go": "package b\n\n// B is a pair.\ntype B struct {\n\tX int\n\tY int\n}\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"a/a.go": "package a\n\n// A is a value.\nfunc A() int {\n\treturn 2\n}\n",
		"b/b.go": "package b\n\n// B is a pair.\ntype B struct {\n\tX int\n\n\tY int\n}\n"})
	got, _ := judgedIn(t, dir)
	wantSignals(t, "type churn", signals(got, "unrelated-churn"), "B unrelated-churn")
}

// A main change that only swaps an import (function bodies unchanged) is a
// unit of the change: the reformat of an unrelated b.B is still asked about.
// A reformat that also changes imports is not churn.
func TestUnrelatedChurnImportOnlyMainChange(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	a := func(alias string) string {
		return "package a\n\nimport " + alias + " \"strings\"\n\n// A trims.\nfunc A(s string) string {\n\treturn str.TrimSpace(s)\n}\n"
	}
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "a/a.go": a("str"),
		"b/b.go": "package b\n\n// B is a value.\nfunc B() int {\n\treturn 1\n}\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"a/a.go": strings.Replace(a("str"), "import str \"strings\"", "import (\n\tstr \"strings\"\n\t_ \"unicode\"\n)", 1),
		"b/b.go": "package b\n\n// B is a value.\nfunc B() int {\n\n\treturn 1\n}\n"})
	got, _ := judgedIn(t, dir)
	wantSignals(t, "import-only main change", signals(got, "unrelated-churn"), "B unrelated-churn")
	// b's reformat also adds an import: b changed more than layout.
	gofile(t, dir, map[string]string{"b/b.go": "package b\n\nimport _ \"unicode\"\n\n// B is a value.\nfunc B() int {\n\n\treturn 1\n}\n"})
	got, _ = judgedIn(t, dir)
	wantSignals(t, "b imports too", signals(got, "unrelated-churn"))
}

// left-unused is name-based: it covers every language whose adapter has
// references, C# included. A private Worker.Helper that production code and
// a test partial class used; the change drops the production call.
func TestLeftUnusedInCSharp(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	worker := func(run string) string {
		return "namespace App;\n\npublic partial class Worker\n{\n    private int Helper(int x)\n    {\n        return x * 2;\n    }\n\n    public int Run(int x)\n    {\n        return " + run + ";\n    }\n}\n"
	}
	gofile(t, dir, map[string]string{"src/App.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>\n", "src/Worker.cs": worker("Helper(x) + 1"),
		"src/WorkerTests.cs": "namespace App;\n\npublic partial class Worker\n{\n    public bool HelperDoubles()\n    {\n        return Helper(2) == 4;\n    }\n}\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"src/Worker.cs": worker("x + 1")})
	got, _ := judgedIn(t, dir)
	wantSignals(t, "csharp", signals(got, "left-unused"), "Worker.Helper left-unused")
	for _, s := range got.Judgement.Support {
		if (s.Detector == "left-unused" || s.Detector == "unrelated-churn") && !slices.Contains(s.Languages, "csharp") {
			t.Errorf("%s support: %v", s.Detector, s.Languages)
		}
	}
	// unrelated-churn has no narrowing either: a reformat in an unrelated
	// C# directory is asked about.
	git(t, dir, "commit", "-q", "-am", "drop the call")
	other := func(blank string) string {
		return "namespace Lib;\n\npublic class Other\n{\n    public int Value()\n    {\n" + blank + "        return 1;\n    }\n}\n"
	}
	gofile(t, dir, map[string]string{"lib/Other.cs": other("")})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "other")
	gofile(t, dir, map[string]string{"src/Worker.cs": worker("x + 2"), "lib/Other.cs": other("\n")})
	got, _ = judgedIn(t, dir)
	wantSignals(t, "csharp churn", signals(got, "unrelated-churn"), "Other unrelated-churn")
}

// A new dependency added from two files is in a --path scope through either:
// the scope picks the import site to cite, not the other way round.
func TestDependencyChangeScopedBySite(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	imp := "package a\n\nimport \"example.com/m/b\"\n\n// %s uses b.\nfunc %s() int {\n\treturn b.B()\n}\n"
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"b/b.go": "package b\n\n// B is one.\nfunc B() int {\n\treturn 1\n}\n",
		"a/a.go": "package a\n\n// A is one.\nfunc A() int {\n\treturn 1\n}\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"a/a.go": fmt.Sprintf(imp, "A", "A"), "a/z.go": fmt.Sprintf(imp, "Z", "Z")})
	for path, want := range map[string]string{"": "a/a.go", "a/z.go": "a/z.go", "a/a.go": "a/a.go", "b": ""} {
		var extra []string
		if path != "" {
			extra = []string{"--path", path}
		}
		got, _ := judgedIn(t, dir, extra...)
		var at []string
		for _, d := range got.Dependencies {
			at = append(at, d.Change+" "+d.From+"→"+d.To+" "+d.Location.File)
		}
		if w := "added a→b " + want; want == "" && len(at) != 0 || want != "" && strings.Join(at, ",") != w {
			t.Errorf("--path %q: %v, want %q", path, at, w)
		}
	}
}

// A churn group is in a --path scope where any of its members is, not only
// its anchor: b and c reformatted (c imports b), far from a's change.
func TestUnrelatedChurnScopedByAnyMember(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	fn := func(pkg, name, body string) string {
		return "package " + pkg + "\n\n" + body + "// " + name + " is a value.\nfunc " + name + "() int {\n\treturn 1\n}\n"
	}
	gofile(t, dir, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a/a.go": "package a\n\n// A is a value.\nfunc A() int {\n\treturn 1\n}\n",
		"b/b.go": fn("b", "B", ""), "c/c.go": fn("c", "C", "import _ \"example.com/m/b\"\n\n")})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	gofile(t, dir, map[string]string{"a/a.go": "package a\n\n// A is a value.\nfunc A() int {\n\treturn 2\n}\n",
		"b/b.go": strings.Replace(fn("b", "B", ""), "{\n", "{\n\n", 1), "c/c.go": strings.Replace(fn("c", "C", "import _ \"example.com/m/b\"\n\n"), "{\n", "{\n\n", 1)})
	for _, path := range []string{"", "b/b.go", "c/c.go"} {
		var extra []string
		if path != "" {
			extra = []string{"--path", path}
		}
		got, _ := judgedIn(t, dir, extra...)
		wantSignals(t, "--path "+path, signals(got, "unrelated-churn"), "B unrelated-churn")
	}
	got, _ := judgedIn(t, dir, "--path", "a/a.go")
	wantSignals(t, "--path a/a.go", signals(got, "unrelated-churn"))
}
