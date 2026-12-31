// Package config holds the versioned evaluation configuration: exclusions,
// analyzer thresholds, directional scoring thresholds, architecture rules and
// the level of every named check.
//
// The effective configuration is the built-in defaults with up to two files
// laid over them: the evaluated repository's .codeeval.json, read through Git
// from the revision under evaluation (a change's base, never its target), and
// a file passed with --config. Each is decoded over the one below exactly as
// a single file is decoded over the defaults (see Build).
package config

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
)

// Version of the configuration format.
const Version = 1

// ScoringVersion identifies the scoring rules; bump when thresholds or rule
// semantics change so reports stay comparable.
const ScoringVersion = "scoring/v1"

// Config is the evaluation configuration.
type Config struct {
	ConfigVersion int `json:"configVersion"`
	// Exclude globs (repository-relative, ** supported) classify files as
	// "excluded"; they are counted but not analysed.
	Exclude      []string     `json:"exclude"`
	Duplication  Duplication  `json:"duplication"`
	Complexity   Complexity   `json:"complexity"`
	Architecture Architecture `json:"architecture"`
	Scope        Scope        `json:"scope"`
	// Defects configures `codeeval defects` (internal/rules). Omitted when
	// empty so existing configuration hashes are unchanged.
	Defects Defects `json:"defects,omitzero"`
	// Judgement configures the "Requires judgement" section of a check
	// (internal/judgement). Omitted when empty, as Defects is.
	Judgement Judgement `json:"judgement,omitzero"`
	// ConfigKeys names the files that declare every configuration key the
	// code may read (rule config/undeclared-key). Omitted when empty.
	ConfigKeys ConfigKeys `json:"configKeys,omitzero"`
	// Tally turns on recording what checks raise and votes on them
	// (codeeval vote, analyze --tally). Off by default; omitted when off,
	// so configuration hashes without it are unchanged.
	Tally Tally `json:"tally,omitzero"`
	// Rules sets the level of named checks: defect rules and their
	// categories, judgement/<detector> and debt/<component> (see Level).
	// Omitted when empty, so existing configuration hashes are unchanged.
	Rules map[string]string `json:"rules,omitempty"`
	// Limits bound the change analyze takes on. Omitted when empty, as
	// Defects is.
	Limits Limits `json:"limits,omitzero"`

	files   []Origin // the files laid over the defaults, bottom first
	entries []entry  // the levels they set
}

// RepoFile is the configuration file read from the evaluated repository's
// root, at the revision under evaluation.
const RepoFile = ".codeeval.json"

// MaxRepoFileBytes bounds RepoFile: a larger one is refused, not truncated.
const MaxRepoFileBytes = 64 << 10

// Sources of a configuration file.
const (
	SourceRepository = "repository" // RepoFile, read through Git from a revision
	SourceFile       = "file"       // --config (or CODEEVAL_CONFIG in the hooks)
)

// Origin says where a configuration file came from.
type Origin struct {
	Source string `json:"source"` // repository | file
	Path   string `json:"path"`
	// Commit and Blob identify a repository file: the revision it was read
	// from and its Git blob id.
	Commit string `json:"commit,omitempty"`
	Blob   string `json:"blob,omitempty"`
}

func (o Origin) String() string {
	if o.Source == SourceRepository && o.Commit != "" {
		return fmt.Sprintf("repository config %s at %.12s", o.Path, o.Commit)
	}
	if o.Source == SourceRepository {
		return "repository config " + o.Path
	}
	return "config " + o.Path
}

// Layer is one configuration file's content and where it came from.
type Layer struct {
	Origin Origin
	Data   []byte
}

// Files returns the configuration files laid over the defaults, bottom
// first (none: the built-in defaults alone).
func (c *Config) Files() []Origin { return c.files }

// Tally says whether the tally is kept: with it off, analyze --tally and
// codeeval vote write nothing.
type Tally struct {
	Enabled bool `json:"enabled,omitempty"`
}

// ConfigKeys lists declaration files: repository-relative dotenv files
// (KEY=value lines, as in .env.example) that the project keeps complete.
type ConfigKeys struct {
	Declarations []string `json:"declarations,omitempty"`
}

func (k ConfigKeys) validate() error {
	for _, p := range k.Declarations {
		if p == "" || path.IsAbs(p) || path.Clean(p) == ".." || strings.HasPrefix(path.Clean(p), "../") {
			return fmt.Errorf("configKeys: declaration %q must be a path inside the repository", p)
		}
	}
	return nil
}

