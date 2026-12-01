package typescript

import (
	"strings"
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestUndeclaredKey(t *testing.T) {
	files := map[string]string{
		"web/.env.example": "VITE_API=/api\nTOKEN=\n",
		"web/src/env.ts": `// process.env.IN_COMMENT is not a read
export function settings(name: string) {
  const fake = "process.env.IN_STRING";
  return [process.env.TOKEN, process.env["SECRET"], import.meta.env.VITE_API, import.meta.env.VITE_MODE, process.env[name], fake];
}
// Vite sets these itself; process.env has no such built-ins.
export const vite = [import.meta.env.MODE, import.meta.env.DEV, import.meta.env.PROD, import.meta.env.SSR, import.meta.env.BASE_URL, process.env.MODE];
// Writes and deletes are not reads; += reads the value first.
export function reset() {
  process.env.WRITTEN = "1";
  process.env["ALSO_WRITTEN"] = "1";
  delete process.env.GONE;
  process.env.APPENDED += ":x";
}
`,
		"web/src/env.test.ts": "it('x', () => process.env.TEST_ONLY);\n",
	}
	cfg := config.Default()
	cfg.ConfigKeys.Declarations = []string{"./web/.env.example"}
	got := rulestest.Summary(rulestest.Check(t, lts.New(), Register, catalog.UndeclaredKey, files, cfg).Findings())
	want := []string{
		"advisory web/src/env.ts:4 reads the configuration key SECRET, which web/.env.example does not declare",
		"advisory web/src/env.ts:4 reads the configuration key VITE_MODE, which web/.env.example does not declare",
		"advisory web/src/env.ts:7 reads the configuration key MODE, which web/.env.example does not declare",
		"advisory web/src/env.ts:13 reads the configuration key APPENDED, which web/.env.example does not declare",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	ctx := rulestest.Check(t, lts.New(), Register, catalog.UndeclaredKey, files, config.Default())
	if len(ctx.Findings()) != 0 || ctx.UnavailableReason() == "" {
		t.Errorf("unconfigured: %v %q", ctx.Findings(), ctx.UnavailableReason())
	}
}
