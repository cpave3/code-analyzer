package config

import (
	"cmp"
	"fmt"
	"slices"
)

// Judgement detectors.
const (
	JudgeThinWrapper = "thin-wrapper"
	JudgeTuple       = "unrelated-tuple"
	JudgeLiteralLoop = "literal-check-loop"
	JudgeMovedCode   = "moved-code"
)

var judgeDetectors = []string{JudgeThinWrapper, JudgeTuple, JudgeLiteralLoop, JudgeMovedCode}

// Judgement configures the detectors of code that requires judgement. A
// threshold left out (or 0) is its default.
type Judgement struct {
	// Disable detectors by name.
	Disable          []string         `json:"disable,omitempty"`
	ThinWrapper      ThinWrapper      `json:"thinWrapper,omitzero"`
	UnrelatedTuple   UnrelatedTuple   `json:"unrelatedTuple,omitzero"`
	LiteralCheckLoop LiteralCheckLoop `json:"literalCheckLoop,omitzero"`
	MovedCode        MovedCode        `json:"movedCode,omitzero"`
	// Accept lists patterns the project has decided to keep.
	Accept []AcceptedPattern `json:"accept,omitempty"`
}

// ThinWrapper: the most statements a thin wrapper has.
type ThinWrapper struct {
	MaxStatements int `json:"maxStatements,omitempty"`
}

// Limit is MaxStatements or its default.
func (t ThinWrapper) Limit() int { return cmp.Or(t.MaxStatements, 2) }

// UnrelatedTuple: the fewest values, errors aside, a tuple has.
type UnrelatedTuple struct {
	MinResults int `json:"minResults,omitempty"`
}

// Limit is MinResults or its default.
func (u UnrelatedTuple) Limit() int { return cmp.Or(u.MinResults, 2) }

// LiteralCheckLoop: the fewest checks that were branches before.
type LiteralCheckLoop struct {
	MinChecks int `json:"minChecks,omitempty"`
}

// Limit is MinChecks or its default.
func (l LiteralCheckLoop) Limit() int { return cmp.Or(l.MinChecks, 2) }

// MovedCode: how much of a new callable's body must be code its caller lost
// (0-1), and the smallest body compared.
type MovedCode struct {
	Similarity float64 `json:"similarity,omitempty"`
	MinTokens  int     `json:"minTokens,omitempty"`
}

// Limits are the similarity and the smallest body, or their defaults.
func (m MovedCode) Limits() (similarity float64, minTokens int) {
	return cmp.Or(m.Similarity, 0.8), cmp.Or(m.MinTokens, 20)
}

// AcceptedPattern is judgement code to keep: a detector (empty = every one),
// in paths and symbols matching the globs (empty = any), and why.
type AcceptedPattern struct {
	Detector string `json:"detector,omitempty"`
	Path     string `json:"path,omitempty"`
	Symbol   string `json:"symbol,omitempty"`
	Reason   string `json:"reason"`
}

// Matches reports whether the pattern covers a detector's finding.
func (a AcceptedPattern) Matches(detector, path, symbol string) bool {
	return (a.Detector == "" || a.Detector == detector) && (a.Path == "" || Match(a.Path, path)) && (a.Symbol == "" || Match(a.Symbol, symbol))
}

func (j Judgement) validate() error {
	for _, d := range j.Disable {
		if !slices.Contains(judgeDetectors, d) {
			return fmt.Errorf("judgement: unknown detector %q (have %v)", d, judgeDetectors)
		}
	}
	for _, a := range j.Accept {
		if a.Detector != "" && !slices.Contains(judgeDetectors, a.Detector) {
			return fmt.Errorf("judgement: unknown detector %q in accept (have %v)", a.Detector, judgeDetectors)
		}
		if a.Path == "" && a.Symbol == "" {
			return fmt.Errorf("judgement: accept needs a path or a symbol (to turn a detector off, disable it)")
		}
		if a.Reason == "" {
			return fmt.Errorf("judgement: accept %s%s needs a reason", a.Path, a.Symbol)
		}
		for _, g := range []string{a.Path, a.Symbol} {
			if _, err := compile(g); err != nil {
				return fmt.Errorf("judgement: bad glob %q: %w", g, err)
			}
		}
	}
	for _, t := range []int{j.ThinWrapper.MaxStatements, j.UnrelatedTuple.MinResults, j.LiteralCheckLoop.MinChecks, j.MovedCode.MinTokens} {
		if t < 0 {
			return fmt.Errorf("judgement: a threshold must not be negative")
		}
	}
	if s := j.MovedCode.Similarity; s < 0 || s > 1 {
		return fmt.Errorf("judgement: movedCode.similarity must be between 0 and 1")
	}
	return nil
}
