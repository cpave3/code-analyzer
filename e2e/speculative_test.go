package e2e

import (
	"sort"
	"testing"
)

var speculative = []string{"constant-argument", "unused-option", "unused-parameter", "single-implementation"}

// Speculative generality: parameters every caller fills the same way,
// options no caller passes, parameters the body never reads, and
// abstractions with one implementation.
func TestJudgementSpeculativeGenerality(t *testing.T) {
	c, r := judged(t, "judgement-spec", "positive")
	var got []string
	for _, d := range speculative {
		got = append(got, signals(c, d)...)
	}
	sort.Strings(got)
	wantSignals(t, "positive", got,
		"format constant-argument", "label constant-argument",
		"connect unused-option", "pad unused-option",
		"render unused-parameter", "sum unused-parameter",
		"Store single-implementation", "Shape single-implementation")
	if r.code != 0 {
		t.Errorf("judgement never fails: exit %d", r.code)
	}
	for _, it := range c.Judgement.Items {
		if it.Symbol == "format" && it.Signals[0].Question != "Every caller passes `\",\"` for `sep`: is the parameter needed?" {
			t.Errorf("the question names the value and the parameter: %+v", it.Signals[0])
		}
	}
	c, _ = judged(t, "judgement-spec", "near-miss")
	got = nil
	for _, d := range speculative {
		got = append(got, signals(c, d)...)
	}
	wantSignals(t, "near miss", got)
}