// Defects configures the defect rules.
type Defects struct {
	// Disable rule IDs or category prefixes (e.g. "dead-code/unused-export").
	Disable []string `json:"disable,omitempty"`
	// MixedCondition sets readability/mixed-condition's limits. Omitted
	// when unset, so configuration hashes without it are unchanged.
	MixedCondition MixedCondition `json:"mixedCondition,omitzero"`
	// NestedTernary sets readability/nested-ternary's options. Omitted when
	// unset, as MixedCondition is.
	NestedTernary NestedTernary `json:"nestedTernary,omitzero"`
}

// NestedTernary: what readability/nested-ternary lets pass.
type NestedTernary struct {
	// MaxChain is the longest chain of ternaries nested only in false
	// branches (a ? x : b ? y : z, which reads as else-if) that passes.
	// 0 or left out: the default.
	MaxChain int `json:"maxChain,omitempty"`
}

// Chain is MaxChain or its default: a two-way else-if passes.
func (n NestedTernary) Chain() int { return cmp.Or(n.MaxChain, 2) }

func (n NestedTernary) validate() error {
	if n.MaxChain < 0 {
		return fmt.Errorf("defects.nestedTernary.maxChain must be 1 or more (0 or left out: the default)")
	}
	return nil
}

// MixedCondition: how far && and || may alternate in one condition before
// readability/mixed-condition reports it. A limit left out (or 0) is its
// default.
type MixedCondition struct {
	// MaxDepth is the most alternating levels: 1 is a flat run, 2 one level
	// of groups of the other operator inside it.
	MaxDepth int `json:"maxDepth,omitempty"`
	// MaxNested is the most groups of the other operator, at any level.
	MaxNested int `json:"maxNested,omitempty"`
}

// Depth is MaxDepth or its default.
func (m MixedCondition) Depth() int { return cmp.Or(m.MaxDepth, 2) }

// Nested is MaxNested or its default.
func (m MixedCondition) Nested() int { return cmp.Or(m.MaxNested, 2) }

func (m MixedCondition) validate() error {
	if m.MaxDepth < 0 || m.MaxNested < 0 || m.MaxDepth == 1 {
		return fmt.Errorf("defects.mixedCondition: maxDepth must be 2 or more and maxNested 0 or more (0 or left out: the default)")
	}
	return nil
}

// Limits is the largest change analyze takes on, in files it can analyse and
// that are in scope; it skips a larger one, and says so. 0 or left out: the
// default.
type Limits struct {
	MaxFiles int `json:"maxFiles,omitempty"` // changed source files
	MaxLines int `json:"maxLines,omitempty"` // lines added and deleted in them
}

// Files is MaxFiles or its default.
func (l Limits) Files() int { return cmp.Or(l.MaxFiles, 2000) }

// Lines is MaxLines or its default.
func (l Limits) Lines() int { return cmp.Or(l.MaxLines, 200_000) }

func (l Limits) validate() error {
	if l.MaxFiles < 0 || l.MaxLines < 0 {
		return fmt.Errorf("limits: maxFiles and maxLines must be 1 or more (0 or left out: the default)")
	}
	return nil
}

// Duplication thresholds.
type Duplication struct {
	MinTokens     int     `json:"minTokens"`     // smallest callable considered for clones
	NearThreshold float64 `json:"nearThreshold"` // MinHash similarity for near-structural candidates
	IncludeTests  bool    `json:"includeTests"`  // analyse test files as clone sources
	// DegradeAt and SignificantDegradeAt were scoring/v1's; they are
	// accepted and ignored, and kept in the defaults so that every
	// configuration hash stays as it was.
	DegradeAt            int `json:"degradeAt"`
	SignificantDegradeAt int `json:"significantDegradeAt"`
}

