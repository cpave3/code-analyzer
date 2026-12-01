package config

import (
	"fmt"
	"strings"
	"testing"
)

// defaultHash is the hash of the built-in defaults. Reports made without a
// configuration file carry it; it must not change.
const defaultHash = "a656fa0ae8e4c954"

var repo = Origin{Source: SourceRepository, Path: RepoFile, Commit: "0123456789abcdef", Blob: "fedcba9876543210"}

func layer(o Origin, body string) Layer { return Layer{Origin: o, Data: []byte(body)} }

func file(path string) Origin { return Origin{Source: SourceFile, Path: path} }

var testChecks = Checks([]Check{
	{"dead-code/unused-import", Gate}, {"dead-code/unused-export", Advisory},
	{"lost-errors/log-and-continue", Advisory}, {"comments/change-narration", Advisory},
})

func TestDefaultsAreUnchanged(t *testing.T) {
	c, err := Build()
	if err != nil || c.Hash() != defaultHash || Default().Hash() != defaultHash {
		t.Fatalf("hash %s (built %s), want %s: %v", Default().Hash(), c.Hash(), defaultHash, err)
	}
	if len(c.Files()) != 0 || c.Level("dead-code/unused-import", Gate) != Gate {
		t.Errorf("defaults: files %v", c.Files())
	}
	// Empty settings are not hashed either.
	if e, _ := Build(layer(repo, `{"configVersion": 1, "rules": {}}`)); e.Hash() != defaultHash {
		t.Errorf("an empty rules map is hashed: %s", e.Hash())
	}
}

