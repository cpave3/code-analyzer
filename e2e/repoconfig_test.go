package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/scorev2"
)

// rc runs a command on the repo-config fixture and decodes its JSON.
func rc(t *testing.T, wantCode int, out any, args ...string) run {
	t.Helper()
	full := append([]string{args[0], "--repo", repos["repo-config"], "--no-cache", "--format", "json"}, args[1:]...)
	r := cli(t, full...)
	if r.code != wantCode {
		t.Fatalf("%v: exit %d (want %d): %s\n%s", args, r.code, wantCode, r.stderr, r.stdout)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(r.stdout), out); err != nil {
			t.Fatalf("decode: %v\n%s", err, r.stdout)
		}
	}
	return r
}

// byRule lists findings as "rule severity", sorted by the report.
func byRule(fs []rules.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Rule+" "+string(f.Severity))
	}
	return out
}

func coverageOf(r *rules.Report, rule string) string {
	for _, c := range r.Coverage {
		if c.Rule == rule && c.Language == "go" {
			return c.Status
		}
	}
	return ""
}

// Snapshot mode reads .codeeval.json from the revision itself: in bad, the
// base's file promotes log-and-continue, turns dead-code off and demotes
// unreachable-code; relax's own file turns log-and-continue off.
func TestRepoConfigSnapshotLevels(t *testing.T) {
	var bad rules.Report
	rc(t, 3, &bad, "defects", "--rev", "bad", "--fail-on", "gate", "--rule", "lost-errors,dead-code")
	got := strings.Join(byRule(bad.Findings), ", ")
	if got != "lost-errors/log-and-continue gate, dead-code/unreachable-code advisory" {
		t.Errorf("findings: %s", got)
	}
	if coverageOf(&bad, "dead-code/unused-private-function") != "disabled" {
		t.Errorf("unused-private-function is off by its category: %+v", bad.Coverage)
	}
	for _, s := range bad.Rules {
		if s.ID == "lost-errors/log-and-continue" && (s.Severity != rules.Gate || s.DefaultSeverity != rules.Advisory) {
			t.Errorf("summary %+v", s)
		}
	}
	if u := bad.Config; u == nil || len(u.Files) != 1 || u.Files[0].Source != config.SourceRepository || u.Files[0].Path != ".codeeval.json" ||
		u.Files[0].Commit != refs["repo-config"]["bad"] || len(u.Files[0].Blob) != 40 || u.Note != "" {
		t.Errorf("config used: %+v", u)
	}
	var relax rules.Report
	rc(t, 0, &relax, "defects", "--rev", "relax", "--fail-on", "gate", "--rule", "lost-errors,dead-code")
	if got := strings.Join(byRule(relax.Findings), ", "); got != "dead-code/unreachable-code advisory" {
		t.Errorf("relax reads its own file: %s", got)
	}
	md := rc(t, 3, nil, "defects", "--rev", "bad", "--fail-on", "gate", "--rule", "lost-errors,dead-code", "--format", "md")
	if !strings.Contains(md.stdout, "**Configuration:** built-in defaults, then `.codeeval.json` from `"+refs["repo-config"]["bad"][:12]+"`") ||
		!strings.Contains(md.stdout, "| `lost-errors/log-and-continue` | gate (default advisory) |") {
		t.Errorf("markdown:\n%s", md.stdout)
	}
}

