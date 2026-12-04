package e2e

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

// kotlinGaps mirror the Kotlin entries of knownGaps in internal/rules/all.
var kotlinGaps = map[string]bool{"dependencies/undeclared-dependency": true, "dependencies/unused-dependency": true, "readability/nested-ternary": true}

func kotlinDefects(t *testing.T, wantCode int, args ...string) *rules.Report {
	t.Helper()
	full := append([]string{"defects", "--repo", repos["kotlin"], "--config", scenarios["kotlin"].Config, "--format", "json", "--no-cache"}, args...)
	r := cli(t, full...)
	if r.code != wantCode {
		t.Fatalf("exit %d (want %d): %s\n%s", r.code, wantCode, r.stderr, r.stdout)
	}
	var rep rules.Report
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatalf("decode: %v\n%s", err, r.stdout)
	}
	return &rep
}

// The Kotlin base is clean; the bad variant has a finding for every rule
// implemented for Kotlin and none for its recorded gaps; the change fails
// the gate, the clean variant introduces nothing, and reverting resolves
// everything.
func TestKotlinDefects(t *testing.T) {
	base := kotlinDefects(t, 0, "--rev", "base")
	if len(base.Findings) != 0 {
		t.Fatalf("clean base has findings: %+v", base.Findings)
	}
	for _, lf := range base.Files {
		if lf.Language == "kotlin" && lf.Checked != 8 {
			t.Errorf("kotlin files checked: %+v", lf)
		}
	}
	bad := kotlinDefects(t, 0, "--rev", "bad")
	seen := map[string]bool{}
	for _, f := range bad.Findings {
		if f.Language != "kotlin" {
			t.Errorf("a non-Kotlin finding: %+v", f)
		}
		seen[f.Rule] = true
	}
	for _, rule := range catalog.Rules {
		if seen[rule.ID] == kotlinGaps[rule.ID] {
			t.Errorf("%s: found %v, recorded gap %v", rule.ID, seen[rule.ID], kotlinGaps[rule.ID])
		}
	}
	change := kotlinDefects(t, 3, "--base", "base", "--target", "bad")
	if !change.Failed || change.Persisting != 0 || len(change.Findings) != len(bad.Findings) {
		t.Errorf("bad change: failed=%v persisting=%d introduced %d of %d", change.Failed, change.Persisting, len(change.Findings), len(bad.Findings))
	}
	if clean := kotlinDefects(t, 0, "--base", "base", "--target", "clean"); len(clean.Findings) != 0 {
		t.Errorf("clean change introduced findings: %+v", clean.Findings)
	}
	if back := kotlinDefects(t, 0, "--base", "bad", "--target", "base"); len(back.Findings) != 0 || len(back.Resolved) != len(bad.Findings) {
		t.Errorf("revert: introduced %d resolved %d", len(back.Findings), len(back.Resolved))
	}
}

