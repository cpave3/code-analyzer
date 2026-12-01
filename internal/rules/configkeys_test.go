package rules

import (
	"slices"
	"testing"
)

func TestDotenvKeys(t *testing.T) {
	got := DotenvKeys([]byte(`# Settings for local runs.
API_URL=https://example.com # trailing comment
export TOKEN=
  SPACED = 1
# OPTIONAL_FLAG=true
#   export OLD_NAME=x
# Remember to set SECRET too.
# NOTE: a=b is prose
not a line
1BAD=x
db.host=localhost
`))
	want := []string{"API_URL", "TOKEN", "SPACED", "OPTIONAL_FLAG", "OLD_NAME", "db.host"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
