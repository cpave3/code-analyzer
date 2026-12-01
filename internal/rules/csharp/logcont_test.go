package csharp

import (
	"strings"
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestLogAndContinue(t *testing.T) {
	got := rulestest.Summary(rulestest.Run(t, lcs.New(), Register, catalog.LogAndContinue, map[string]string{
		"A.cs": `using System;
class A {
    ILogger _logger;
    int Load() {
        var n = 0;
        try { n = Parse(); }
        catch (Exception e) { _logger.LogError(e, "parse"); }
        return n;
    }
    int Count() {
        try { return Parse(); }
        catch (Exception e) { Console.WriteLine(e); return 0; }
    }
    int Rethrow() {
        try { return Parse(); }
        catch (Exception e) { _logger.LogError(e, "parse"); throw; }
    }
    bool Saved() {
        try { Parse(); return true; }
        catch (Exception e) { Console.WriteLine(e); return false; }
    }
    void Last() {
        try { Parse(); }
        catch (Exception e) { Console.WriteLine(e); }
    }
    int Parse() => 1;
}
`,
	}))
	want := []string{
		"advisory A.cs:7 the catch block only logs: the error is logged and execution continues as if the try block succeeded. Rethrow, return or handle the error",
		"advisory A.cs:12 the catch block only logs: the error is logged and a constant (`0`) is returned as if the try block succeeded. Rethrow, return or handle the error",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}
}