// A change is judged by its base's .codeeval.json: relax turns
// log-and-continue off in its own file, and still fails on it.
func TestRepoConfigChangeIsJudgedByTheBase(t *testing.T) {
	var d rules.Report
	rc(t, 3, &d, "defects", "--base", "base", "--target", "relax", "--rule", "lost-errors")
	if got := strings.Join(byRule(d.Findings), ", "); got != "lost-errors/log-and-continue gate" {
		t.Errorf("introduced: %s", got)
	}
	if d.Config == nil || d.Config.Files[0].Commit != refs["repo-config"]["base"] ||
		d.Config.Note != "the change changes `.codeeval.json`; that takes effect only after it is merged. This check used the base's configuration." {
		t.Errorf("config used: %+v", d.Config)
	}
	md := rc(t, 3, nil, "analyze", "--base", "base", "--target", "relax", "--format", "md")
	if !strings.Contains(md.stdout, "**Configuration edited:** the change changes `.codeeval.json`") {
		t.Errorf("analyze markdown:\n%s", md.stdout)
	}

	// Uncommitted, in the working tree: the same.
	dir := t.TempDir()
	git(t, dir, "clone", "-q", repos["repo-config"], ".")
	git(t, dir, "checkout", "-q", "base")
	relaxed, _ := os.ReadFile(filepath.Join(scenarios["repo-config"].Dir, "relax", ".codeeval.json"))
	code, _ := os.ReadFile(filepath.Join(scenarios["repo-config"].Dir, "relax", "svc", "svc.go"))
	_ = os.WriteFile(filepath.Join(dir, ".codeeval.json"), relaxed, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "svc", "svc.go"), code, 0o644)
	w := cli(t, "defects", "--repo", dir, "--no-cache", "--format", "json", "--base", "HEAD", "--working-tree", "--rule", "lost-errors")
	var wd rules.Report
	if err := json.Unmarshal([]byte(w.stdout), &wd); err != nil || w.code != 3 || len(wd.Findings) != 1 || wd.Config == nil || !strings.Contains(wd.Config.Note, "changes `.codeeval.json`") {
		t.Errorf("working tree: exit %d %v %+v %s", w.code, err, wd.Config, w.stderr)
	}
}

// analyzed is what TestRepoConfigLevelsInAChange reads of an analyze
// report.
type analyzed struct {
	Debt struct {
		DebtOff   []string         `json:"debtOff"`
		Factors   []scorev2.Factor `json:"factors"`
		Judgement *struct {
			Items []struct {
				Symbol  string
				Signals []struct{ Detector string }
			}
		} `json:"judgement"`
	} `json:"debt"`
	Defects rules.Report `json:"defects"`
}

func (a analyzed) String() string {
	out := byRule(a.Defects.Findings)
	for _, f := range a.Debt.Factors {
		out = append(out, f.Kind+" "+f.Location.Symbol)
	}
	for _, it := range a.Debt.Judgement.Items {
		for _, s := range it.Signals {
			out = append(out, "judgement/"+s.Detector+" "+it.Symbol)
		}
	}
	return strings.Join(out, ", ")
}

// Every kind of level change, against the same change without the
// repository's file (--no-repo-config): a defect rule promoted
// (log-and-continue), demoted (unreachable-code) and off by its category
// (unused-private-function), a judgement detector off (thin-wrapper) and a
// debt component off (length).
func TestRepoConfigLevelsInAChange(t *testing.T) {
	var with, without analyzed
	rc(t, 3, &with, "analyze", "--base", "base", "--target", "bad")
	rc(t, 3, &without, "analyze", "--base", "base", "--target", "bad", "--no-repo-config")
	if got, want := without.String(), "dead-code/unreachable-code gate, dead-code/unused-private-function gate, lost-errors/log-and-continue advisory, length Rows, judgement/thin-wrapper trim"; got != want {
		t.Errorf("defaults:\n%s\nwant\n%s", got, want)
	}
	if got, want := with.String(), "lost-errors/log-and-continue gate, dead-code/unreachable-code advisory"; got != want {
		t.Errorf("configured:\n%s\nwant\n%s", got, want)
	}
	if strings.Join(with.Debt.DebtOff, ",") != "length" || without.Debt.DebtOff != nil || without.Defects.Config != nil {
		t.Errorf("debtOff %v / %v, config %+v", with.Debt.DebtOff, without.Debt.DebtOff, without.Defects.Config)
	}
	// Debt off is off everywhere: the ledger, the factors and the totals.
	var sc scorev2.DeltaReport
	rc(t, 0, &sc, "score", "--base", "base", "--target", "bad")
	if sc.Ledger.Debt.Length != 0 || sc.Ledger.Components.LengthExcess != 0 || sc.Ledger.Debt.Total != 0 || strings.Join(sc.DebtOff, ",") != "length" {
		t.Errorf("score ledger with length off: %+v", sc.Ledger)
	}
}

