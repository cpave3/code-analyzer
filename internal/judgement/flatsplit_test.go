package judgement

import "testing"

// A piece named for its place, not its purpose.
func TestWeakNames(t *testing.T) {
	for name, want := range map[string]bool{
		"helper": true, "Helper2": true, "part": true, "step3": true, "inner": true, "impl": true, "do": true, "handle2": true,
		"process2": true, "Process12": true, "processPart": false, "handle": false, "parseHeader": false, "validate": false, "stepping": false, "processor": false,
	} {
		if got := weak(name, "process"); got != want {
			t.Errorf("weak(%q) = %v, want %v", name, got, want)
		}
	}
	if bare("Store.load2") != "load2" || bare("load") != "load" {
		t.Error("bare")
	}
}
