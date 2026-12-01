package csharp

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestUndeclaredKey(t *testing.T) {
	files := map[string]string{
		".env.example": "DB_URL=\n",
		"Svc/Settings.cs": `class Settings {
    string Db() => System.Environment.GetEnvironmentVariable("DB_URL");
    string Raw() => Environment.GetEnvironmentVariable(@"RAW_KEY");
    string Any(string k) => Environment.GetEnvironmentVariable(k);
    string Other() => Config.GetEnvironmentVariable("NOT_ENV");
}
`,
	}
	cfg := config.Default()
	cfg.ConfigKeys.Declarations = []string{".env.example"}
	got := rulestest.Summary(rulestest.Check(t, lcs.New(), Register, catalog.UndeclaredKey, files, cfg).Findings())
	if want := "advisory Svc/Settings.cs:3 reads the configuration key RAW_KEY, which .env.example does not declare"; strings.Join(got, "\n") != want {
		t.Errorf("got %v, want %s", got, want)
	}
}
