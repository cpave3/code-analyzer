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
	JudgeDivergent   = "divergent-clone"
	JudgeIsland      = "change-island"
	JudgeConstArg    = "constant-argument"
	JudgeUnusedOpt   = "unused-option"
	JudgeUnusedParam = "unused-parameter"
	JudgeSingleImpl  = "single-implementation"
	JudgeFlatSplit   = "flat-split"
	JudgeChurn       = "unrelated-churn"
	JudgeLeftUnused  = "left-unused"
)

var judgeDetectors = []string{JudgeThinWrapper, JudgeTuple, JudgeLiteralLoop, JudgeMovedCode, JudgeDivergent, JudgeIsland, JudgeConstArg, JudgeUnusedOpt, JudgeUnusedParam, JudgeSingleImpl, JudgeFlatSplit, JudgeChurn, JudgeLeftUnused}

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

// ThinWrapper: the most statements and tokens a thin wrapper's body has.
type ThinWrapper struct {
	MaxStatements int `json:"maxStatements,omitempty"`
	MaxTokens     int `json:"maxTokens,omitempty"`
}

// Tiny reports whether a body is small enough.
func (t ThinWrapper) Tiny(statements, tokens int) bool {
	return statements <= t.Statements() && tokens <= t.Tokens()
}

// Statements is MaxStatements or its default.
func (t ThinWrapper) Statements() int { return cmp.Or(t.MaxStatements, 2) }

// Tokens is MaxTokens or its default.
func (t ThinWrapper) Tokens() int { return cmp.Or(t.MaxTokens, 50) }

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

// Threshold is Similarity or its default.
func (m MovedCode) Threshold() float64 { return cmp.Or(m.Similarity, 0.8) }

// Smallest is MinTokens or its default.
func (m MovedCode) Smallest() int { return cmp.Or(m.MinTokens, 20) }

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
	anyDetector := a.Detector == "" || a.Detector == detector
	return anyDetector && globOrEmpty(a.Path, path) && globOrEmpty(a.Symbol, symbol)
}

// globOrEmpty: an empty pattern matches everything.
func globOrEmpty(pattern, value string) bool { return pattern == "" || Match(pattern, value) }

func (j Judgement) validate() error {
	for _, d := range j.Disable {
		if !slices.Contains(judgeDetectors, d) {
			return fmt.Errorf("judgement: unknown detector %q (have %v)", d, judgeDetectors)
		}
	}
	for _, a := range j.Accept {
		if err := a.validate(); err != nil {
			return fmt.Errorf("judgement: accept %s %s: %w", a.Path, a.Symbol, err)
		}
	}
	if slices.Min([]int{j.ThinWrapper.MaxStatements, j.ThinWrapper.MaxTokens, j.UnrelatedTuple.MinResults, j.LiteralCheckLoop.MinChecks, j.MovedCode.MinTokens}) < 0 {
		return fmt.Errorf("judgement: a threshold must not be negative")
	}
	if s := j.MovedCode.Similarity; s < 0 || s > 1 {
		return fmt.Errorf("judgement: movedCode.similarity must be between 0 and 1")
	}
	return nil
}

func (a AcceptedPattern) validate() error {
	if a.Detector != "" && !slices.Contains(judgeDetectors, a.Detector) {
		return fmt.Errorf("unknown detector %q (have %v)", a.Detector, judgeDetectors)
	}
	if a.Path == "" && a.Symbol == "" {
		return fmt.Errorf("needs a path or a symbol (to turn a detector off, disable it)")
	}
	if a.Reason == "" {
		return fmt.Errorf("needs a reason")
	}
	for _, g := range []string{a.Path, a.Symbol} {
		if _, err := compile(g); err != nil {
			return fmt.Errorf("bad glob %q: %w", g, err)
		}
	}
	return nil
}
