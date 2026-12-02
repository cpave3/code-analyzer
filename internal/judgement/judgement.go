// Package judgement finds code in a change whose shape is objective but whose
// worth takes judgement: refactors that may only lower a score, an edit that
// left copies of the same code behind, new code nothing that existed refers
// to. Its findings are questions for whoever made the change. They never fail
// a check and carry no debt.
//
// Every detector looks only at what a change introduced: callables that are
// new in the target, the changed callables that call them, and (for
// divergent clones) changed callables that had copies in the base. A callable
// that was renamed (Input.Renamed, its old name gone) is not new.
//
// Detectors read Tree-sitter syntax trees through a grammar (grammar.go), so a
// language is supported once it has one. Nothing is type-checked: calls are
// matched by name.
package judgement

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
	"github.com/cameron/code-evaluator/internal/languages"
	"github.com/cameron/code-evaluator/internal/model"
	"github.com/cameron/code-evaluator/internal/rules"
)

// Version identifies the detectors' semantics.
const Version = "judgement/v1"

// The questions each detector asks, in the order items are listed.
var questions = map[string]string{
	config.JudgeMovedCode:   "Did the extraction reduce complexity, or just relocate it?",
	config.JudgeLiteralLoop: "Is the table clearer than the branches it replaced?",
	config.JudgeTuple:       "Should these be two functions, or stay inline?",
	config.JudgeThinWrapper: "Did this name add meaning, or only move a line?",
	config.JudgeDivergent:   "Does this change apply to the copies too?",
	config.JudgeIsland:      "Nothing that existed before this change refers to these: where is it wired in?",
	config.JudgeConstArg:    "Every caller passes the same value: is the parameter needed?",
	config.JudgeUnusedOpt:   "No caller passes this option: is it needed yet?",
	config.JudgeUnusedParam: "The body never reads this parameter: drop it?",
	config.JudgeSingleImpl:  "Only one type implements this: is the abstraction needed yet?",
	config.JudgeFlatSplit:   chunking,
	config.JudgeLeftUnused:  "The change stopped using this: delete it, or say why it stays?",
	config.JudgeChurn:       "Is this part of the change? If not, leave it to a change of its own, so this one reads as what it does.",
}

var order = []string{config.JudgeMovedCode, config.JudgeFlatSplit, config.JudgeLiteralLoop, config.JudgeTuple, config.JudgeThinWrapper, config.JudgeDivergent, config.JudgeIsland,
	config.JudgeUnusedParam, config.JudgeConstArg, config.JudgeUnusedOpt, config.JudgeSingleImpl, config.JudgeChurn, config.JudgeLeftUnused}

// Signal is one detector's observation about an item.
type Signal struct {
	Detector string `json:"detector"`
	Detail   string `json:"detail"`
	Question string `json:"question"`
	// Related is the other code the signal names (a clone's copies, an
	// island's other members).
	Related []Place `json:"related,omitempty"`
	// Caveat is what the observation cannot see.
	Caveat string `json:"caveat,omitempty"`
}