// A --config file is laid over the repository's: a level it sets for a
// name wins, its specific names beat the repository's categories, and
// --no-repo-config leaves only it. `codeeval rules` says where each level
// came from.
func TestRepoConfigLayering(t *testing.T) {
	over := writeConfig(t, `{"configVersion": 1, "rules": {"lost-errors/log-and-continue": "advisory", "dead-code/unused-private-function": "gate"}}`)
	var d rules.Report
	rc(t, 3, &d, "defects", "--base", "base", "--target", "bad", "--config", over)
	if got := strings.Join(byRule(d.Findings), ", "); got != "dead-code/unused-private-function gate, dead-code/unreachable-code advisory, lost-errors/log-and-continue advisory" {
		t.Errorf("layered: %s", got)
	}
	if d.Config == nil || len(d.Config.Files) != 2 || d.Config.Files[0].Source != config.SourceRepository || d.Config.Files[1].Source != config.SourceFile || d.Config.Files[1].Path != over {
		t.Errorf("config used: %+v", d.Config)
	}
	rc(t, 3, &d, "defects", "--base", "base", "--target", "bad", "--config", over, "--no-repo-config")
	if got := strings.Join(byRule(d.Findings), ", "); got != "dead-code/unreachable-code gate, dead-code/unused-private-function gate, lost-errors/log-and-continue advisory" ||
		len(d.Config.Files) != 1 || d.Config.Files[0].Path != over {
		t.Errorf("--no-repo-config: %s %+v", got, d.Config)
	}
	list := cli(t, "rules", "--repo", repos["repo-config"], "--rev", "base", "--config", over)
	for _, want := range []string{
		"Configuration: repository config .codeeval.json at " + refs["repo-config"]["base"][:12],
		"Configuration: config " + over,
		"  lost-errors/log-and-continue           advisory  advisory  config " + over,
		"  dead-code/unused-private-function      gate      gate      config " + over,
		"  dead-code/unused-export                advisory  off       repository config .codeeval.json at " + refs["repo-config"]["base"][:12],
		"  judgement/thin-wrapper                 advisory  off       repository config",
		"  debt/length                            on        off       repository config",
		"  debt/complexity                        on        on        default",
		"  judgement/flat-split                   advisory  advisory  default",
		"lost-errors/log-and-continue  [advisory]", // the catalog keeps the defaults
	} {
		if !strings.Contains(list.stdout, want) {
			t.Errorf("rules output lacks %q:\n%s", want, list.stdout)
		}
	}
}

// A repository file that is not valid fails every command that reads it,
// rather than falling back to the defaults, with exit 4 (a --config file
// that is not valid is exit 1); a change that commits one is told so, and
// is judged by its base.
func TestRepoConfigInvalid(t *testing.T) {
	sha := refs["repo-config"]["broken"][:12]
	for _, args := range [][]string{{"defects", "--rev", "broken"}, {"check", "--base", "broken", "--target", "base"}, {"score", "--rev", "broken"}} {
		r := rc(t, 4, nil, args...)
		if !strings.Contains(r.stderr, "error: repository config .codeeval.json at "+sha+`: rules: "lost-errors/log-and-continue" cannot be "of" (use "off", "advisory", "gate")`) {
			t.Errorf("%v: %s", args, r.stderr)
		}
	}
	rc(t, 0, nil, "defects", "--rev", "broken", "--no-repo-config")
	var d rules.Report
	rc(t, 0, &d, "defects", "--base", "base", "--target", "broken")
	if d.Config == nil || !strings.Contains(d.Config.Note, "The edited file is not valid, so every check would fail once it is merged: repository config .codeeval.json at "+sha) {
		t.Errorf("note: %+v", d.Config)
	}
	for body, want := range map[string]string{
		`{"rules": {"dead-code/unused-imports": "off"}}`: `rules: unknown check "dead-code/unused-imports"; nearest: "dead-code/unused-import", "dead-code/unused-export"`,
		`{"rules": {"judgement/moved-code": "gate"}}`:    `rules: "judgement/moved-code" cannot be "gate" (use "off", "advisory")`,
		`{"defects": {"disable": ["deadcode"]}}`:         `defects.disable: unknown check "deadcode"; nearest: "dead-code"`,
	} {
		r := rc(t, 1, nil, "defects", "--rev", "base", "--config", writeConfig(t, body))
		if !strings.Contains(r.stderr, want) {
			t.Errorf("%s: %s", body, r.stderr)
		}
	}
}

