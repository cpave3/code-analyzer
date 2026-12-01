package typescript

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestStubBody(t *testing.T) {
	check(t, []tc{{"stubs", catalog.StubBody, map[string]string{
		"src/a.ts": `export function save(): void {
  throw new Error("Not implemented");
}

export const load = async (id: string): Promise<number> => {
  throw new Error(` + "`load ${id}: TODO`" + `);
};

export class Store {
  sync(): void {
    // TODO: sync with the server
  }
  close(): void {
    throw new Error("store is closed");
  }
  flush(): void {
    // TODO: batch the writes
    this.close();
  }
}

export abstract class Base {
  abstract run(): void;
}

[1, 2].forEach(() => {
  throw new Error("not implemented");
});
`,
		"src/a.test.ts": "export function fake(): void {\n  throw new Error(\"not implemented\");\n}\n",
	}, []string{
		"advisory:`save` is a stub: its whole body is `throw new Error(\"Not implemented\");`",
		"advisory:`load` is a stub: its whole body is `throw new Error(`load ${id}: TODO`);`",
		"advisory:`Store.sync` is a stub: its whole body is only a TODO comment",
	}}})
}
