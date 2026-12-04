package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mixedGo is new Go code with a condition whose && and || groups nest.
const mixedGo = "\nfunc Ready(paid, packed, held, express bool) bool {\n\treturn paid && (packed || (express && !held)) || express && held\n}\n"

// Both hooks hand a readability finding a change introduced to the agent
// once, at a stop that passes, as they do judgement items: it never blocks.
func TestStopHooksHandOverReadabilityItems(t *testing.T) {
	wantItem := func(what, got string) {
		t.Helper()
		for _, want := range []string{"Readability items ([r-...])", "] **readability/mixed-condition** in `Ready`", "4 levels deep", "Give each group a name"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: the hand-over lacks %q:\n%s", what, want, got)
			}
		}
	}
	h := newHookRepo(t, "judgement-leg727", "base")
	h.start("A", "startup")
	os.WriteFile(filepath.Join(h.dir, "workflow", "ready.go"), []byte("package workflow\n"+mixedGo), 0o644)
	wantItem("claude code", context(t, h.stop("A")))
	if got := context(t, h.stop("A")); got != "" {
		t.Errorf("claude code: an item is handed over once:\n%s", got)
	}
	if h.state("A", "hook-state.blocks") != "" {
		t.Error("claude code: a readability item spends no block")
	}

	a := newLegatoAgent(t)
	if err := scenarios["judgement-leg727"].Materialize("base", a.work); err != nil {
		t.Fatal(err)
	}
	a.commit("base")
	a.start()
	a.write("ready.go", "package m\n"+mixedGo)
	r := a.stop(false)
	a.want(r, 0, "a readability item only")
	wantItem("legato", context(t, r))
	r = a.stop(true)
	if a.want(r, 0, "a second stop"); context(t, r) != "" {
		t.Errorf("legato: an item is handed over once:\n%s", r.stdout)
	}
}