// Complexity thresholds.
type Complexity struct {
	// HotspotCognitive: a callable whose cognitive complexity is above this
	// is a hotspot, and owes the excess as debt.
	HotspotCognitive int `json:"hotspotCognitive"`
	// MaxParameters and MaxLines: a callable with more parameters (the
	// receiver not counted) owes the square of the excess as parameter debt;
	// one with more lines owes the excess as length debt.
	MaxParameters int `json:"maxParameters"`
	MaxLines      int `json:"maxLines"`
	// BlockNewAbove: under fail-on structure, a new callable fails the
	// check above this cognitive complexity. 0 (the default, left out of
	// the hash) is twice HotspotCognitive.
	BlockNewAbove int `json:"blockNewAbove,omitempty"`
	// BlockGrowth: under fail-on structure, an existing callable that was
	// already a hotspot fails the check when its cognitive complexity grew
	// by at least this much (one that crosses the threshold fails whatever
	// its growth). 0 (the default, left out of the hash) is 3.
	BlockGrowth int `json:"blockGrowth,omitempty"`
	// DegradeAt and SignificantDegradeAt were scoring/v1's; accepted and
	// ignored, kept in the defaults so that every configuration hash stays.
	DegradeAt            int `json:"degradeAt"`
	SignificantDegradeAt int `json:"significantDegradeAt"`
}

// validate checks the structure thresholds. blockNewAbove below the hotspot
// threshold is refused rather than half-applied: fail-on structure judges
// new callables from their complexity debt, which starts above the hotspot
// threshold. A blockGrowth larger than any growth only means (a) fires on
// crossing the threshold alone.
func (c Complexity) validate() error {
	if c.BlockNewAbove < 0 {
		return fmt.Errorf("complexity.blockNewAbove must not be negative")
	}
	if c.BlockNewAbove != 0 && c.BlockNewAbove < c.HotspotCognitive {
		return fmt.Errorf("complexity.blockNewAbove %d is below complexity.hotspotCognitive %d: new code is judged above the hotspot threshold, so set it to %d or more (or leave it out: twice the threshold)", c.BlockNewAbove, c.HotspotCognitive, c.HotspotCognitive)
	}
	if c.BlockGrowth < 0 {
		return fmt.Errorf("complexity.blockGrowth must not be negative")
	}
	return nil
}

// Growth is how much an existing hotspot's cognitive complexity must grow
// for fail-on structure to fail it: BlockGrowth, else 3. A one- or two-point
// addition to a function that is already large is guidance, not a failure.
func (c Complexity) Growth() int {
	if c.BlockGrowth > 0 {
		return c.BlockGrowth
	}
	return 3
}

// NewAbove is the cognitive complexity above which fail-on structure fails
// a new callable: BlockNewAbove, else twice the hotspot threshold.
func (c Complexity) NewAbove() int {
	if c.BlockNewAbove > 0 {
		return c.BlockNewAbove
	}
	return 2 * c.HotspotCognitive
}

// Architecture rules.
type Architecture struct {
	Rules []Rule `json:"rules"`
}

// Rule restricts dependencies of units matching From. With To, it forbids
// dependencies on units matching To (enforced by v1, v2 and `codeeval
// defects`). With Only, units matching From may depend only on units matching
// one of the Only globs or From itself (an allow-list, enforced by `codeeval
// defects` only).
type Rule struct {
	Name string   `json:"name"`
	From string   `json:"from"`
	To   string   `json:"to"`
	Only []string `json:"only,omitempty"`
}

// Scope holds scoring/v1's unrelated-churn threshold, which is accepted and
// ignored (judgement/unrelated-churn asks about any such churn), and kept in
// the defaults so that every configuration hash stays as it was.
type Scope struct {
	FormattingOnlyChurnAt int `json:"formattingOnlyChurnAt"`
}

// Default returns the default configuration.
func Default() *Config {
	return &Config{
		ConfigVersion: Version,
		Exclude:       []string{},
		Duplication:   Duplication{MinTokens: 40, NearThreshold: 0.85, DegradeAt: 1, SignificantDegradeAt: 3},
		Complexity:    Complexity{HotspotCognitive: 15, MaxParameters: 4, MaxLines: 80, DegradeAt: 3, SignificantDegradeAt: 15},
		Architecture:  Architecture{Rules: []Rule{}},
		Scope:         Scope{FormattingOnlyChurnAt: 3},
	}
}