// Place is a symbol's location in the target.
type Place struct {
	File      string `json:"file"`
	Symbol    string `json:"symbol"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
}

// Item is one piece of code to decide on.
type Item struct {
	// ID is stable while the same detectors report the same code, so a hook
	// can ask about an item once.
	ID        string   `json:"id"`
	File      string   `json:"file"`
	Symbol    string   `json:"symbol"`
	Language  string   `json:"language"`
	StartLine int      `json:"startLine"`
	EndLine   int      `json:"endLine"`
	Signals   []Signal `json:"signals"`
}

// Accepted is a signal the project decided to keep.
type Accepted struct {
	Detector string `json:"detector"`
	File     string `json:"file"`
	Symbol   string `json:"symbol"`
	By       string `json:"by"` // config | comment
	Reason   string `json:"reason"`
}

// Support says where a detector works.
type Support struct {
	Detector  string   `json:"detector"`
	Languages []string `json:"languages"`
	Disabled  bool     `json:"disabled,omitempty"`
}

// Move is code that left a callable for a new one, nearly unchanged.
type Move struct {
	Helper *model.Symbol `json:"-"` // the new callable
	From   *model.Symbol `json:"-"` // the callable it left, in the target
	Origin *model.Symbol `json:"-"` // and in the base
	Depth  int           `json:"-"` // nesting at the call; 0 when the call is indirect
}

// Divergence is a base clone group that a change split by editing one of its
// members.
type Divergence struct {
	Edited  *model.Symbol   // in the base
	Members []*model.Symbol // the base group, Edited included
	// Alone: the change touched no other member and no code joined the group,
	// so all the debt the group lost is the divergence's.
	Alone bool
}

// Section is the "Requires judgement" part of a check.
type Section struct {
	Version  string       `json:"version"`
	Items    []Item       `json:"items"`
	Accepted []Accepted   `json:"accepted,omitempty"`
	Support  []Support    `json:"detectors"`
	Moves    []Move       `json:"-"`
	Diverged []Divergence `json:"-"`
}

// Input is a change to look at.
type Input struct {
	Base, Target *index.Snapshot
	Change       *change.Set
	Config       *config.Config
	// Renamed maps a target callable's key to the base callable it descends
	// from.
	Renamed map[string]*model.Symbol
	InScope func(path string) bool
}

// nameBased are the detectors that read names, references and the
// dependency graph rather than syntax, and the adapter capability each
// needs: they cover every language whose adapter has it.
var nameBased = map[string]lang.Capability{config.JudgeChurn: lang.CapDependencies, config.JudgeLeftUnused: lang.CapReferences}

// supported are the languages a detector covers.
func supported(detector string) []string {
	capability, ok := nameBased[detector]
	if !ok {
		return slices.Sorted(maps.Keys(grammars))
	}
	var out []string
	for _, a := range languages.Default().Adapters() {
		if _, has := a.Capabilities()[capability]; has {
			out = append(out, a.ID())
		}
	}
	slices.Sort(out)
	return out
}

// Run looks for code that requires judgement.
func Run(in Input) *Section {
	r := load(in)
	defer r.close()
	s := &Section{Version: Version, Items: []Item{}}
	cfg := in.Config.Judgement
	for _, d := range order {
		off := in.Config.JudgementOff(d)
		s.Support = append(s.Support, Support{Detector: d, Languages: supported(d), Disabled: off})
		if off {
			continue
		}
		for _, f := range detectors[d](r, cfg) {
			s.add(r, d, f, cfg.Accept)
		}
	}
	for i := range s.Items {
		s.Items[i].ID = id(s.Items[i])
	}
	slices.SortStableFunc(s.Items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.File, b.File), cmp.Compare(a.StartLine, b.StartLine))
	})
	return s
}

// found is a detector's observation: the callable, the lines in it (0 = all
// of it) and what was seen.
type found struct {
	c         *callable
	line, end int
	detail    string
	moves     []Move
	// question replaces the detector's question; related is the code it names.
	question string
	related  []Place
	caveat   string
	diverged *Divergence
	// members are the other callables of one decision (an island): a comment
	// on, or an accepted pattern for, any of them keeps it.
	members []*callable
	// scope are other files that put the item in a --path scope: a flat
	// split is asked about where its pieces are as well as its callable.
	scope []string
}

var detectors = map[string]func(*run, config.Judgement) []found{
	config.JudgeThinWrapper: thinWrappers,
	config.JudgeTuple:       unrelatedTuples,
	config.JudgeLiteralLoop: literalCheckLoops,
	config.JudgeMovedCode:   movedCode,
	config.JudgeDivergent:   divergentClones,
	config.JudgeIsland:      changeIslands,
	config.JudgeConstArg:    constantArguments,
	config.JudgeUnusedOpt:   unusedOptions,
	config.JudgeUnusedParam: unusedParameters,
	config.JudgeSingleImpl:  singleImplementations,
	config.JudgeFlatSplit:   flatSplits,
	config.JudgeChurn:       unrelatedChurn,
	config.JudgeLeftUnused:  leftUnused,
}

func (s *Section) add(r *run, detector string, f found, accept []config.AcceptedPattern) {
	sym := f.c.sym
	if r.in.InScope != nil && !r.in.InScope(sym.File) && !slices.ContainsFunc(f.scope, r.in.InScope) {
		return
	}
	s.Moves = append(s.Moves, f.moves...) // accepted code is still relocated code
	if f.diverged != nil {
		s.Diverged = append(s.Diverged, *f.diverged) // and accepted copies still diverged
	}
	line := cmp.Or(f.line, sym.StartLine)
	if by, reason, ok := accepted(f, detector, line, accept); ok {
		s.Accepted = append(s.Accepted, Accepted{detector, sym.File, sym.DisplayName(), by, reason})
		return
	}
	sig := Signal{Detector: detector, Detail: f.detail, Question: cmp.Or(f.question, questions[detector]), Related: f.related, Caveat: f.caveat}
	for i, it := range s.Items {
		// One decision per new callable, whatever was seen in it. A finding
		// inside a callable is about those lines.
		if f.line == 0 && it.File == sym.File && it.Symbol == sym.DisplayName() && it.StartLine == sym.StartLine {
			s.Items[i].Signals = append(s.Items[i].Signals, sig)
			return
		}
	}
	s.Items = append(s.Items, Item{File: sym.File, Symbol: sym.DisplayName(), Language: f.c.file.g.id,
		StartLine: line, EndLine: cmp.Or(f.end, sym.EndLine), Signals: []Signal{sig}})
}

func accepted(f found, detector string, line int, accept []config.AcceptedPattern) (by, reason string, ok bool) {
	all := append([]*callable{f.c}, f.members...)
	for i, c := range all {
		at := c.sym.StartLine
		if i == 0 {
			at = line
		}
		if reason, ok := rules.Suppression(c.file.src, at, "judgement/"+detector); ok {
			return "comment", reason, true
		}
	}
	for _, a := range accept {
		if slices.ContainsFunc(all, func(c *callable) bool { return a.Matches(detector, c.sym.File, c.sym.DisplayName()) }) {
			return "config", a.Reason, true
		}
	}
	return "", "", false
}

func rank(it Item) int { return slices.Index(order, it.Signals[0].Detector) }

func id(it Item) string {
	parts := []string{it.File, it.Symbol}
	for _, s := range it.Signals {
		parts = append(parts, s.Detector)
		if s.Detector == config.JudgeLiteralLoop {
			parts = append(parts, s.Detail) // a callable may hold several loops
		}
	}
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "j-" + hex.EncodeToString(h[:4])
}