// The repository file is read through Git, and only as a regular file of
// at most 64 KiB: a symlink (which could point outside the repository) or
// a larger file is refused.
func TestRepoConfigRefusesSymlinksAndLargeFiles(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "go.mod", "module example.com/p\n\ngo 1.22\n", "init")
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, ".codeeval.json")); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "link")
	r := cli(t, "defects", "--repo", dir, "--no-cache", "--rev", "HEAD")
	if r.code != 4 || !strings.Contains(r.stderr, "error: repository config: .codeeval.json is not a regular file in ") {
		t.Errorf("symlink: exit %d %s", r.code, r.stderr)
	}
	git(t, dir, "rm", "-q", ".codeeval.json")
	commit(t, dir, ".codeeval.json", `{"configVersion": 1, "exclude": ["`+strings.Repeat("x", 70<<10)+`"]}`, "large")
	r = cli(t, "defects", "--repo", dir, "--no-cache", "--rev", "HEAD")
	if r.code != 4 || !strings.Contains(r.stderr, "bytes; the limit is 65536") {
		t.Errorf("large: exit %d %s", r.code, r.stderr)
	}
}

// Without a repository file or --config, nothing changes: the defaults'
// hash, and no configuration in the report.
func TestNoConfigChangesNothing(t *testing.T) {
	plain := cli(t, "analyze", "--repo", repos["defects"], "--no-cache", "--base", "base", "--target", "bad", "--format", "json")
	off := cli(t, "analyze", "--repo", repos["defects"], "--no-cache", "--base", "base", "--target", "bad", "--format", "json", "--no-repo-config")
	if plain.stdout != off.stdout || plain.code != off.code {
		t.Error("a repository without .codeeval.json: --no-repo-config changes the report")
	}
	for _, key := range []string{`"config":`, `"debtOff"`, `"defaultSeverity"`} {
		if strings.Contains(plain.stdout, key) {
			t.Errorf("default report has %s", key)
		}
	}
	if !strings.Contains(plain.stdout, `"configHash": "a656fa0ae8e4c954"`) {
		t.Error("the defaults' configuration hash changed")
	}
}

// guardrails/relaxed-analysis-config reads .codeeval.json too: a change that
// relaxes it shows each new relaxation as introduced, keyed by the setting
// (not the line), in the quick tier as well; the base's own relaxations are
// unchanged.
func TestRepoConfigRelaxationsAreReported(t *testing.T) {
	const rule = "guardrails/relaxed-analysis-config"
	messages := func(fs []rules.Finding) string {
		var out []string
		for _, f := range fs {
			if f.Rule == rule {
				out = append(out, f.Language+" "+f.File+": "+f.Message)
			}
		}
		return strings.Join(out, "\n")
	}
	var d rules.Report
	rc(t, 0, &d, "defects", "--base", "base", "--target", "relax", "--rule", "guardrails")
	want := strings.Join([]string{
		"codeeval .codeeval.json: CodeEval config turns lost-errors/log-and-continue off (rules)",
		"codeeval .codeeval.json: CodeEval config raises complexity.hotspotCognitive from 15 to 30, so less is reported",
		"codeeval .codeeval.json: CodeEval config excludes gen/** from analysis (exclude)",
	}, "\n")
	if got := messages(d.Findings); got != want || d.Persisting != 4 {
		t.Errorf("introduced (persisting %d):\n%s\nwant:\n%s", d.Persisting, got, want)
	}
	var snap rules.Report
	rc(t, 0, &snap, "defects", "--rev", "base", "--rule", "guardrails")
	if got := messages(snap.Findings); !strings.Contains(got, "CodeEval config turns dead-code off for dead-code/unused-export, dead-code/unused-import, dead-code/unused-private-function, dead-code/unused-variable (rules)") ||
		!strings.Contains(got, "CodeEval config lowers dead-code/unreachable-code from gate to advisory (rules)") ||
		!strings.Contains(got, "CodeEval config turns judgement/thin-wrapper off (rules)") || !strings.Contains(got, "CodeEval config turns debt/length off (rules)") {
		t.Errorf("base's relaxations:\n%s", got)
	}
	// Promoted to gate in a --config file, it fails the quick check.
	gate := writeConfig(t, `{"configVersion": 1, "rules": {"guardrails/relaxed-analysis-config": "gate", "lost-errors/log-and-continue": "advisory"}}`)
	var quick struct{ Defects rules.Report }
	rc(t, 3, &quick, "analyze", "--base", "base", "--target", "relax", "--checks", "quick", "--config", gate)
	if got := messages(quick.Defects.Findings); got != want || quick.Defects.Totals.Gate != 3 {
		t.Errorf("quick, gate: %d gate\n%s", quick.Defects.Totals.Gate, got)
	}
	// The broad tier defers it; off, it is disabled.
	var broad struct{ Defects rules.Report }
	rc(t, 0, &broad, "analyze", "--base", "base", "--target", "relax", "--checks", "broad")
	off := writeConfig(t, `{"configVersion": 1, "rules": {"guardrails": "off"}}`)
	var none rules.Report
	rc(t, 3, &none, "defects", "--base", "base", "--target", "relax", "--config", off)
	for _, c := range []struct {
		r    *rules.Report
		want string
	}{{&broad.Defects, rules.Deferred}, {&none, "disabled"}} {
		status := ""
		for _, cov := range c.r.Coverage {
			if cov.Rule == rule && cov.Language == "codeeval" {
				status = cov.Status
			}
		}
		if status != c.want || messages(c.r.Findings) != "" {
			t.Errorf("coverage %q, want %q; findings %s", status, c.want, messages(c.r.Findings))
		}
	}
	// A change that commits an invalid file is told so, by its base's rules.
	rc(t, 0, &d, "defects", "--base", "base", "--target", "broken", "--rule", "guardrails")
	if got := messages(d.Findings); !strings.HasPrefix(got, "codeeval .codeeval.json: CodeEval config is not valid, so every check that reads it fails: ") {
		t.Errorf("broken: %s", got)
	}
}

