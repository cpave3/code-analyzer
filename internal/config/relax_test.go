package config

import (
	"strings"
	"testing"
)

// What a file sets below the defaults is a relaxation, keyed by the setting
// and its value; what it sets at or above them is not.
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
		"rules|dead-code|advisory => lowers dead-code from gate to advisory (rules)", // a category with a gate rule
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