// What the Kotlin-specific mappings report, exactly.
func TestKotlinDefectMessages(t *testing.T) {
	bad := kotlinDefects(t, 0, "--rev", "bad", "--rule", "lost-errors", "--rule", "config", "--rule", "architecture", "--rule", "dependencies")
	var got []string
	for _, f := range bad.Findings {
		got = append(got, f.Rule+" "+f.File+":"+itoa(f.Line)+" "+f.Message)
	}
	slop := "app/src/main/kotlin/shop/service/Slop.kt"
	want := []string{
		"architecture/import-policy app/src/main/kotlin/shop/service/OrderService.kt:3 app/src/main/kotlin/shop/service imports app/src/main/kotlin/shop/api: forbidden by rule \"service-not-api\" (app/src/main/kotlin/shop/service must not depend on app/src/main/kotlin/shop/api)",
		"dependencies/unresolved-import " + slop + ":4 import shop.domain.Invoice: package shop.domain is in the repository but declares no Invoice (no Kotlin file of it declares it at top level, and no .java file at that path)",
		"lost-errors/empty-handler " + slop + ":24 empty catch block discards the exception",
		"lost-errors/error-to-success " + slop + ":31 catch block only does `null`: the failure becomes an ordinary value and the exception is not used",
		"lost-errors/log-and-continue " + slop + ":40 the catch block only logs: the error is logged and execution continues as if the try block succeeded. Rethrow, return or handle the error",
		"config/undeclared-key " + slop + ":61 reads the configuration key SHOP_REGION, which .env.example does not declare",
		"lost-errors/log-and-rethrow " + slop + ":100 the catch logs `e` and rethrows it unchanged: whoever handles it upstream will likely log it again. Log it here and handle it, or rethrow it (with context added), not both",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Change mode on Kotlin: a re-implemented helper is a structural clone, a
// directory cycle inside a module is two cycle factors, nesting an existing
// function into a hotspot is a complexity factor, and the configured layering
// rule is a violation at the import.
func TestKotlinChange(t *testing.T) {
	bad, _ := checked(t, "kotlin", "base", "reuse-bad")
	if len(bad.Factors) != 1 || bad.Factors[0].Kind != "duplication" ||
		!slices.Equal(relatedSymbols(bad.Factors[0]), []string{"app/src/main/kotlin/shop/blog/Tags.kt:3 slugTag", "core/src/main/kotlin/shop/text/Slug.kt:3 slugify"}) {
		t.Errorf("clone: %+v", bad.Factors)
	}
	if good, _ := checked(t, "kotlin", "base", "reuse-good"); len(good.Factors) != 0 {
		t.Errorf("reuse: %+v", good.Factors)
	}
	cyc, _ := checked(t, "kotlin", "base", "cycle")
	var got []string
	for _, f := range cyc.Factors {
		got = append(got, f.Change+" "+f.Kind+" "+f.Language+" "+f.Module)
	}
	if strings.Join(got, ", ") != "introduced cycle kotlin core/src/main/kotlin/shop/domain, introduced cycle kotlin core/src/main/kotlin/shop/text" {
		t.Errorf("cycle: %v", got)
	}
	nest, _ := checked(t, "kotlin", "base", "nest-bad")
	disc := lineOf(t, filepath.Join(fixtures, "kotlin/nest-bad/core/src/main/kotlin/shop/domain/Discount.kt"), "fun discountRate")
	if len(nest.Factors) != 1 || factorAt(nest.Factors[0]) != "introduced complexity core/src/main/kotlin/shop/domain/Discount.kt:"+itoa(disc)+" discountRate" {
		t.Errorf("nest: %+v", nest.Factors)
	}
	layer, _ := checked(t, "kotlin", "base", "bad", "--config", scenarios["kotlin"].Config)
	imp := lineOf(t, filepath.Join(fixtures, "kotlin/bad/app/src/main/kotlin/shop/service/OrderService.kt"), "import shop.api.OrderController")
	var kinds []string
	for _, f := range layer.Factors {
		kinds = append(kinds, factorAt(f))
	}
	if !slices.Contains(kinds, "introduced rule_violation app/src/main/kotlin/shop/service/OrderService.kt:"+itoa(imp)+" ") {
		t.Errorf("layering: %v", kinds)
	}
}

// The judgement detectors read Kotlin: one positive item per detector, and
// nothing for the near misses.
func TestKotlinJudgement(t *testing.T) {
	c, r := judged(t, "judgement-kotlin", "positive")
	wantSignals(t, "kotlin", signals(c),
		"trimmed thin-wrapper", "Store.key thin-wrapper", "tail thin-wrapper", "sum thin-wrapper",
		"extras unrelated-tuple", "tail unrelated-tuple",
		"problems literal-check-loop", "price flat-split",
		"label constant-argument", "pad unused-option", "sum unused-parameter", "Shape single-implementation",
		"writeCsv change-island")
	if r.code != 0 {
		t.Errorf("judgement never fails: exit %d", r.code)
	}
	for _, it := range c.Judgement.Items {
		if it.Language != "kotlin" {
			t.Errorf("item language: %+v", it)
		}
		if it.Symbol == "label" && it.Signals[0].Question != "Every caller passes `false` for `upper`: is the parameter needed?" {
			t.Errorf("the question names the value and the parameter: %+v", it.Signals[0])
		}
	}
	for _, s := range c.Judgement.Support {
		if !slices.Contains(s.Languages, "kotlin") {
			t.Errorf("%s does not list kotlin: %v", s.Detector, s.Languages)
		}
	}
	c, _ = judged(t, "judgement-kotlin", "near-miss")
	wantSignals(t, "kotlin near miss", signals(c))
}
