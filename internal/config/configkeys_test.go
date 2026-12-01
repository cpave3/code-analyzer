package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigKeys(t *testing.T) {
	load := func(body string) (*Config, error) {
		p := filepath.Join(t.TempDir(), "codeeval.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(p)
	}
	// Without the section the hashed config does not mention it, so the hash
	// is what it would be without configKeys.
	if data, _ := json.Marshal(Default()); strings.Contains(string(data), "configKeys") {
		t.Errorf("an empty configKeys is hashed: %s", data)
	}
	// The tally is off by default and, off, not hashed; on, it is.
	if c, err := load(`{"configVersion": 1, "tally": {"enabled": false}}`); err != nil || c.Tally.Enabled || c.Hash() != Default().Hash() {
		t.Errorf("tally off: %+v %v", c.Tally, err)
	}
	if c, err := load(`{"configVersion": 1, "tally": {"enabled": true}}`); err != nil || !c.Tally.Enabled || c.Hash() == Default().Hash() || len(c.Relaxations(nil)) != 0 {
		t.Errorf("tally on: %+v %v", c.Tally, err)
	}
	// An old complexity threshold gets a pointer to the new one.
	if _, err := load(`{"configVersion": 1, "complexity": {"hotspotCyclomatic": 12}}`); err == nil || !strings.Contains(err.Error(), "hotspotCognitive") {
		t.Errorf("hotspotCyclomatic: %v", err)
	}
	c, err := load(`{"configVersion": 1, "configKeys": {"declarations": [".env.example", "deploy/app.env"]}}`)
	if err != nil || len(c.ConfigKeys.Declarations) != 2 || c.Hash() == Default().Hash() {
		t.Errorf("declarations: %+v %v", c, err)
	}
	for _, bad := range []string{`"/etc/app.env"`, `"../other/.env"`, `""`} {
		if _, err := load(`{"configVersion": 1, "configKeys": {"declarations": [` + bad + `]}}`); err == nil || !strings.Contains(err.Error(), "configKeys") {
			t.Errorf("%s: want refused, got %v", bad, err)
		}
	}
}
