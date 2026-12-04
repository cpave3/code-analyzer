package all

import (
	"strings"
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/csharp"
	"github.com/cameron/code-evaluator/internal/rules/kotlin"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
	"github.com/cameron/code-evaluator/internal/rules/typescript"
)

// wantFindings checks findings against one expected message fragment per
// finding, in order.
func wantFindings(t *testing.T, fs []rules.Finding, want ...string) {
	t.Helper()
	ok := len(fs) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = strings.Contains(fs[i].Message, want[i])
	}
	if !ok {
		t.Errorf("want %d findings %q, got:\n%s", len(want), want, strings.Join(rulestest.Summary(fs), "\n"))
	}
}

func TestUselessCatchTypeScript(t *testing.T) {
	fs := rulestest.Run(t, lts.New(), typescript.Register, catalog.UselessCatch, map[string]string{"src/a.ts": `export async function load(read: () => Promise<number>) {
  try { await read(); } catch (e) { throw e; }
  try { await read(); } catch (err) { throw err; } finally { done(); }
  try { await read(); } catch (e) { throw new Error("load", { cause: e }); }
  try { await read(); } catch (e) { console.error(e); throw e; }
  try { await read(); } catch (e) { throw other; }
  await read().catch((e) => { throw e; });
  await read().catch((e) => fallback(e));
}
`})
	wantFindings(t, fs, "only rethrows `e`: without it the error propagates the same way. Remove the try and catch",
		"only rethrows `err`: without it the error propagates the same way. Remove the catch",
		"the rejection callback only rethrows `e`")
}

func TestUselessCatchCSharp(t *testing.T) {
	fs := rulestest.Run(t, lcs.New(), csharp.Register, catalog.UselessCatch, map[string]string{"P.cs": `class P {
    void A() { try { Run(); } catch { throw; } }
    void B() { try { Run(); } catch (Exception e) { throw e; } }
    void C() { try { Run(); } catch (IOException) { throw; } catch (Exception e) { Log(e); } }
    void D() { try { Run(); } catch (Exception e) when (Log(e)) { throw; } }
    void E() { try { Run(); } catch (Exception e) { throw new AppException("run", e); } }
}
`})
	wantFindings(t, fs, "the catch only rethrows: without it the exception propagates the same way", "`throw e;` also resets its stack trace")
	if len(fs) == 2 && (fs[0].Symbol != "P.A" || fs[1].Symbol != "P.B") {
		t.Errorf("symbols: %s, %s", fs[0].Symbol, fs[1].Symbol)
	}
}

func TestUselessCatchKotlin(t *testing.T) {
	fs := rulestest.Run(t, lkt.New(), kotlin.Register, catalog.UselessCatch, map[string]string{"src/main/kotlin/p/P.kt": `package p

fun a() { try { run() } catch (e: Exception) { throw e } }
fun b() { try { run() } catch (e: IOException) { throw e } catch (e: Exception) { log(e) } }
fun c() { try { run() } catch (e: IOException) { log(e) } catch (e: Exception) { throw e } }
fun d() { try { run() } catch (e: Exception) { throw IllegalStateException("run", e) } }
`})
	wantFindings(t, fs, "only rethrows `e`", "only rethrows `e`")
	if len(fs) == 2 && (fs[0].Symbol != "a" || fs[1].Symbol != "c") {
		t.Errorf("symbols: %s, %s", fs[0].Symbol, fs[1].Symbol)
	}
}
