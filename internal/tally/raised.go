package tally

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/scorev2"
)

// Item is one thing a check raised, by a key that does not depend on line
// numbers, so the same item is recognised across runs.
type Item struct {
	Check string `json:"check"`
	// Key: a defect finding's file and key; a debt factor's identity; a
	// judgement item's file and symbol (an accepted item has no id).
	Key string `json:"key"`
	// File is where the item is (v2): a later run rechecks it only when the
	// file is in that run's scope.
	File string `json:"file,omitempty"`
	// Lang is the file's language (v2), for a rule evaluated in some
	// languages and not others.
	Lang string `json:"lang,omitempty"`
	// ID is a judgement item's id (j-1a2b3c4d), as votes name it.
	ID string `json:"id,omitempty"`
}

// Run is one hook check: what it evaluated, what it raised, and what was
// suppressed or accepted then.
type Run struct {
	V       int    `json:"v"`
	Session string `json:"session"`
	Time    string `json:"time"` // RFC 3339, UTC
	Base    string `json:"base"`
	// What the run evaluated (v2): its tier (all | quick), --path scope
	// (none: everything), configuration hash, and the checks it did not
	// evaluate (off, deferred to another tier, unavailable): a name, or
	// name@language where it evaluated the rule in other languages.
	Checks     string   `json:"checks,omitempty"`
	Scope      []string `json:"scope,omitempty"`
	Config     string   `json:"config,omitempty"`
	Skipped    []string `json:"skipped,omitempty"`
	Raised     []Item   `json:"raised"`
	Suppressed []Item   `json:"suppressed"`
}

// rechecks reports whether run n evaluated what run r raised it in: the
// same configuration, the item's check, and its file in scope. A version 1
// run says none of this and is taken to have evaluated everything.
func (n Run) rechecks(it Item, r Run) bool {
	if n.V < 2 || r.V < 2 {
		return true
	}
	skipped := slices.Contains(n.Skipped, it.Check) || it.Lang != "" && slices.Contains(n.Skipped, it.Check+"@"+it.Lang)
	return n.Config == r.Config && !skipped && (it.File == "" || scorev2.Scope{Paths: n.Scope}.Match(it.File))
}

// AppendRun records a run.
func AppendRun(dir string, r Run) error {
	r.V, r.Session = RunVersion, Cut(r.Session, MaxSession)
	return appendLine(dir, RaisedFile, r)
}

// ReadRuns reads the runs in dir, in the order they were recorded.
func ReadRuns(dir string) ([]Run, int, error) {
	var out []Run
	skipped, err := readLines(dir, RaisedFile, func(line []byte) bool {
		var r Run
		if json.Unmarshal(line, &r) != nil || r.Time == "" {
			return false
		}
		out = append(out, r)
		return true
	})
	if err != nil {
		return nil, 0, fmt.Errorf("%s: %w", RaisedFile, err)
	}
	return out, skipped, nil
}

// factorChecks names the debt check of each factor kind.
var factorChecks = map[string]string{
	scorev2.KindComplexity: config.DebtComplexity,
	scorev2.KindParameters: config.DebtParameters,
	scorev2.KindLength:     config.DebtLength,
	scorev2.KindDuplicate:  config.DebtDuplication,
	scorev2.KindViolation:  config.DebtArchitecture,
	scorev2.KindCycle:      config.DebtArchitecture,
}

// Items lists what a change's check raised (introduced or worsened debt
// factors, introduced defect findings, judgement items: one per detector)
// and what it suppressed (findings silenced by codeeval-ignore, accepted
// judgement items). Call it before any --top limit.
func Items(ck *scorev2.CheckReport, d *rules.Report) (raised, suppressed []Item) {
	raised, suppressed = []Item{}, []Item{}
	for _, f := range ck.Factors {
		raised = append(raised, Item{Check: config.DebtCategory + "/" + factorChecks[f.Kind], Key: f.ID, File: f.Location.File, Lang: f.Language})
	}
	for _, f := range d.Findings {
		raised = append(raised, findingItem(f))
	}
	for _, f := range d.Suppressed {
		suppressed = append(suppressed, findingItem(f))
	}
	if j := ck.Judgement; j != nil {
		for _, it := range j.Items {
			for _, s := range it.Signals {
				raised = append(raised, Item{Check: judged(s.Detector), Key: it.File + "|" + it.Symbol, File: it.File, Lang: it.Language, ID: it.ID})
			}
		}
		for _, a := range j.Accepted {
			suppressed = append(suppressed, Item{Check: judged(a.Detector), Key: a.File + "|" + a.Symbol, File: a.File})
		}
	}
	return raised, suppressed
}

// Unevaluated lists the checks a change's run did not evaluate: defect rules
// checked in no language (off, deferred to another tier, unavailable), as
// rule@language where it checked the rule in other languages, judgement
// detectors that are off or did not run, and debt components that are off.
func Unevaluated(checks []config.Check, ck *scorev2.CheckReport, d *rules.Report) []string {
	ran := map[string]bool{}
	var partly []string // rule@language not checked
	for _, c := range d.Coverage {
		ran[c.Rule] = ran[c.Rule] || c.Status == "checked"
		if c.Status != "checked" {
			partly = append(partly, c.Rule+"@"+c.Language)
		}
	}
	if j := ck.Judgement; j != nil {
		for _, s := range j.Support {
			ran[judged(s.Detector)] = !s.Disabled
		}
	}
	for _, c := range config.DebtComponents {
		ran[config.DebtCategory+"/"+c] = !slices.Contains(ck.DebtOff, c)
	}
	var out []string
	for _, c := range checks {
		if !ran[c.Name] {
			out = append(out, c.Name)
		}
	}
	for _, p := range partly {
		if rule, _, _ := strings.Cut(p, "@"); ran[rule] {
			out = append(out, p)
		}
	}
	return out
}

func findingItem(f rules.Finding) Item {
	return Item{Check: f.Rule, Key: f.File + "|" + f.Key, File: f.File, Lang: f.Language}
}

func judged(detector string) string { return config.JudgementCategory + "/" + detector }
