package judgement

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/cameron/code-evaluator/internal/model"
)

func TestIslandEntryFiles(t *testing.T) {
	var pj map[string]any
	if err := json.Unmarshal([]byte(`{"main": "dist/index.js", "bin": {"tool": "./bin/tool.mjs"},
		"exports": {".": {"import": "./src/index.ts", "types": "./src/index.d.ts"}, "./util": "./src/util"}}`), &pj); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range []string{"main", "bin", "exports"} {
		got = append(got, stringsIn(pj[f])...)
	}
	if want := []string{"dist/index.js", "./bin/tool.mjs", "./src/index.ts", "./src/index.d.ts", "./src/util"}; !slices.Equal(got, want) {
		t.Errorf("strings %v, want %v", got, want)
	}
	for p, want := range map[string][]string{
		"pkg/bin/tool.mjs": {"pkg/bin/tool.mjs", "pkg/bin/tool.ts", "pkg/bin/tool.tsx", "pkg/bin/tool.mts", "pkg/bin/tool.cts"},
		"pkg/src/util":     {"pkg/src/util.ts", "pkg/src/util.tsx", "pkg/src/util/index.ts", "pkg/src/util/index.tsx"},
		"pkg/src/index.ts": {"pkg/src/index.ts"},
	} {
		if got := sourcesOf(p); !slices.Equal(got, want) {
			t.Errorf("sourcesOf(%s) = %v, want %v", p, got, want)
		}
	}
}

func TestIslandConventions(t *testing.T) {
	for name, want := range map[string]bool{"vite.config.ts": true, "vitest.config.mts": true, "config.ts": false, "app.config.json": false} {
		if configFile.MatchString(name) != want {
			t.Errorf("config file %s: want %v", name, want)
		}
	}
	for name, want := range map[string]bool{"page.tsx": true, "route.ts": true, "not-found.tsx": true, "pages.ts": false, "router.ts": false} {
		if routeFile.MatchString(name) != want {
			t.Errorf("route file %s: want %v", name, want)
		}
	}
	for p, want := range map[string]bool{"internal/x.go": true, "a/internal/b/x.go": true, "internals/x.go": false, "pkg/x.go": false} {
		if underInternal(p) != want {
			t.Errorf("underInternal(%s): want %v", p, want)
		}
	}
}

func TestIslandInnermost(t *testing.T) {
	class := &model.Symbol{Name: "C", StartLine: 1, EndLine: 10}
	method := &model.Symbol{Name: "m", StartLine: 3, EndLine: 5}
	spans := []span{{class, &node{}}, {method, &node{}}}
	for line, want := range map[int]*model.Symbol{2: class, 4: method, 11: nil} {
		got := innermost(spans, line)
		if got == nil && want != nil || got != nil && got.sym != want {
			t.Errorf("line %d: %v, want %v", line, got, want)
		}
	}
}
