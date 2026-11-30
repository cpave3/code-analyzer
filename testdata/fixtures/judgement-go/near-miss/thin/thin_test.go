package thin

import "testing"

func TestTested(t *testing.T) {
	if got := tested("None"); got != "none" {
		t.Fatal(got)
	}
}
