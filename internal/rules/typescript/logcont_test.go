package typescript

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

func TestLogAndContinue(t *testing.T) {
	check(t, []tc{{"log and continue", catalog.LogAndContinue, map[string]string{"src/a.ts": `declare function fetchUser(id: string): Promise<{ name: string }>;
declare const logger: { error(...a: unknown[]): void };

export async function name(id: string): Promise<string> {
  let user = { name: "" };
  try {
    user = await fetchUser(id);
  } catch (e) {
    console.error("fetch failed", e);
  }
  return user.name;
}

export async function names(ids: string[]): Promise<string[]> {
  try {
    return await Promise.all(ids.map(name));
  } catch (e) {
    logger.error(e);
    return [];
  }
}

export async function load(id: string) {
  const user = await fetchUser(id).catch((e) => console.warn(e));
  return user;
}

// Near misses: each does something with the error, or nothing follows.

export async function rethrow(id: string) {
  try {
    await fetchUser(id);
  } catch (e) {
    console.error(e);
    throw e;
  }
  return id;
}

export async function last(id: string) {
  try {
    await fetchUser(id);
  } catch (e) {
    console.error(e);
  }
}

export async function saved(id: string): Promise<boolean> {
  try {
    await fetchUser(id);
    return true;
  } catch (e) {
    console.error(e);
    return false;
  }
}

export function fireAndForget(id: string) {
  fetchUser(id).catch((e) => console.error(e));
  return id;
}

export async function fallback(id: string) {
  let n = 0;
  try {
    await fetchUser(id);
  } catch (e) {
    console.error(e);
    n = 1;
  }
  return n;
}

export async function cleanup(id: string) {
  try {
    await fetchUser(id);
  } catch (e) {
    console.error(e);
  } finally {
    console.log("done");
  }
  return id;
}
`}, []string{
		"advisory:the handler only logs: the error is logged and execution continues as if the try block succeeded",
		"advisory:the handler only logs: the error is logged and a constant (`[]`) is returned as if the try block succeeded",
		"advisory:the handler only logs: the error is logged and execution continues as if `fetchUser(id)` succeeded",
	}}})
}
