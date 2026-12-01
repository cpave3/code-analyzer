package csharp

import (
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestComments(t *testing.T) {
	files := map[string]string{"A.cs": `class A {
    // Returns the new total.
    int Total(int count) {
        // TODO: temporary hack until the API exists
        // increment the count
        count++;
        // return the count
        return count;
    }
}
`}
	narr := rulestest.Summary(rulestest.Run(t, lcs.New(), Register, catalog.ChangeNarration, files))
	rest := rulestest.Summary(rulestest.Run(t, lcs.New(), Register, catalog.RestatesCode, files))
	if len(narr) != 1 || len(rest) != 1 || rest[0] != "advisory A.cs:7 comment \"return the count\" restates the statement below it (`return count;`): say why, or delete it" {
		t.Errorf("narration %q\nrestates %q", narr, rest)
	}
}
