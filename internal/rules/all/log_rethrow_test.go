package all

import (
	"testing"

	lcs "github.com/cameron/code-evaluator/internal/lang/csharp"
	lgo "github.com/cameron/code-evaluator/internal/lang/golang"
	lkt "github.com/cameron/code-evaluator/internal/lang/kotlin"
	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	lts "github.com/cameron/code-evaluator/internal/lang/typescript"
	"github.com/cameron/code-evaluator/internal/rules"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/csharp"
	"github.com/cameron/code-evaluator/internal/rules/golang"
	"github.com/cameron/code-evaluator/internal/rules/kotlin"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
	"github.com/cameron/code-evaluator/internal/rules/rust"
	"github.com/cameron/code-evaluator/internal/rules/typescript"
)

func TestLogAndRethrow(t *testing.T) {
	for _, c := range []struct {
		name string
		ad   rulestest.Adapter
		reg  func(*rules.Registry) error
		path string
		src  string
		want []string
	}{
		{"go", lgo.New(), golang.Register, "p/p.go", `package p

import (
	"fmt"
	"log"
)

func a() (int, error) {
	n, err := load()
	if err != nil {
		log.Printf("load: %v", err)
		return 0, err
	}
	return n, nil
}

func b() error {
	if err := save(); err != nil {
		log.Printf("save: %v", err)
		return fmt.Errorf("save: %w", err)
	}
	return nil
}

func c() error {
	if err := save(); err != nil {
		return err
	}
	return nil
}
`, []string{"`if err != nil` logs err and returns it unchanged"}},
		{"typescript", lts.New(), typescript.Register, "src/p.ts", `export async function a() {
  try { await load(); } catch (e) { console.error("load failed", e); throw e; }
  try { await load(); } catch (e) { logger.warn("load failed", e); throw new AppError("load", { cause: e }); }
  await load().catch((err) => { console.error(err); throw err; });
}
`, []string{"the handler logs `e` and rethrows it unchanged", "the handler logs `err` and rethrows it unchanged"}},
		{"csharp", lcs.New(), csharp.Register, "P.cs", `class P {
    void A() { try { Run(); } catch (Exception ex) { _logger.LogError(ex, "run"); throw; } }
    void B() { try { Run(); } catch (Exception ex) { _logger.LogError(ex, "run"); throw new AppException("run", ex); } }
}
`, []string{"the catch logs `ex` and rethrows it unchanged"}},
		{"kotlin", lkt.New(), kotlin.Register, "src/main/kotlin/p/P.kt", `package p

fun a() {
    try { run() } catch (e: Exception) { log.error("run", e); throw e }
}
`, []string{"the catch logs `e` and rethrows it unchanged"}},
		{"rust", lrust.New(), rust.Register, "src/lib.rs", `pub fn a() -> Result<u32, Error> {
    match load() {
        Ok(n) => Ok(n),
        Err(e) => {
            log::error!("load: {e}");
            Err(e)
        }
    }
}

pub fn b() -> Result<(), Error> {
    if let Err(e) = save() {
        tracing::warn!("save: {e}");
        return Err(e);
    }
    Ok(())
}
`, []string{"the `Err` match arm logs `e` and returns it unchanged", "the `if let Err` block logs `e` and returns it unchanged"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantFindings(t, rulestest.Run(t, c.ad, c.reg, catalog.LogAndRethrow, map[string]string{c.path: c.src}), c.want...)
		})
	}
}
