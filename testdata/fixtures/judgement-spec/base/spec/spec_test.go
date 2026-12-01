package spec

import "testing"

func TestRun(t *testing.T) {
	if got := Run([]int{1, 2}); len(got) == 0 {
		t.Fatal("no output")
	}
}
