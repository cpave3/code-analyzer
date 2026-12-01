package typescript

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestGuardrails(t *testing.T) {
	check(t, []tc{
		{"blanket file", catalog.SuppressionDirective, map[string]string{
			// Turning one rule back on does not end a blanket disable.
			"src/legacy.ts": "/* eslint-disable */\n// @ts-nocheck\nexport const a: any = 1;\n/* eslint-enable no-console */\n",
		}, []string{
			"advisory:file-wide blanket suppression: `eslint-disable` turns off all ESLint rules for the whole file, with no reason given",
			"advisory:file-wide blanket suppression: `@ts-nocheck` turns off all TypeScript checks for the whole file",
		}},
		{"lines and blocks", catalog.SuppressionDirective, map[string]string{
			"src/a.tsx": `import { log } from "./log";
/* eslint-disable no-console, no-alert -- debugging the widget */
export function A(x: unknown) {
  console.log(x);
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const y = x as any;
  alert(y); // eslint-disable-line
  // @ts-expect-error: the type is wrong upstream
  log(y.z);
  // @ts-ignore
  return <div>{/* eslint-disable-next-line react/jsx-key */}{[<b />]}</div>;
}
/* eslint-enable */
const s = "// eslint-disable-line inside a string";
// eslint-enable no-console
// @ts-nocheck is read only above the code
// codeeval-ignore dead-code: not a lint directive
// the eslint-disable comment above is about this function
export const t = s;
`,
			"src/a.test.ts": "it('x', () => {\n  // @ts-ignore testing a bad call\n  f(1);\n});\n",
		}, []string{
			"advisory:`@ts-ignore` turns off all TypeScript checks for one line (reason: \"testing a bad call\")",
			"advisory:`eslint-disable` turns off ESLint rules no-alert, no-console for a block (reason: \"debugging the widget\")",
			"advisory:`eslint-disable-next-line` turns off ESLint rules @typescript-eslint/no-explicit-any for one line, with no reason given",
			"advisory:`eslint-disable-line` turns off all ESLint rules for one line",
			"advisory:`@ts-expect-error` turns off all TypeScript checks for one line (reason: \"the type is wrong upstream\")",
			"advisory:`@ts-ignore` turns off all TypeScript checks for one line, with no reason given",
			"advisory:`eslint-disable-next-line` turns off ESLint rules react/jsx-key for one line",
		}},
		{"to the end of the file", catalog.SuppressionDirective, map[string]string{
			"src/b.ts": "export const a = 1;\n/* eslint-disable no-debugger */\nexport const b = 2;\n",
		}, []string{"advisory:`eslint-disable` turns off ESLint rules no-debugger for a block"}},
		{"strict options", catalog.RelaxedAnalysisConfig, map[string]string{
			"tsconfig.json": `{
  // comments and trailing commas, as tsc allows
  "extends": "./tsconfig.base.json",
  "compilerOptions": {
    "strict": true,
    "strictNullChecks": false,
    "noImplicitAny": false,
    "skipLibCheck": true,
    "noUnusedLocals": false,
  },
}`,
			"web/tsconfig.app.json":         `{"compilerOptions": {"strict": false}}`,
			"tsconfig.base.json":            `{"compilerOptions": {"strict": true, "noImplicitReturns": false}}`,
			"node_modules/x/tsconfig.json":  `{"compilerOptions": {"strict": false}}`,
			"testdata/fx/tsconfig.json":     `{"compilerOptions": {"strict": false}}`,
			"docs/tsconfig-notes.md":        `"strict": false`,
			"web/src/tsconfig.broken.json":  `{"compilerOptions": `,
			"web/src/notes/strict-off.json": `{"compilerOptions": {"strict": false}}`,
		}, []string{
			"advisory:compilerOptions.noImplicitAny to false",
			"advisory:compilerOptions.strictNullChecks to false",
			"advisory:compilerOptions.strict to false: the strict type checks are off",
		}},
		{"eslint rules off", catalog.RelaxedAnalysisConfig, map[string]string{
			".eslintrc.json": `{
  "rules": {"no-console": "off", "eqeqeq": ["off"], "no-debugger": 0, "semi": "error", "quotes": ["warn", "double"]},
  "overrides": [{"files": ["*.test.ts"], "rules": {"no-unused-expressions": "off"}}]
}`,
			"web/package.json":     `{"name": "web", "eslintConfig": {"rules": {"no-alert": "off"}}}`,
			"api/package.json":     `{"name": "api", "dependencies": {"eslint": "9.0.0"}}`,
			"tools/.eslintrc":      "root: true\nrules:\n  no-console: off\n",
			"lib/.eslintrc":        `{"rules": {"curly": [0, "multi"]}}`,
			"web/eslint.config.js": "export default [{rules: {'no-console': 'off'}}];\n",
		}, []string{
			"advisory:turns the rule eqeqeq off",
			"advisory:turns the rule no-console off",
			"advisory:turns the rule no-debugger off",
			"advisory:turns the rule no-unused-expressions off for *.test.ts",
			"advisory:turns the rule curly off",
			"advisory:turns the rule no-alert off",
		}},
	})
}