func TestLevelsByNameAndCategory(t *testing.T) {
	c, err := Build(layer(repo, `{"configVersion": 1,
		"rules": {"lost-errors/log-and-continue": "gate", "dead-code": "advisory", "dead-code/unused-export": "off",
			"judgement/thin-wrapper": "off", "debt/length": "off", "comments": "off"},
		"defects": {"disable": ["comments/change-narration"]},
		"judgement": {"disable": ["moved-code"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Level{
		"lost-errors/log-and-continue": Gate,     // promoted
		"dead-code/unused-import":      Advisory, // demoted by its category
		"dead-code/unused-export":      Off,      // the name wins over its category
		"comments/change-narration":    Off,      // rules and defects.disable agree
		"comments/restates-code":       Off,      // category
		"judgement/thin-wrapper":       Off,
		"judgement/moved-code":         Off,     // judgement.disable
		"judgement/unrelated-tuple":    "unset", // nothing addresses it
		"debt/length":                  Off,
		"debt/complexity":              "unset",
	} {
		if got := c.Level(name, "unset"); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if !c.DebtOff(DebtLength) || c.DebtOff(DebtComplexity) || !c.JudgementOff(JudgeThinWrapper) || c.JudgementOff(JudgeTuple) {
		t.Error("DebtOff/JudgementOff")
	}
	if err := c.Validate(testChecks); err != nil {
		t.Error(err)
	}
}

func TestLevelsAreChecked(t *testing.T) {
	for body, want := range map[string]string{
		`{"rules": {"judgement/thin-wrapper": "gate"}}`:                               `"judgement/thin-wrapper" cannot be "gate" (use "off", "advisory")`,
		`{"rules": {"judgement": "gate"}}`:                                            `cannot be "gate"`,
		`{"rules": {"debt/complexity": "advisory"}}`:                                  `use "off", "on"`,
		`{"rules": {"dead-code/unused-import": "on"}}`:                                `use "off", "advisory", "gate"`,
		`{"rules": {"dead-code/unused-import": "error"}}`:                             `cannot be "error"`,
		`{"rules": {"dead-code/unused-import": 2}}`:                                   `cannot unmarshal number`,
		`{"rules": {"lost-errors": "gate"}, "defects": {"disable": ["lost-errors"]}}`: "lost-errors is off in defects.disable but gate in rules",
		`{"configVersion": 1} {"configVersion": 1}`:                                   "more than one JSON value",
		`{"rules": {"lost-errors/empty-handler": "gate"}}}`:                           "content after it",
		`{"configVersion": 1}]`:                                                       "content after it",
		`{"configVersion": 1} x`:                                                      "content after it",
		`{"defects": {"disable": null}}`:                                              "defects.disable is null",
		`{"judgement": {"disable": null}}`:                                            "judgement.disable is null",
		`{"rules": null}`:                                                             "rules is null",
		`{"configVersion": 1, "rules": {"x": "off"},}`:                                "invalid character",
	} {
		_, err := Build(layer(repo, body))
		if err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "repository config .codeeval.json at 0123456789ab: ") {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

func TestUnknownNamesNameTheNearest(t *testing.T) {
	for body, want := range map[string]string{
		`{"rules": {"dead-code/unused-imports": "off"}}`: `rules: unknown check "dead-code/unused-imports"; nearest: "dead-code/unused-import", "dead-code/unused-export"`,
		`{"rules": {"judgment/thin-wrapper": "off"}}`:    `nearest: "judgement/thin-wrapper"`,
		`{"defects": {"disable": ["dead-cod"]}}`:         `defects.disable: unknown check "dead-cod"; nearest: "dead-code"`,
		`{"rules": {"debt/complexity/x": "off"}}`:        `nearest: "debt/complexity"`,
		`{"rules": {"comments/change-narratio": "off"}}`: `nearest: "comments/change-narration"`,
	} {
		c, err := Build(layer(repo, body))
		if err == nil {
			err = c.Validate(testChecks)
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.HasPrefix(err.Error(), "repository config .codeeval.json at 0123456789ab: ") {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

func TestFileLaidOverTheRepositoryConfig(t *testing.T) {
	c, err := Build(
		layer(repo, `{"configVersion": 1, "exclude": ["gen/**"], "complexity": {"hotspotCognitive": 20},
			"rules": {"dead-code/unused-export": "gate", "lost-errors/log-and-continue": "gate", "dead-code/unused-import": "off"},
			"defects": {"disable": ["comments"]}, "judgement": {"disable": ["thin-wrapper"], "movedCode": {"similarity": 0.9}}}`),
		layer(file("/etc/codeeval.json"), `{"exclude": ["vendor2/**"], "complexity": {"maxLines": 100},
			"rules": {"dead-code": "off", "lost-errors/log-and-continue": "advisory"},
			"defects": {"disable": []}, "judgement": {"movedCode": {"minTokens": 30}}}`))
	if err != nil {
		t.Fatal(err)
	}
	// Values merge field by field; lists replace.
	if c.Complexity.HotspotCognitive != 20 || c.Complexity.MaxLines != 100 || strings.Join(c.Exclude, ",") != "vendor2/**" ||
		c.Judgement.MovedCode.Similarity != 0.9 || c.Judgement.MovedCode.MinTokens != 30 {
		t.Errorf("merged: %+v %+v %v", c.Complexity, c.Judgement.MovedCode, c.Exclude)
	}
	for name, want := range map[string]struct {
		lvl Level
		src string
	}{
		"dead-code/unused-export":      {Gate, SourceRepository}, // the repository names it; the file only its category
		"dead-code/unused-variable":    {Off, SourceFile},        // the file's category setting
		"dead-code/unused-import":      {Off, SourceRepository},  // named in the repository file
		"lost-errors/log-and-continue": {Advisory, SourceFile},   // the same key: the file wins
		"comments/change-narration":    {"", ""},                 // the file's empty disable list replaced the repository's
		"judgement/thin-wrapper":       {Off, SourceRepository},  // judgement.disable was not replaced
	} {
		lvl, from, ok := c.Setting(name)
		if lvl != want.lvl || from.Source != want.src || ok != (want.lvl != "") {
			t.Errorf("%s: %s from %+v (%v), want %s from %s", name, lvl, from, ok, want.lvl, want.src)
		}
	}
	if len(c.Files()) != 2 || c.Files()[0] != repo {
		t.Errorf("files: %+v", c.Files())
	}
	got := map[string]Resolved{}
	for _, r := range c.Resolve(testChecks) {
		got[r.Name] = r
	}
	if r := got["dead-code/unused-export"]; r.Default != Advisory || r.Effective != Gate || r.Source != "repository config .codeeval.json at 0123456789ab" {
		t.Errorf("resolved: %+v", r)
	}
	if r := got["debt/duplication"]; r.Default != On || r.Effective != On || r.Source != "default" {
		t.Errorf("resolved: %+v", r)
	}
}

// Two configurations that give a check different levels never share a
// hash, even when their merged fields are the same: A disables a rule in
// the repository's file and gates it by name in --config (gate); B gates
// it in the repository's file and disables it in --config (off).
func TestHashCoversLayeredLevels(t *testing.T) {
	disable, gate := `{"defects": {"disable": ["lost-errors/log-and-continue"]}}`, `{"rules": {"lost-errors/log-and-continue": "gate"}}`
	a, err := Build(layer(repo, disable), layer(file("c.json"), gate))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Build(layer(repo, gate), layer(file("c.json"), disable))
	if err != nil {
		t.Fatal(err)
	}
	if la, lb := a.Level("lost-errors/log-and-continue", Advisory), b.Level("lost-errors/log-and-continue", Advisory); la != Gate || lb != Off {
		t.Fatalf("levels %s, %s", la, lb)
	}
	if a.Hash() == b.Hash() {
		t.Errorf("A (gate) and B (off) share hash %s", a.Hash())
	}
	// Layers that agree with their merged fields hash as one file would.
	one, _ := Build(layer(repo, `{"rules": {"lost-errors/log-and-continue": "gate", "dead-code": "off"}}`))
	two, _ := Build(layer(repo, `{"rules": {"dead-code": "off"}}`), layer(file("c.json"), gate))
	if one.Hash() != two.Hash() {
		t.Errorf("same levels, same fields: %s != %s", one.Hash(), two.Hash())
	}
}

// A null disable list over a file that disables a rule is refused, rather
// than clearing the merged field while the rule stays off.
func TestNullOverALowerLevelIsRefused(t *testing.T) {
	_, err := Build(layer(repo, `{"defects": {"disable": ["lost-errors/empty-handler"]}}`), layer(file("c.json"), `{"defects": {"disable": null}}`))
	if err == nil || !strings.HasPrefix(err.Error(), "config c.json: defects.disable is null") {
		t.Errorf("err %v", err)
	}
}

// An explicit level equal to the default is a different policy from no
// setting (it also covers findings an implementation lowers), so it
// hashes differently, alone or under another file.
func TestExplicitDefaultIsHashed(t *testing.T) {
	gate := `{"rules": {"dead-code/unused-import": "gate"}}`
	one, _ := Build(layer(repo, gate))
	if one.Hash() == defaultHash {
		t.Error("an explicit gate at the default hashes as no setting")
	}
	under, _ := Build(layer(repo, gate), layer(file("c.json"), `{"rules": {"dead-code": "gate"}}`))
	cat, _ := Build(layer(file("c.json"), `{"rules": {"dead-code": "gate"}}`))
	if under.Hash() == cat.Hash() {
		t.Error("a name set explicitly under a category setting hashes as the category alone")
	}
}

func TestKnownCheck(t *testing.T) {
	for name, want := range map[string]string{
		"dead-code/unused-import":  "",
		"judgement/thin-wrapper":   "",
		"dead-code/unused-imports": `unknown check "dead-code/unused-imports"; nearest: "dead-code/unused-import", "dead-code/unused-export"`,
		"dead-code":                `"dead-code" is a category; name one of its checks: "dead-code/unused-import", "dead-code/unused-export"`,
	} {
		err := KnownCheck(name, testChecks)
		if got := fmt.Sprint(err); want == "" && err != nil || want != "" && !strings.HasPrefix(got, want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}

// scoring/v1's thresholds are accepted and ignored: a file that sets them
// still loads, and raising them relaxes nothing.
func TestV1KeysAreAcceptedAndIgnored(t *testing.T) {
	c, err := Build(layer(repo, `{"configVersion": 1,
		"duplication": {"degradeAt": 9, "significantDegradeAt": 99},
		"complexity": {"degradeAt": 9, "significantDegradeAt": 99},
		"scope": {"formattingOnlyChurnAt": 99}}`))
	if err != nil {
		t.Fatal(err)
	}
	if r := c.Relaxations(testChecks); len(r) != 0 {
		t.Errorf("ignored keys reported as relaxations: %+v", r)
	}
}
