package golang

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	lgo "github.com/cameron/code-evaluator/internal/lang/golang"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestUndeclaredKey(t *testing.T) {
	files := map[string]string{
		".env.example": "API_URL=https://example.com\nexport TOKEN=\n# OPTIONAL=1\n# Remember to set SECRET as well.\n",
		"a/a.go": "package a\n\nimport \"os\"\n\n// os.Getenv(\"IN_COMMENT\") is not a read.\nfunc Load(name string) string {\n" +
			"\t_, _ = os.LookupEnv(\"SECRET\")\n\t_ = \"os.Getenv(\\\"IN_STRING\\\")\"\n\t_ = os.Getenv(name)\n" +
			"\treturn os.Getenv(\"API_URL\") + os.Getenv(\"TOKEN\") + os.Getenv(\"OPTIONAL\") + os.Getenv(`RAW`)\n}\n",
		"a/a_test.go": "package a\n\nimport \"os\"\n\nvar _ = os.Getenv(\"TEST_ONLY\")\n",
	}
	cfg := config.Default()
	cfg.ConfigKeys.Declarations = []string{".env.example"}
	ctx := rulestest.Check(t, lgo.New(), Register, catalog.UndeclaredKey, files, cfg)
	got := rulestest.Summary(ctx.Findings())
	want := []string{
		"advisory a/a.go:7 reads the configuration key SECRET, which .env.example does not declare",
		"advisory a/a.go:10 reads the configuration key RAW, which .env.example does not declare",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || ctx.UnavailableReason() != "" {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if ctx.Findings()[0].Key != "Load|env:SECRET" {
		t.Errorf("key %q", ctx.Findings()[0].Key)
	}
	for decl, why := range map[string]string{"": "no declaration file is configured", "deploy/app.env": "deploy/app.env is not in this snapshot"} {
		cfg := config.Default()
		if decl != "" {
			cfg.ConfigKeys.Declarations = []string{".env.example", decl}
		}
		ctx := rulestest.Check(t, lgo.New(), Register, catalog.UndeclaredKey, files, cfg)
		if len(ctx.Findings()) != 0 || !strings.Contains(ctx.UnavailableReason(), why) {
			t.Errorf("%q: findings %v, unavailable %q", decl, ctx.Findings(), ctx.UnavailableReason())
		}
	}
}
