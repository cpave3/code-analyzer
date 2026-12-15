package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMapWiring(t *testing.T) {
	load := func(body string) (*Config, error) {
		p := filepath.Join(t.TempDir(), "codeeval.json")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return Load(p)
	}
	// Off by default and, off, not hashed.
	if data, _ := json.Marshal(Default()); strings.Contains(string(data), `"map"`) {
		t.Errorf("an empty map section is hashed: %s", data)
	}
	ok := `{"configVersion": 1, "map": {"wiring": {"http": {"triggerAttributes": ["HttpTrigger"], "clientImport": "\\.(\\w+)\\.client$", "callNames": ["use{Fn}"]}}}}`
	if c, err := load(ok); err != nil || c.Map.Wiring.HTTP == nil || c.Hash() == Default().Hash() {
		t.Errorf("http wiring: %+v %v", c, err)
	}
	for _, bad := range []string{
		`{"events": {"contractDir": "EventContracts"}}`,
		`{"http": {"triggerAttributes": ["T"], "clientImport": "\\.client$", "callNames": ["use{Fn}"]}}`,
		`{"http": {"triggerAttributes": ["T"], "clientImport": "(x", "callNames": ["use{Fn}"]}}`,
		`{"http": {"triggerAttributes": ["T"], "clientImport": "(x)", "callNames": ["useThing"]}}`,
	} {
		if _, err := load(`{"configVersion": 1, "map": {"wiring": ` + bad + `}}`); err == nil || !strings.Contains(err.Error(), "map.wiring") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
