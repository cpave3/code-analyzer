package config

import (
	"fmt"
	"strings"
	"testing"
)

// What a file sets below the defaults is a relaxation, keyed by the setting
// and its value; what it sets at or above them is not. "dead-code":
// "advisory" relaxes nothing: both its checks are set by name.
func TestRelaxations(t *testing.T) {
	c, err := Build(layer(repo, `{"configVersion": 1,
		"rules": {"dead-code/unused-import": "advisory", "dead-code": "advisory", "lost-errors/log-and-continue": "gate",
			"dead-code/unused-export": "advisory", "judgement/thin-wrapper": "off", "debt/length": "off", "debt/complexity": "on"},
		"defects": {"disable": ["comments"]},
		"judgement": {"disable": ["moved-code"], "thinWrapper": {"maxStatements": 1, "maxTokens": 80},
			"unrelatedTuple": {"minResults": 3}, "movedCode": {"similarity": 0.7},
			"accept": [{"detector": "thin-wrapper", "path": "internal/cli/**", "reason": "constructors"}]},
		"complexity": {"hotspotCognitive": 25, "maxLines": 60},
		"duplication": {"nearThreshold": 0.9, "includeTests": true},
		"exclude": ["gen/**"]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range c.Relaxations(testChecks) {
		got = append(got, r.Key+" => "+r.Message)
	}
	want := []string{
		"defects.disable|comments|off => turns comments off (defects.disable)",
		"judgement.disable|judgement/moved-code|off => turns judgement/moved-code off (judgement.disable)",
		"rules|dead-code/unused-import|advisory => lowers dead-code/unused-import from gate to advisory (rules)",
		"rules|debt/length|off => turns debt/length off (rules)",
		"rules|judgement/thin-wrapper|off => turns judgement/thin-wrapper off (rules)",
		"threshold|complexity.hotspotCognitive|25 => raises complexity.hotspotCognitive from 15 to 25, so less is reported",
		"threshold|duplication.nearThreshold|0.9 => raises duplication.nearThreshold from 0.85 to 0.9, so less is reported",
		"threshold|judgement.thinWrapper.maxStatements|1 => lowers judgement.thinWrapper.maxStatements from 2 to 1, so less is reported",
		"threshold|judgement.unrelatedTuple.minResults|3 => raises judgement.unrelatedTuple.minResults from 2 to 3, so less is reported",
		"exclude|gen/** => excludes gen/** from analysis (exclude)",
		`accept|thin-wrapper|internal/cli/**| => accepts judgement/thin-wrapper items matching path internal/cli/** (judgement.accept, reason: "constructors")`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("relaxations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if r := Default().Relaxations(testChecks); len(r) != 0 {
		t.Errorf("the defaults relax nothing: %v", r)
	}
}

// A category relaxes only the checks it decides the level of: shadowed by a
// name for every check, it relaxes nothing (incomplete off, with its one
// rule kept advisory by name); shadowed for some, it names the others.
func TestRelaxationsFollowEffectiveLevels(t *testing.T) {
	checks := Checks([]Check{{"incomplete/stub-body", Advisory},
		{"dead-code/a", Gate}, {"dead-code/b", Gate}, {"dead-code/c", Advisory}})
	for body, want := range map[string]string{
		`{"rules": {"incomplete": "off", "incomplete/stub-body": "advisory"}}`: "",
		`{"rules": {"dead-code": "off", "dead-code/a": "gate"}}`:               "rules|dead-code|off => turns dead-code off for dead-code/b, dead-code/c (rules)",
		`{"rules": {"dead-code": "advisory"}}`:                                 "rules|dead-code|advisory => lowers dead-code from gate to advisory for dead-code/a, dead-code/b (rules)",
		`{"rules": {"dead-code": "off"}}`:                                      "rules|dead-code|off => turns dead-code off (rules)",
	} {
		c, err := Build(layer(repo, body))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range c.Relaxations(checks) {
			got = append(got, r.Key+" => "+r.Message)
		}
		if strings.Join(got, "\n") != want {
			t.Errorf("%s:\n%s\nwant %s", body, strings.Join(got, "\n"), want)
		}
	}
}

// A setting is located by its path, not the first occurrence of its key.
func TestRelaxationLines(t *testing.T) {
	data := []byte(`{"configVersion": 1,
  "duplication": {"minTokens": 50},
  "judgement": {"movedCode": {"minTokens": 30}, "disable": [
    "moved-code"]},
  "rules": {"dead-code/unused-import": "off"},
  "exclude": ["a/**",
    "gen/**"]
}`)
	for _, c := range []struct {
		path  []string
		value string
		want  int
	}{
		{[]string{"duplication", "minTokens"}, "", 2},
		{[]string{"judgement", "movedCode", "minTokens"}, "", 3},
		{[]string{"judgement", "disable"}, "moved-code", 4},
		{[]string{"rules", "dead-code/unused-import"}, "", 5},
		{[]string{"exclude"}, "gen/**", 7},
		{[]string{"complexity", "maxLines"}, "", 1},
	} {
		if got := Line(data, c.path, c.value); got != c.want {
			t.Errorf("%v %q: line %d, want %d", c.path, c.value, got, c.want)
		}
	}
	c, err := Build(layer(repo, string(data)))
	if err != nil {
		t.Fatal(err)
	}
	var lines []int
	for _, r := range c.Relaxations(testChecks) {
		lines = append(lines, Line(data, r.Path, r.Value))
	}
	if fmt.Sprint(lines) != "[4 5 2 3 6 7]" { // disable, rules, the two minTokens, exclude

		t.Errorf("relaxation lines %v", lines)
	}
}

// blockNewAbove is derived from the hotspot threshold unless set; set
// above its default (twice the default threshold), it is a relaxation.
func TestBlockNewAbove(t *testing.T) {
	if d := Default().Complexity; d.NewAbove() != 30 || d.BlockNewAbove != 0 {
		t.Errorf("default %+v", d)
	}
	c, err := Build(layer(repo, `{"complexity": {"blockNewAbove": 40}}`))
	if err != nil || c.Complexity.NewAbove() != 40 || c.Hash() == Default().Hash() {
		t.Fatalf("%+v %v", c.Complexity, err)
	}
	var got []string
	for _, r := range c.Relaxations(nil) {
		got = append(got, r.Key)
	}
	if strings.Join(got, ",") != "threshold|complexity.blockNewAbove|40" {
		t.Errorf("relaxations %v", got)
	}
	if h, _ := Build(layer(repo, `{"complexity": {"hotspotCognitive": 20}}`)); h.Complexity.NewAbove() != 40 || len(h.Relaxations(nil)) != 1 {
		t.Errorf("derived from the threshold, one relaxation: %v", h.Relaxations(nil))
	}
	if _, err := Build(layer(repo, `{"complexity": {"blockNewAbove": -1}}`)); err == nil {
		t.Error("negative accepted")
	}
	// Below the hotspot threshold it could not be enforced (new code is
	// judged from its debt), so it is refused, in one file or across two.
	if _, err := Build(layer(repo, `{"complexity": {"blockNewAbove": 10}}`)); err == nil || !strings.Contains(err.Error(), "below complexity.hotspotCognitive 15") {
		t.Errorf("10 under 15: %v", err)
	}
	if _, err := Build(layer(repo, `{"complexity": {"blockNewAbove": 18}}`), layer(file("c.json"), `{"complexity": {"hotspotCognitive": 20}}`)); err == nil {
		t.Error("18 under a threshold of 20 set by another file")
	}
	if c, err := Build(layer(repo, `{"complexity": {"blockNewAbove": 15, "blockGrowth": 1000}}`)); err != nil || c.Complexity.NewAbove() != 15 || c.Complexity.Growth() != 1000 {
		t.Errorf("at the threshold, and a large growth: %v", err)
	}
}
