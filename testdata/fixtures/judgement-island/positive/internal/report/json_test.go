package report

import "testing"

func TestToJSON(t *testing.T) {
	if got := ToJSON([]Row{{Name: "a"}}, JSONOptions{}); got != `["a"]` {
		t.Fatal(got)
	}
}
