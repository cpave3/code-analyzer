package tally

import (
	"encoding/json"
	"fmt"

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
	// ID is a judgement item's id (j-1a2b3c4d), as votes name it.
	ID string `json:"id,omitempty"`
}

// Run is one hook check: what it raised, and what was suppressed or
// accepted then.
type Run struct {
	V          int    `json:"v"`
	Session    string `json:"session"`
	Time       string `json:"time"` // RFC 3339, UTC
	Base       string `json:"base"`
	Raised     []Item `json:"raised"`
	Suppressed []Item `json:"suppressed"`
}

// AppendRun records a run.
func AppendRun(dir string, r Run) error {
	r.V, r.Session = Version, Cut(r.Session, MaxSession)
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
		raised = append(raised, Item{Check: config.DebtCategory + "/" + factorChecks[f.Kind], Key: f.ID})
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
				raised = append(raised, Item{Check: judged(s.Detector), Key: it.File + "|" + it.Symbol, ID: it.ID})
			}
		}
		for _, a := range j.Accepted {
			suppressed = append(suppressed, Item{Check: judged(a.Detector), Key: a.File + "|" + a.Symbol})
		}
	}
	return raised, suppressed
}

func findingItem(f rules.Finding) Item { return Item{Check: f.Rule, Key: f.File + "|" + f.Key} }

func judged(detector string) string { return config.JudgementCategory + "/" + detector }