// --config-rev reads .codeeval.json from another revision than the one
// evaluated, and the report says so: the base's broken file is not read,
// the relax branch's file applies to the change that makes it, a change is
// told when its file differs from the one read, and a broken file at the
// configuration revision is exit 4.
func TestRepoConfigRev(t *testing.T) {
	base := refs["repo-config"]["base"]
	var d rules.Report
	rc(t, 0, &d, "defects", "--base", "broken", "--target", "base", "--config-rev", "base", "--rule", "lost-errors")
	if u := d.Config; u == nil || len(u.Files) != 1 || u.Files[0].Commit != base || u.Revision == nil ||
		*u.Revision != (config.ReadAt{Ref: "base", Commit: base, Found: true}) || u.Note != "" {
		t.Errorf("config used: %+v", u)
	}
	rc(t, 3, nil, "defects", "--base", "base", "--target", "relax", "--rule", "lost-errors")
	rc(t, 0, nil, "defects", "--base", "base", "--target", "relax", "--rule", "lost-errors", "--config-rev", "relax")

	md := rc(t, 0, nil, "analyze", "--base", "relax", "--target", "relax", "--config-rev", "base", "--format", "md")
	for _, want := range []string{
		"**Configuration:** built-in defaults, then `.codeeval.json` from `" + base[:12] + "`",
		"**Configuration revision:** `.codeeval.json` is read at `base` (`" + base[:12] + "`) (`--config-rev`)",
		"**Configuration edited:** the target changes `.codeeval.json` against `" + base[:12] + "`, the revision the configuration is read from (`--config-rev`); that takes effect only once that revision has it.",
	} {
		if !strings.Contains(md.stdout, want) {
			t.Errorf("analyze lacks %q:\n%s", want, md.stdout)
		}
	}
	r := rc(t, 4, nil, "defects", "--rev", "base", "--config-rev", "broken")
	if !strings.Contains(r.stderr, "error: repository config .codeeval.json at "+refs["repo-config"]["broken"][:12]+": ") {
		t.Errorf("broken config revision: %s", r.stderr)
	}
}

// A change's .codeeval.json over 64 KiB is reported by its size, before
// any decoding: a large file that is also not JSON says so by size.
func TestRelaxedConfigChecksTheSizeFirst(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "go.mod", "module example.com/p\n\ngo 1.22\n", "init")
	if err := os.WriteFile(filepath.Join(dir, ".codeeval.json"), []byte("{"+strings.Repeat(" ", 70<<10)), 0o644); err != nil {
		t.Fatal(err)
	}
	r := cli(t, "defects", "--repo", dir, "--no-cache", "--base", "HEAD", "--working-tree", "--rule", "guardrails", "--format", "json")
	var d rules.Report
	if err := json.Unmarshal([]byte(r.stdout), &d); err != nil || len(d.Findings) != 1 ||
		d.Findings[0].Message != "CodeEval config is not valid, so every check that reads it fails: 71681 bytes; the limit is 65536" {
		t.Errorf("exit %d %v %+v", r.code, err, d.Findings)
	}
}
