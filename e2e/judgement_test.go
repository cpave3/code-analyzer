package e2e

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/scorev2"
)

// judged runs `check` on a fixture variant and decodes the report.
func judged(t *testing.T, scenario, target string, extra ...string) (scorev2.CheckReport, run) {
	t.Helper()
	args := append([]string{"check", "--repo", repos[scenario], "--base", "base", "--target", target, "--no-cache", "--format", "json", "--fail-on", "none"}, extra...)
	r := cli(t, args...)
	var c scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &c); err != nil {
		t.Fatalf("%s %s: %v\n%s", scenario, target, err, r.stderr)
	}
	return c, r
}

// signals lists a report's judgement items as "symbol detector", sorted.
func signals(c scorev2.CheckReport, only ...string) []string {
	out := []string{}
	if c.Judgement == nil {
		return out
	}
	for _, it := range c.Judgement.Items {
		for _, s := range it.Signals {
			if len(only) == 0 || slices.Contains(only, s.Detector) {
				out = append(out, it.Symbol+" "+s.Detector)
			}
		}
	}
	sort.Strings(out)
	return out
}

func wantSignals(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

// A new private function with one caller, a tiny body and no test of its own.
func TestJudgementThinWrapper(t *testing.T) {
	c, _ := judged(t, "judgement-go", "positive")
	wantSignals(t, "go", signals(c, "thin-wrapper"), "trimmed thin-wrapper", "cond2 thin-wrapper")
	for _, it := range c.Judgement.Items {
		if it.Symbol == "trimmed" && (it.File != "thin/thin.go" || it.StartLine != 23 || !strings.Contains(it.Signals[0].Detail, "Resume") ||
			it.Signals[0].Question != "Did this name add meaning, or only move a line?") {
			t.Errorf("an item names the code, the signal and the question: %+v", it)
		}
	}
	c, _ = judged(t, "judgement-ts", "positive")
	wantSignals(t, "typescript", signals(c, "thin-wrapper"), "trimmed thin-wrapper", "Store.key thin-wrapper", "tail thin-wrapper",
		"fixed thin-wrapper", "awaited thin-wrapper", "literal thin-wrapper", "arrow thin-wrapper")
	for _, sc := range []string{"judgement-go", "judgement-ts"} {
		c, _ = judged(t, sc, "near-miss")
		wantSignals(t, sc+" near miss", signals(c, "thin-wrapper"))
	}
}

// Several values computed from nothing in common.
func TestJudgementUnrelatedTuple(t *testing.T) {
	c, _ := judged(t, "judgement-go", "positive")
	wantSignals(t, "go", signals(c, "unrelated-tuple"), "extras unrelated-tuple", "guarded unrelated-tuple")
	c, _ = judged(t, "judgement-ts", "positive")
	wantSignals(t, "typescript", signals(c, "unrelated-tuple"), "extras unrelated-tuple", "tail unrelated-tuple",
		"fixed unrelated-tuple", "awaited unrelated-tuple", "literal unrelated-tuple", "arrow unrelated-tuple")
	for _, sc := range []string{"judgement-go", "judgement-ts"} {
		c, _ = judged(t, sc, "near-miss")
		wantSignals(t, sc+" near miss", signals(c, "unrelated-tuple"))
	}
}

// A loop over literal checks that were branches before.
func TestJudgementLiteralCheckLoop(t *testing.T) {
	c, _ := judged(t, "judgement-go", "positive")
	wantSignals(t, "go", signals(c, "literal-check-loop"), "Problems literal-check-loop")
	for _, it := range c.Judgement.Items {
		if it.Symbol == "Problems" && (it.StartLine != 17 || it.EndLine != 24) {
			t.Errorf("the item names the loop's line: %+v", it)
		}
	}
	c, _ = judged(t, "judgement-ts", "positive")
	wantSignals(t, "typescript", signals(c, "literal-check-loop"), "problems literal-check-loop", "firstProblem literal-check-loop")
	for _, sc := range []string{"judgement-go", "judgement-ts"} {
		c, _ = judged(t, sc, "near-miss")
		wantSignals(t, sc+" near miss", signals(c, "literal-check-loop"))
	}
}

// A changed callable cut into new ones while its summed cognitive
// complexity did not fall is one flat-split item, on the callable, naming
// the pieces; moved-code asks about the pieces only with flat-split off.
func TestJudgementFlatSplit(t *testing.T) {
	flatOff := writeConfig(t, `{"configVersion": 1, "rules": {"judgement/flat-split": "off"}}`)
	for sc, want := range map[string][2][]string{
		"judgement-go": {{"Price flat-split", "Start flat-split"}, {"shipping moved-code", "extras moved-code"}}, // extras also returns an unrelated tuple
		"judgement-ts": {{"price flat-split"}, {"shipping moved-code"}},
	} {
		c, _ := judged(t, sc, "positive")
		wantSignals(t, sc, signals(c, "flat-split", "moved-code"), want[0]...)
		c, _ = judged(t, sc, "positive", "--config", flatOff)
		wantSignals(t, sc+", flat-split off", signals(c, "flat-split", "moved-code"), want[1]...)
		c, _ = judged(t, sc, "near-miss")
		wantSignals(t, sc+" near miss", signals(c, "flat-split", "moved-code"))
	}
	for _, v := range []string{"wrapper", "renamed"} {
		c, _ := judged(t, "rename", v)
		wantSignals(t, "a rename is not a split: "+v, signals(c, "flat-split", "moved-code"))
	}
	c, _ := judged(t, "judgement-go", "relocated")
	wantSignals(t, "relocated", signals(c, "flat-split", "moved-code"), "Price flat-split")
	for _, it := range c.Judgement.Items {
		sig := it.Signals[0]
		var pieces []string
		for _, p := range sig.Related {
			pieces = append(pieces, p.Symbol)
		}
		if !strings.HasPrefix(sig.Detail, "split into 3 functions; total cognitive complexity 12 → 12, so nothing got simpler, the code was divided") ||
			strings.Join(pieces, " ") != "discounted shipping" || !strings.HasPrefix(sig.Question, "Are these pieces units a reader would name?") {
			t.Errorf("the item: %+v", sig)
		}
	}
	c, _ = judged(t, "judgement-go", "relocated", "--config", flatOff)
	wantSignals(t, "relocated, flat-split off", signals(c, "flat-split", "moved-code"), "shipping moved-code", "discounted moved-code")
}

// The agent's own splits of LEG-727: ResumeAuthor was cut without getting
// simpler (a flat split, its piece a two-statement wrapper); Field.Accepts
// (10 → 4 + 4) and Schema (3 → 1 + 1) were de-nested, which is asked about
// by neither flat-split nor moved-code.
func TestJudgementLEG727(t *testing.T) {
	c, _ := judged(t, "judgement-leg727", "split")
	wantSignals(t, "leg-727", signals(c),
		"keepSlotHookOffs thin-wrapper", "ResumeAuthor flat-split",
		"Step.agentExtras unrelated-tuple",
		"Definition.Problems literal-check-loop")
	for _, it := range c.Judgement.Items {
		if it.Symbol == "ResumeAuthor" && !strings.Contains(it.Signals[0].Detail, "`keepSlotHookOffs` is 2 statement(s) with one caller") {
			t.Errorf("the small-piece cue: %+v", it.Signals[0])
		}
	}
}

// New code that only other new code refers to.
func TestJudgementChangeIsland(t *testing.T) {
	c, _ := judged(t, "judgement-island", "positive")
	wantSignals(t, "positive", signals(c, "change-island"),
		"writeCSV change-island", "summary change-island", "JSONOptions change-island", "toCsv change-island")
	related := map[string]string{"writeCSV": "csvRow", "summary": "totalLine", "JSONOptions": "ToJSON", "toCsv": "row"}
	for _, it := range c.Judgement.Items {
		for _, sig := range it.Signals {
			if sig.Detector != "change-island" {
				continue
			}
			if len(sig.Related) != 1 || sig.Related[0].Symbol != related[it.Symbol] || !strings.Contains(sig.Caveat, "matched by name") ||
				sig.Question != "Nothing that existed before this change refers to these: where is it wired in?" {
				t.Errorf("an island lists its members, with the caveat: %s %+v", it.Symbol, sig)
			}
		}
	}
	// A comment on any member accepts the island.
	if a := c.Judgement.Accepted; len(a) != 1 || a[0].Symbol != "toXML" || a[0].By != "comment" || a[0].Detector != "change-island" {
		t.Errorf("accepted by comment: %+v", a)
	}
	// Wired in by a call in existing code, entry points, library surface, a
	// method of an existing type, a lone unused function, and a same-named
	// older identifier.
	c, _ = judged(t, "judgement-island", "near-miss")
	wantSignals(t, "near miss", signals(c, "change-island"))

	cfg := writeConfig(t, `{"configVersion": 1, "judgement": {"accept": [{"detector": "change-island", "symbol": "row", "reason": "the export page wires it"}]}}`)
	c, _ = judged(t, "judgement-island", "positive", "--config", cfg, "--path", "src")
	wantSignals(t, "in scope, accepted by a pattern for a member", signals(c, "change-island"))
	if len(c.Judgement.Accepted) != 1 || c.Judgement.Accepted[0].Symbol != "toCsv" {
		t.Errorf("accepted by config: %+v", c.Judgement.Accepted)
	}
}

// When moved code accounts for most of a debt drop, the report says so.
func TestJudgementRelocatedDebt(t *testing.T) {
	// Price is a cognitive-12 callable: a lower threshold gives it debt to
	// relocate.
	cfg := writeConfig(t, `{"configVersion": 1, "complexity": {"hotspotCognitive": 8}}`)
	c, _ := judged(t, "judgement-go", "relocated", "--config", cfg)
	if c.ScopeDebtAfter >= c.ScopeDebtBefore {
		t.Fatalf("the fixture should drop debt: %v -> %v", c.ScopeDebtBefore, c.ScopeDebtAfter)
	}
	if c.Relocated == nil || c.Relocated.Points != c.ScopeDebtBefore-c.ScopeDebtAfter || c.Relocated.Drop != c.Relocated.Points {
		t.Fatalf("the whole drop is relocated code: %+v", c.Relocated)
	}
	r := cli(t, "check", "--repo", repos["judgement-go"], "--base", "base", "--target", "relocated", "--no-cache", "--config", cfg)
	if !strings.Contains(r.stdout, "debt down 4, of which ~4 is relocated code") {
		t.Errorf("no relocated-debt note:\n%s", r.stdout)
	}
	for _, v := range []string{"near-miss", "positive"} {
		if c, _ := judged(t, "judgement-go", v, "--config", cfg); (c.Relocated != nil) != (v == "positive") {
			t.Errorf("%s: %+v (the near miss rewrote the code it took out)", v, c.Relocated)
		}
	}
}

// An edit to one copy of a clone group that leaves the other copies as they
// were.
func TestJudgementDivergentClone(t *testing.T) {
	c, _ := judged(t, "judgement-clone", "positive")
	wantSignals(t, "positive", signals(c, "divergent-clone"), "labelShop divergent-clone", "retailTotal divergent-clone", "retailTotal divergent-clone")
	for _, it := range c.Judgement.Items {
		sig := it.Signals[0]
		switch it.File + " " + it.Symbol {
		case "price/price.go retailTotal":
			if len(sig.Related) != 1 || sig.Related[0].Symbol != "wholesaleTotal" || sig.Related[0].File != "price/price.go" ||
				sig.Question != "The same code exists at `wholesaleTotal` (price/price.go:38-50): does this change apply there too?" {
				t.Errorf("the item names the copy left behind: %+v", sig)
			}
		case "price/label.go labelShop":
			if len(sig.Related) != 2 || !strings.Contains(sig.Detail, "2 structural copies") {
				t.Errorf("a group of three leaves two copies: %+v", sig)
			}
		}
	}
	// The same edit to every copy, an edit of names and literals only, a
	// rename, a move, a merge and a formatting-only touch are not
	// divergence; a codeeval-ignore comment accepts one.
	c, _ = judged(t, "judgement-clone", "near-miss")
	wantSignals(t, "near miss", signals(c, "divergent-clone"))
	if a := c.Judgement.Accepted; len(a) != 1 || a[0].Symbol != "roundAbroad" || a[0].By != "comment" || a[0].Detector != "divergent-clone" {
		t.Errorf("accepted by comment: %+v", a)
	}
	cfg := writeConfig(t, `{"configVersion": 1, "judgement": {"accept": [{"detector": "divergent-clone", "path": "src/**", "reason": "web prices differ"}]}}`)
	c, _ = judged(t, "judgement-clone", "positive", "--config", cfg)
	wantSignals(t, "accepted in config", signals(c, "divergent-clone"), "labelShop divergent-clone", "retailTotal divergent-clone")
	if len(c.Judgement.Accepted) != 1 || c.Judgement.Accepted[0].File != "src/price.ts" {
		t.Errorf("accepted by config: %+v", c.Judgement.Accepted)
	}
}

// When duplication debt falls because copies diverged, the report says so.
func TestJudgementDivergedDuplication(t *testing.T) {
	pos, _ := judged(t, "judgement-clone", "positive")
	drop := pos.ScopeDebtBefore - pos.ScopeDebtAfter
	if pos.Diverged == nil || math.Abs(pos.Diverged.Drop-drop) > 0.001 || pos.Diverged.Points != pos.Diverged.Drop {
		t.Fatalf("the whole duplication drop is diverged copies (%v): %+v", drop, pos.Diverged)
	}
	r := cli(t, "check", "--repo", repos["judgement-clone"], "--base", "base", "--target", "positive", "--no-cache")
	if !strings.Contains(r.stdout, "duplication debt down 8.15, of which ~8.15 is copies that diverged: `labelShop`, `retailTotal` were edited") {
		t.Errorf("no diverged-copies note:\n%s", r.stdout)
	}
	// An accepted item still diverged; a merged copy (taxAbroad) did not.
	c, _ := judged(t, "judgement-clone", "near-miss")
	if c.Diverged == nil || c.Diverged.Points != 2.25 || c.Diverged.Drop != 3.6 {
		t.Errorf("part of the drop: %+v", c.Diverged)
	}
	off := writeConfig(t, `{"configVersion": 1, "judgement": {"disable": ["divergent-clone"]}}`)
	none, _ := judged(t, "judgement-clone", "positive", "--config", off)
	if none.Diverged != nil || none.ScopeDebtAfter != pos.ScopeDebtAfter || none.Ledger.Debt != pos.Ledger.Debt {
		t.Errorf("off, there is no note and the debt is the same: %+v", none.Diverged)
	}
}

// Judgement items never fail a check, and add no debt: with the detectors
// off, everything else is the same.
func TestJudgementHasNoEffectOnTheGate(t *testing.T) {
	off := writeConfig(t, `{"configVersion": 1, "judgement": {"disable": ["thin-wrapper", "unrelated-tuple", "literal-check-loop", "moved-code", "divergent-clone", "change-island", "flat-split"]}}`)
	for _, tc := range [][2]string{{"judgement-go", "positive"}, {"judgement-leg727", "split"}, {"judgement-ts", "positive"}, {"judgement-clone", "positive"}} {
		for _, failOn := range []string{"net-debt", "new-debt", "gates"} {
			on, r1 := judged(t, tc[0], tc[1], "--fail-on", failOn)
			none, r2 := judged(t, tc[0], tc[1], "--fail-on", failOn, "--config", off)
			if len(on.Judgement.Items) == 0 || len(none.Judgement.Items) != 0 {
				t.Fatalf("%v: %d items on, %d off", tc, len(on.Judgement.Items), len(none.Judgement.Items))
			}
			if r1.code != r2.code || on.Failed != none.Failed || on.ScopeDebtAfter != none.ScopeDebtAfter || len(on.Factors) != len(none.Factors) || on.Ledger.Debt != none.Ledger.Debt {
				t.Errorf("%v --fail-on %s: judgement changed the check: exit %d and %d", tc, failOn, r1.code, r2.code)
			}
		}
	}
	// analyze passes with items listed, and quick lists them; broad leaves
	// them to quick.
	for checks, want := range map[string]bool{"all": true, "quick": true, "broad": false} {
		r := cli(t, "analyze", "--repo", repos["judgement-go"], "--base", "base", "--target", "relocated", "--no-cache",
			"--debt-fail-on", "new-debt", "--defects-fail-on", "gate", "--checks", checks)
		if r.code != 0 || strings.Contains(r.stdout, "# Requires judgement") != want || strings.Contains(r.stdout, "Failure fingerprint") {
			t.Errorf("--checks %s: exit %d, section %v\n%s", checks, r.code, !want, r.stdout)
		}
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "codeeval.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Detectors, thresholds and accepted patterns are configuration.
func TestJudgementConfig(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
		accepted   int
	}{
		{"disable", `"disable": ["thin-wrapper", "flat-split"]`, []string{"extras unrelated-tuple", "guarded unrelated-tuple", "Problems literal-check-loop", "shipping moved-code", "extras moved-code"}, 0},
		{"thresholds", `"thinWrapper": {"maxStatements": 1}, "unrelatedTuple": {"minResults": 3}, "literalCheckLoop": {"minChecks": 3}, "movedCode": {"minTokens": 60}`,
			[]string{"trimmed thin-wrapper", "Price flat-split", "cond2 thin-wrapper"}, 0},
		{"similarity", `"disable": ["thin-wrapper", "unrelated-tuple", "literal-check-loop"], "movedCode": {"similarity": 1}`, []string{}, 0},
		{"accept", `"accept": [{"detector": "thin-wrapper", "path": "thin/**", "reason": "named steps"}, {"symbol": "extras", "reason": "read together"}]`,
			[]string{"Problems literal-check-loop", "Price flat-split", "guarded unrelated-tuple"}, 4},
	} {
		c, _ := judged(t, "judgement-go", "positive", "--config", writeConfig(t, `{"configVersion": 1, "judgement": {`+tc.body+`}}`))
		wantSignals(t, tc.name, signals(c), tc.want...)
		if len(c.Judgement.Accepted) != tc.accepted {
			t.Errorf("%s: accepted %+v", tc.name, c.Judgement.Accepted)
		}
	}
	// A codeeval-ignore comment keeps one item, with its reason.
	c, _ := judged(t, "judgement-go", "near-miss")
	if a := c.Judgement.Accepted; len(a) != 1 || a[0].Symbol != "dashed" || a[0].By != "comment" || a[0].Reason != "the domain's word for it" {
		t.Errorf("accepted by comment: %+v", a)
	}
	for _, body := range []string{`"disable": ["thin"]`, `"accept": [{"symbol": "x"}]`, `"accept": [{"reason": "everything"}]`,
		`"accept": [{"detector": "nope", "symbol": "x", "reason": "r"}]`, `"movedCode": {"similarity": 2}`, `"thinWrapper": {"maxStatements": -1}`} {
		if r := cli(t, "check", "--repo", repos["judgement-go"], "--base", "base", "--target", "positive", "--config", writeConfig(t, `{"configVersion": 1, "judgement": {`+body+`}}`)); r.code != 1 || !strings.Contains(r.stderr, "judgement") {
			t.Errorf("%s should be refused: exit %d %s", body, r.code, r.stderr)
		}
	}
}

// context is the additionalContext of a hook that did not block.
func context(t *testing.T, r run) string {
	t.Helper()
	if strings.TrimSpace(r.stdout) == "" {
		return ""
	}
	var out struct {
		Decision           string
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatalf("%v: %q", err, r.stdout)
	}
	if r.code != 0 || out.Decision != "" || out.HookSpecificOutput.HookEventName != "Stop" {
		t.Errorf("judgement must not block: exit %d %q", r.code, r.stdout)
	}
	return out.HookSpecificOutput.AdditionalContext
}

var askedOf = []string{"keep it, with a one-line reason, or undo or redo it", "`keepSlotHookOffs`", "`Step.agentExtras`", "`Definition.Problems`", "`ResumeAuthor`",
	"Did this name add meaning, or only move a line?", "Are these pieces units a reader would name?"}

// The Claude Code hook asks about each item once, without blocking; a stop
// that blocks lists the items beside what failed.
//
// LEG-727's split also makes Step.Start and Step.StartOnTask structural
// copies, a new clone that structure blocks (c), so these stops run under
// net-debt, which the split passes.
func TestStopHookAsksAboutJudgementItems(t *testing.T) {
	h := newHookRepo(t, "judgement-leg727", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt")
	h.start("A", "startup")
	h.git("checkout", "-q", "split", "--", ".")
	r := h.stop("A")
	got := context(t, r)
	for _, want := range askedOf {
		if !strings.Contains(got, want) {
			t.Errorf("the hook should ask %q:\n%s", want, got)
		}
	}
	if got := context(t, h.stop("A")); got != "" {
		t.Errorf("an item is asked about once:\n%s", got)
	}
	if h.state("A", "hook-state.blocks") != "" {
		t.Error("a judgement item spends no block")
	}

	// Debt over the budget blocks, and the items come with it.
	h = newHookRepo(t, "judgement-leg727", "base", "CODEEVAL_DEBT_FAIL_ON=net-debt", "CODEEVAL_DEBT_BUDGET=0")
	h.start("B", "startup")
	h.git("checkout", "-q", "split", "--", ".")
	os.WriteFile(filepath.Join(h.dir, "workflow", "big.go"), []byte("package workflow\n"+branchy("Big", 36)), 0o644)
	r = h.stop("B")
	if r.code != 2 || !strings.Contains(r.stderr, "Big") || strings.Count(r.stderr, "`keepSlotHookOffs` at") != 1 {
		t.Errorf("a blocked stop lists both: exit %d\n%s", r.code, r.stderr)
	}
	if got := context(t, h.stop("B")); got != "" {
		t.Errorf("items listed in a block are not asked again:\n%s", got)
	}
}

// The Legato hook does the same in Legato's contract. Legato forwards a
// stop's context once its runner supports it, so the items also come with
// any block.
// It runs under net-debt for the reason above.
func TestLegatoStopAsksAboutJudgementItems(t *testing.T) {
	a := newLegatoAgent(t)
	a.env = append(a.env, "CODEEVAL_DEBT_FAIL_ON=net-debt")
	copyVariant := func(v string) {
		if err := scenarios["judgement-leg727"].Materialize(v, a.work); err != nil {
			t.Fatal(err)
		}
	}
	copyVariant("base")
	a.commit("base")
	a.start()
	copyVariant("split")
	r := a.stop(false)
	a.want(r, 0, "judgement items only")
	got := context(t, r)
	for _, want := range askedOf {
		if !strings.Contains(got, want) {
			t.Errorf("the hook should ask %q:\n%s", want, got)
		}
	}
	r = a.stop(true)
	if a.want(r, 0, "a second stop"); context(t, r) != "" {
		t.Errorf("an item is asked about once:\n%s", r.stdout)
	}
	a.write("big.go", "package m\n"+branchy("Big", 46))
	r = a.stop(false)
	a.want(r, 2, "over the budget")
	if !strings.Contains(r.stderr, "Big") || strings.Count(r.stderr, "`keepSlotHookOffs` at") != 1 || len(r.stderr) > 9000 {
		t.Errorf("a blocked stop lists both (%d bytes):\n%s", len(r.stderr), r.stderr)
	}
}

// manyThin is a change with n thin wrappers, each with one caller.
func manyThin(n int) string {
	var b strings.Builder
	b.WriteString("package workflow\n")
	for i := range n {
		fmt.Fprintf(&b, "\nfunc UseWrapper%[1]d(n int) int { return thinWrapper%[1]d(n) + %[1]d }\n\nfunc thinWrapper%[1]d(n int) int { return n * %[1]d }\n", i)
	}
	return b.String()
}

func asked(texts ...string) int {
	seen := map[string]bool{}
	for _, t := range texts {
		for _, m := range regexp.MustCompile("`thinWrapper[0-9]+` at").FindAllString(t, -1) {
			seen[m] = true
		}
	}
	return len(seen)
}

// Every item is asked about, a batch at a stop, even once its code is
// committed and the base has moved past it. Code undone meanwhile is not.
func TestStopHookAsksAboutEveryItem(t *testing.T) {
	const n = 30
	h := newHookRepo(t, "judgement-leg727", "base")
	h.start("A", "startup")
	path := filepath.Join(h.dir, "workflow", "many.go")
	os.WriteFile(path, []byte(manyThin(n)), 0o644)
	h.git("add", "-A")
	h.git("commit", "-qm", "many")
	first := context(t, h.stop("A"))
	if got := asked(first); got == 0 || got == n {
		t.Fatalf("the first stop offers a batch: %d of %d", got, n)
	}
	if got, head := h.state("A", "checked-base"), h.git("rev-parse", "HEAD"); got != head {
		t.Fatalf("a pass still moves the debt base: %q, want %s", got, head)
	}
	all := []string{first}
	for range 10 {
		all = append(all, context(t, h.stop("A")))
	}
	if got := asked(all...); got != n {
		t.Errorf("asked about %d of %d items", got, n)
	}
	if all[len(all)-1] != "" || h.state("A", "judged-base") != "" {
		t.Errorf("nothing is left to ask: %q, judged-base %q", all[len(all)-1], h.state("A", "judged-base"))
	}

	h.start("B", "startup")
	os.WriteFile(filepath.Join(h.dir, "workflow", "more.go"), []byte(strings.ReplaceAll(manyThin(n), "Wrapper", "Wrapperx")), 0o644)
	h.git("add", "-A")
	h.git("commit", "-qm", "more")
	context(t, h.stop("B"))
	h.git("rm", "-q", "workflow/more.go")
	h.git("commit", "-qm", "undo")
	if got := context(t, h.stop("B")); got != "" {
		t.Errorf("undone code is not asked about:\n%s", got)
	}
}

// Items left over from an earlier stop are still asked about after the default
// branch is merged in, and its own code is not.
func TestStopHookAsksAboutNothingMainBroughtIn(t *testing.T) {
	const n = 30
	h := newHookRepo(t, "judgement-leg727", "base")
	h.git("checkout", "-q", "-B", "main")
	h.git("checkout", "-q", "-b", "feature")
	h.start("A", "startup")
	commit := func(name, body string) {
		os.WriteFile(filepath.Join(h.dir, "workflow", name), []byte(body), 0o644)
		h.git("add", "-A")
		h.git("commit", "-qm", name)
	}
	commit("many.go", manyThin(n))
	all := []string{context(t, h.stop("A"))}
	h.git("checkout", "-q", "main")
	commit("theirs.go", strings.ReplaceAll(manyThin(n), "Wrapper", "Wrapperx"))
	h.git("update-ref", "refs/remotes/origin/main", "HEAD")
	h.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	h.git("checkout", "-q", "feature")
	h.git("merge", "-q", "--no-edit", "main")
	for range 10 {
		all = append(all, context(t, h.stop("A")))
	}
	if got := asked(all...); got != n {
		t.Errorf("asked about %d of the session's %d items", got, n)
	}
	if strings.Contains(strings.Join(all, ""), "Wrapperx") {
		t.Error("asked about code main brought in")
	}
}

// Legato may drop what a pass offered, so blocks work through the items on
// their own.
func TestLegatoStopAsksAboutEveryItem(t *testing.T) {
	const n = 25
	a := newLegatoAgent(t)
	a.write("many.go", strings.Replace(manyThin(n), "package workflow", "package m", 1))
	var passed, blocked []string
	for range 6 {
		r := a.stop(false)
		a.want(r, 0, "items only")
		passed = append(passed, context(t, r))
	}
	if got := asked(passed...); got != n {
		t.Errorf("passes asked about %d of %d", got, n)
	}
	for i := range 4 {
		a.write(fmt.Sprintf("big%d.go", i), "package m\n"+branchy(fmt.Sprintf("Big%d", i), 36+i))
		r := a.stop(false, "CODEEVAL_HOOK_MAX_BLOCKS=9")
		a.want(r, 2, "a block")
		blocked = append(blocked, r.stderr)
	}
	if got := asked(blocked...); got != n {
		t.Errorf("blocks listed %d of %d", got, n)
	}
}

// splitRepo is a change that cuts Process (four sequential ifs, cognitive
// 4) into large (three ifs, 29 tokens) and small (one if, under the 20
// tokens moved-code needs), both in helper.go: 4 → 0 + 3 + 1, a flat split.
// Process keeps two statements: a one-statement body would make large look
// like Process renamed, with Process left as a wrapper.
func splitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "go.mod", "module example.com/m\n\ngo 1.22\n", "init")
	if err := os.MkdirAll(filepath.Join(dir, "m"), 0o755); err != nil {
		t.Fatal(err)
	}
	commit(t, dir, "m/m.go", "package m\n\n// Process scores n.\nfunc Process(n int) int {\n\tr := 0\n\tif n > 1 {\n\t\tr += 1\n\t}\n\tif n > 2 {\n\t\tr += 2\n\t}\n\tif n > 3 {\n\t\tr += 3\n\t}\n\tif n > 4 {\n\t\tr += 4\n\t}\n\treturn r\n}\n", "base")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("m/m.go", "package m\n\n// Process scores n.\nfunc Process(n int) int {\n\tr := large(n)\n\treturn r + small(n)\n}\n")
	write("m/helper.go", "package m\n\nfunc large(n int) int {\n\tr := 0\n\tif n > 1 {\n\t\tr += 1\n\t}\n\tif n > 2 {\n\t\tr += 2\n\t}\n\tif n > 3 {\n\t\tr += 3\n\t}\n\treturn r\n}\n\nfunc small(n int) int {\n\tif n > 4 {\n\t\treturn 4\n\t}\n\treturn 0\n}\n")
	return dir
}

// The sum covers every new callable the split callable reaches, whatever
// its size: a piece too small to attribute still counts, so 4 → 4 is a
// flat split, not a simplification.
func TestFlatSplitCountsSmallPieces(t *testing.T) {
	dir := splitRepo(t)
	c, _ := judgedIn(t, dir)
	wantSignals(t, "small pieces count", signals(c, "flat-split", "moved-code"), "Process flat-split")
	for _, it := range c.Judgement.Items {
		if d := it.Signals[0].Detail; !strings.HasPrefix(d, "split into 3 functions; total cognitive complexity 4 → 4") {
			t.Errorf("detail %q", d)
		}
	}
}

// A path scope holding only the pieces still asks about the split.
func TestFlatSplitInScopeOfItsPieces(t *testing.T) {
	dir := splitRepo(t)
	c, _ := judgedIn(t, dir, "--path", "m/helper.go")
	wantSignals(t, "scoped to the pieces", signals(c, "flat-split", "moved-code"), "Process flat-split")
	c, _ = judgedIn(t, dir, "--path", "elsewhere")
	wantSignals(t, "scoped away", signals(c, "flat-split", "moved-code"))
}

// judgedIn checks a repository's working tree against HEAD.
func judgedIn(t *testing.T, dir string, extra ...string) (scorev2.CheckReport, run) {
	t.Helper()
	r := cli(t, append([]string{"check", "--repo", dir, "--base", "HEAD", "--working-tree", "--no-cache", "--format", "json"}, extra...)...)
	var c scorev2.CheckReport
	if err := json.Unmarshal([]byte(r.stdout), &c); err != nil || c.Judgement == nil {
		t.Fatalf("%v\n%s %s", err, r.stdout, r.stderr)
	}
	return c, r
}
