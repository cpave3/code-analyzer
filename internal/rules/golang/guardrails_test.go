package golang

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestGuardrails(t *testing.T) {
	check(t, []tc{
		{"nolint", catalog.SuppressionDirective, map[string]string{
			"a/a.go": `//nolint
package a

import "os"

//nolint:errcheck,gosec // the file may be gone already
func Clean(p string) {
	os.Remove(p)
	os.Remove(p + ".bak") //nolint:errcheck
	_ = "//nolint inside a string is not a comment"
	// nolint:unused
	x := 1 // codeeval-ignore dead-code: not a lint directive
	_ = x
}

// nolintlint is a linter's name, not a directive; neither is a nolint later in a comment.
//nolint:all
var y = 2
`,
			"a/a_test.go": "package a\n\nfunc helper() {} //nolint:unused // kept for the next test\n",
		}, []string{
			"advisory:file-wide blanket suppression: `//nolint` turns off all golangci-lint linters for the whole file, with no reason given",
			"advisory:`//nolint` turns off golangci-lint linters errcheck, gosec for a block (reason: \"the file may be gone already\")",
			"advisory:`//nolint` turns off golangci-lint linters errcheck for one line, with no reason given",
			"advisory:`//nolint` turns off golangci-lint linters unused for one line",
			"advisory:`//nolint` turns off all golangci-lint linters for one line",
			"advisory:`//nolint` turns off golangci-lint linters unused for one line (reason: \"kept for the next test\")",
		}},
		{"golangci disable lists", catalog.RelaxedAnalysisConfig, map[string]string{
			".golangci.yml": `---
version: "2"
linters:
  default: standard
  enable:
    - gosec
  disable:
    - errcheck   # too noisy for now
    - "unused"
  settings:
    gocritic:
      disabled-checks: ["*"]
issues:
  disable: [ignored]
`,
			"tools/.golangci.yaml": "linters:\n  disable: [govet, 'staticcheck']\n",
			"sub/.golangci.yml":    "linters:\n  disable:\n  - dupl\n  enable:\n  - gosec\n",
		}, []string{
			"advisory:turns the linter errcheck off",
			"advisory:turns the linter unused off",
			"advisory:turns the linter dupl off",
			"advisory:turns the linter govet off",
			"advisory:turns the linter staticcheck off",
		}},
		{"golangci near misses", catalog.RelaxedAnalysisConfig, map[string]string{
			".golangci.yml":              "linters:\n  disable-all: true\n  enable:\n    - errcheck\nlinters-settings:\n  disable:\n    - x\n",
			"anchored/.golangci.yml":     "base: &base [errcheck]\nlinters:\n  disable: *base\n",
			"vendor/x/.golangci.yml":     "linters:\n  disable: [errcheck]\n",
			"testdata/fx/.golangci.yaml": "linters:\n  disable: [errcheck]\n",
		}, nil},
	})
}

func TestGolangciDisabled(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		want []string // nil: not read
	}{
		{"linters:\n  disable:\n    - a\n    - b # c\n", []string{"a@3", "b@4"}},
		{"linters:\n  disable: []\n", []string{}},
		{"run:\n  timeout: 5m\n", []string{}},
		{"linters: {disable: [a]}\n", nil},
		{"linters:\n  disable: a\n", nil},
		{"linters:\n  disable: [a,\n    b]\n", nil},
		{"linters:\n  disable:\n    - *x\n", nil},
		{"linters:\n  disable: [a]\n---\nlinters:\n  disable: [b]\n", nil},
	} {
		got, ok := golangciDisabled([]byte(tc.yaml))
		if tc.want == nil {
			if ok {
				t.Errorf("%q: read as %v, want refused", tc.yaml, got)
			}
			continue
		}
		var names []string
		for _, d := range got {
			names = append(names, d.name+"@"+itoa(d.line))
		}
		if !ok || len(names) != len(tc.want) || len(names) > 0 && names[0] != tc.want[0] || len(names) > 1 && names[1] != tc.want[1] {
			t.Errorf("%q: %v %v, want %v", tc.yaml, names, ok, tc.want)
		}
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + itoa(n%10)
}
