package csharp

import (
	"strings"
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestStubBody(t *testing.T) {
	got := rulestest.Summary(rulestest.Run(t, lcs.New(), Register, catalog.StubBody, map[string]string{
		"A.cs": `using System;
class A {
    public void Save() { throw new NotImplementedException(); }
    public void Sync() {
        // TODO: sync with the server
    }
    public void Load() { throw new InvalidOperationException("not yet implemented"); }
    public void Close() { throw new NotSupportedException("read-only store"); }
}
interface I { void Run(); }
`,
		"Tests/ATests.cs": "class ATests { void Fake() { throw new System.NotImplementedException(); } }\n",
	}))
	want := []string{
		"advisory A.cs:3 `A.Save` is a stub: its whole body is `throw new NotImplementedException();`. Implement it, or remove it and its callers",
		"advisory A.cs:4 `A.Sync` is a stub: its whole body is only a TODO comment. Implement it, or remove it and its callers",
		"advisory A.cs:7 `A.Load` is a stub: its whole body is `throw new InvalidOperationException(\"not yet implemented\");`. Implement it, or remove it and its callers",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}