// Load reads a config file over the defaults.
func Load(path string) (*Config, error) {
	if path == "" {
		return Default(), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Build(Layer{Origin: Origin{Source: SourceFile, Path: path}, Data: data})
}

// Build lays configuration files over the defaults, each over the one
// before, as one file is decoded over the defaults: a value a file sets
// replaces the one below it, objects merge key by key (the rules map too),
// and lists (exclude, architecture rules, disable lists, accept, configKeys
// declarations) replace the list below whole. Each file is validated on its
// own first, so an error names the file. The names in rules are checked
// against the known checks by Validate.
func Build(layers ...Layer) (*Config, error) {
	c := Default()
	for i, l := range layers {
		alone := Default()
		if err := decode(l.Data, alone); err != nil {
			return nil, fmt.Errorf("%s: %w", l.Origin, err)
		}
		if err := nullLevels(l.Data); err != nil {
			return nil, fmt.Errorf("%s: %w", l.Origin, err)
		}
		if err := decode(l.Data, c); err != nil {
			return nil, fmt.Errorf("%s: %w", l.Origin, err)
		}
		c.files = append(c.files, l.Origin)
		if err := c.addSettings(alone, i); err != nil {
			return nil, fmt.Errorf("%s: %w", l.Origin, err)
		}
	}
	return c, nil
}

// decode reads one file over c, strictly, and validates what it holds.
func decode(data []byte, c *Config) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		if strings.Contains(err.Error(), `"hotspotCyclomatic"`) || strings.Contains(err.Error(), `"hotspotNesting"`) {
			err = fmt.Errorf("%w (complexity is now cognitive complexity: use complexity.hotspotCognitive)", err)
		}
		return err
	}
	// More is false on a stray "}" or "]", so read on: only the end may follow.
	var rest json.RawMessage
	if err := dec.Decode(&rest); err != io.EOF {
		return fmt.Errorf("more than one JSON value, or content after it")
	}
	if c.ConfigVersion != Version {
		return fmt.Errorf("configVersion %d unsupported (want %d)", c.ConfigVersion, Version)
	}
	for _, r := range c.Architecture.Rules {
		if r.From == "" || (r.To == "" && len(r.Only) == 0) {
			return fmt.Errorf("architecture rule %q needs from and either to or only", r.Name)
		}
	}
	if err := errors.Join(c.Complexity.validate(), c.Judgement.validate(), c.ConfigKeys.validate(), c.Defects.MixedCondition.validate(), c.Defects.NestedTernary.validate(), c.Limits.validate()); err != nil {
		return err
	}
	for _, g := range append(append([]string{}, c.Exclude...), ruleGlobs(c)...) {
		if _, err := compile(g); err != nil {
			return fmt.Errorf("bad glob %q: %w", g, err)
		}
	}
	return nil
}

// nullLevels refuses null for the settings that carry levels: decoding
// null clears the merged field, but would leave the levels the files below
// set in force, so the fields, the levels and the hash would disagree.
func nullLevels(data []byte) error {
	var probe struct {
		Rules     json.RawMessage                   `json:"rules"`
		Defects   struct{ Disable json.RawMessage } `json:"defects"`
		Judgement struct{ Disable json.RawMessage } `json:"judgement"`
	}
	if json.Unmarshal(data, &probe) != nil {
		return nil // the strict decode has reported it
	}
	for name, v := range map[string]json.RawMessage{"rules": probe.Rules, "defects.disable": probe.Defects.Disable, "judgement.disable": probe.Judgement.Disable} {
		if string(v) == "null" {
			return fmt.Errorf("%s is null: give a value, or leave it out", name)
		}
	}
	return nil
}

func ruleGlobs(c *Config) []string {
	var out []string
	for _, r := range c.Architecture.Rules {
		out = append(out, r.From, r.To)
		out = append(out, r.Only...)
	}
	return out
}

// Hash returns a stable hash of the effective configuration. When files
// laid over each other give checks levels that the merged fields alone do
// not say (a name one file disables and another sets), the levels are
// hashed too, so two configurations that judge differently never share a
// hash; every other configuration, the defaults and any single file among
// them, hashes as it always has.
func (c *Config) Hash() string {
	var v any = c
	if lv := c.layeredLevels(); lv != nil {
		v = struct {
			*Config
			Levels map[string]Level `json:"levels"`
		}{c, lv}
	}
	data, _ := json.Marshal(v)
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:8])
}

var globCache sync.Map // glob -> *regexp.Regexp

func compile(glob string) (*regexp.Regexp, error) {
	if re, ok := globCache.Load(glob); ok {
		return re.(*regexp.Regexp), nil
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err == nil {
		globCache.Store(glob, re)
	}
	return re, err
}

// Match reports whether a repository-relative path matches a glob.
func Match(glob, p string) bool {
	// "dir/**" also matches "dir" itself (graph units are directories).
	if strings.HasSuffix(glob, "/**") && p == strings.TrimSuffix(glob, "/**") {
		return true
	}
	re, err := compile(glob)
	return err == nil && re.MatchString(p)
}
