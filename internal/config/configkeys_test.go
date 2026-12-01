package config

import (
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
	// Without the section the hash is what it was before configKeys existed.
	if h := Default().Hash(); h != "d5b3653d4ad9faa0" {
		t.Errorf("default hash changed: %s", h)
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
