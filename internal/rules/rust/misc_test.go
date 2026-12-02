package rust

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/config"
	lrust "github.com/cameron/code-evaluator/internal/lang/rust"
	"github.com/cameron/code-evaluator/internal/rules/catalog"
	"github.com/cameron/code-evaluator/internal/rules/rulestest"
)

func TestStubBody(t *testing.T) {
	expect(t, run(t, catalog.StubBody, map[string]string{"src/lib.rs": `pub trait Store {
    fn get(&self) -> u32 { todo!() }
}
pub fn later() -> u32 {
    unimplemented!("needs the v2 API")
}
pub fn marked() { panic!("not implemented yet") }
pub fn todo_comment() {
    // TODO: write this
}
pub fn impossible(x: u8) -> u8 { unreachable!("checked by the caller") }
pub fn real() -> u32 { let x = 1; todo!() }
pub fn crash() { panic!("invariant broken") }
#[cfg(test)]
mod tests { fn pending() { todo!() } }
`, "tests/it.rs": "fn helper() { todo!() }\n"}), []string{
		"advisory src/lib.rs:2 `Store.get` is a stub: its whole body is `todo!()`. Implement it, or remove it and its callers",
		"advisory src/lib.rs:4 `later` is a stub: its whole body is `unimplemented!(\"needs the v2 API\")`. Implement it, or remove it and its callers",
		"advisory src/lib.rs:7 `marked` is a stub: its whole body is `panic!(\"not implemented yet\")`. Implement it, or remove it and its callers",
		"advisory src/lib.rs:8 `todo_comment` is a stub: its whole body is only a TODO comment. Implement it, or remove it and its callers",
	})
}

func TestUndeclaredKey(t *testing.T) {
	cfg := config.Default()
	cfg.ConfigKeys.Declarations = []string{".env.example"}
	ctx := rulestest.Check(t, lrust.New(), Register, catalog.UndeclaredKey, map[string]string{
		".env.example": "PORT=8080\n# DEBUG=1\n",
		"src/main.rs": `use std::env;
fn main() {
    let port = std::env::var("PORT");
    let token = env::var("API_TOKEN");
    let debug = env::var_os("DEBUG");
    let built = env!("BUILD_ID");
    let maybe = option_env!("GIT_SHA");
    let dynamic = env::var(format!("X_{}", 1));
}
#[cfg(test)]
mod tests { fn t() { std::env::var("TEST_ONLY"); } }
`,
		"tests/it.rs": "fn t() { std::env::var(\"IN_TESTS\"); }\n",
	}, cfg)
	expect(t, rulestest.Summary(ctx.Findings()), []string{
		"advisory src/main.rs:4 reads the configuration key API_TOKEN, which .env.example does not declare",
		"advisory src/main.rs:6 reads the configuration key BUILD_ID, which .env.example does not declare",
		"advisory src/main.rs:7 reads the configuration key GIT_SHA, which .env.example does not declare",
	})
}

func TestComments(t *testing.T) {
	src := `pub fn total(xs: &[u32]) -> u32 {
    // sum the xs
    let sum: u32 = xs.iter().sum();
    // Now uses the iterator instead of the old loop.
    /* for now, ignore overflow */
    // saturate: totals above u32::MAX are clamped by the caller
    sum
}
`
	expect(t, run(t, catalog.RestatesCode, map[string]string{"src/lib.rs": src}), []string{
		"advisory src/lib.rs:2 comment \"sum the xs\" restates the statement below it (`let sum: u32 = xs.iter().sum();`): say why, or delete it",
	})
	expect(t, run(t, catalog.ChangeNarration, map[string]string{"src/lib.rs": src}), []string{
		"advisory src/lib.rs:4 comment narrates the change that wrote it (\"now uses\"): \"Now uses the iterator instead of the old loop.\". Say what the code does and why, or delete the comment",
		"advisory src/lib.rs:5 comment defers the work (\"for now\"): \"for now, ignore overflow\". Say what the code does and why, or delete the comment",
	})
}
