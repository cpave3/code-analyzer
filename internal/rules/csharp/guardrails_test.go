package csharp

import (
	"strings"
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestPragmaWarningDisable(t *testing.T) {
	got := rulestest.Summary(rulestest.Run(t, lcs.New(), Register, catalog.SuppressionDirective, map[string]string{
		"A.cs": `#pragma warning disable
using System;
class A {
    void M() {
#pragma warning disable CS0168, IDE0051 // legacy locals
        int x;
#pragma warning restore CS0168, IDE0051
        var s = "#pragma warning disable in a string";
    }
}
`,
		"B.cs": "using System;\n#pragma warning disable CS8618\nclass B { string S; }\n",
	}))
	want := []string{
		"advisory A.cs:1 file-wide blanket suppression: `#pragma warning disable` turns off all compiler warnings for the whole file, with no reason given",
		"advisory A.cs:5 `#pragma warning disable` turns off compiler warnings CS0168, IDE0051 for a block (reason: \"legacy locals\")",
		"advisory B.cs:2 `#pragma warning disable` turns off compiler warnings CS8618 for a block, with no reason given",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
