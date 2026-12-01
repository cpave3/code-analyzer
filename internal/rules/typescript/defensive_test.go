package typescript

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestNeedlessCheck(t *testing.T) {
	check(t, []tc{{"needless checks", catalog.NeedlessCheck, map[string]string{"src/a.ts": `export function bound(): number {
  const map = new Map<string, number>();
  if (!map) {
    return 0;
  }
  const items = [];
  const n = items?.length;
  return n;
}

export function guarded(user?: { name: string }): string {
  if (!user) {
    throw new Error("no user");
  }
  const greeting = "hi";
  if (user) {
    return greeting + user.name;
  }
  return greeting;
}

export function deref(user: { name: string } | null): string {
  const name = user.name;
  return user?.name ?? name;
}

// Near misses.

export function emptyString(s: string): number {
  const n = s.length;
  if (!s) {
    return 0;
  }
  return n;
}

export function reassigned(load: () => string | null): string {
  let v: string | null = "x";
  v = load();
  if (v === null) {
    return "";
  }
  return v;
}

export function nullGuardThenTruthy(n: number | null): number {
  if (n === null) {
    return 0;
  }
  if (!n) {
    return 1;
  }
  return n;
}

export function conditional(user: { name: string } | null, ok: boolean): string {
  const name = ok ? user.name : "";
  return user?.name ?? name;
}

export function looped(xs: string[]): string {
  const first = "";
  for (const x of xs) {
    void x;
  }
  return first ?? "none";
}
`}, []string{
		"advisory:`!map` is settled here: `const map = new Map<string, number>();` is never null or undefined",
		"advisory:`items?.` is settled here: `const items = [];` is never null or undefined",
		"advisory:`user` is settled here: the earlier `if (!user) throw …` in this block already left when it was",
		"advisory:`user?.` is settled here: the earlier `const name = user.name;` in this block would have thrown first if it were null or undefined",
	}}})
}
