package rust

import (
	"testing"

	"github.com/cameron/code-evaluator/internal/rules/catalog"
)

const handlers = `use std::fs;
pub fn load(p: &str) -> Option<String> {
    match fs::read_to_string(p) {
        Ok(s) => return Some(s),
        Err(_) => {}
    }
    match fs::read_to_string(p) {
        Ok(s) => return Some(s),
        Err(e) => {
            // best effort: the cache is optional
        }
    }
    if let Err(_) = fs::remove_file(p) {}
    if let Err(e) = fs::remove_file(p) { return None; }
    fs::remove_file(p).ok();
    let kept = fs::remove_file(p).ok();
    match fs::read_to_string(p) {
        Ok(s) => Some(s),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => None,
        Err(Kind::Busy) => None,
        Err(_) => None,
    }
}

pub fn port() -> u16 {
    let a: u16 = std::env::var("PORT").unwrap_or_default().parse().unwrap_or(8080);
    let b: u16 = "1".parse().unwrap_or_else(|_| 0);
    let c = Some(1).unwrap_or_default();
    let d = "2".parse::<u16>().unwrap_or_else(|e| panic!("{e}"));
    let e = match "3".parse::<u16>() { Ok(v) => v, Err(_) => 0 };
    let f = match "3".parse::<u16>() { Ok(v) => v, Err(err) => { eprintln!("{err}"); 0 } };
    a + b + c + d + e + f
}
`

func TestEmptyHandler(t *testing.T) {
	expect(t, run(t, catalog.EmptyHandler, map[string]string{"src/lib.rs": handlers}), []string{
		"gate src/lib.rs:5 the `Err` match arm is empty: the error is discarded",
		"advisory src/lib.rs:9 the `Err` match arm is empty: the error is discarded (the block holds only a comment)",
		"gate src/lib.rs:13 the `if let Err` block is empty: the error is discarded",
		"advisory src/lib.rs:15 `fs::remove_file(p).ok();` turns a Result into an Option and drops it: the error is discarded (name-based: .ok() is Result's)",
	})
}

func TestErrorToSuccess(t *testing.T) {
	expect(t, run(t, catalog.ErrorToSuccess, map[string]string{"src/lib.rs": handlers}), []string{
		"advisory src/lib.rs:21 the `Err` match arm only gives `None`: the failure becomes an ordinary value and the error is not used",
		"advisory src/lib.rs:26 `std::env::var(\"PORT\").unwrap_or_default()`: the call returns a Result, and its error becomes a default value; the caller cannot tell the operation failed",
		"advisory src/lib.rs:26 `std::env::var(\"PORT\").unwrap_or_default().parse().unwrap_or(8080)`: the call returns a Result, and its error becomes a default value; the caller cannot tell the operation failed",
		"advisory src/lib.rs:27 `\"1\".parse().unwrap_or_else(|_| 0)`: the closure ignores the error and gives a constant; the caller cannot tell the operation failed",
		"advisory src/lib.rs:30 the `Err` match arm only gives `0`: the failure becomes an ordinary value and the error is not used",
	})
}

func TestLogAndContinue(t *testing.T) {
	expect(t, run(t, catalog.LogAndContinue, map[string]string{"src/lib.rs": `use log::warn;
pub fn sync(items: &[u32]) -> u32 {
    let mut done = 0;
    for i in items {
        if let Err(e) = push(*i) {
            warn!("push {i} failed: {e}");
        }
        done += 1;
    }
    match push(0) {
        Err(e) => { log::error!("{e}"); }
        Ok(()) => {}
    }
    if let Err(e) = push(1) {
        eprintln!("{e}");
        return Err(e).unwrap_or(0);
    }
    let n = match count() {
        Ok(n) => n,
        Err(e) => { tracing::warn!(%e, "count"); return 0; }
    };
    if let Err(e) = push(2) { metrics::record(&e); }
    done + n
}
pub fn relay(tx: &Sender) {
    if let Err(e) = push(4) {
        if let Err(e) = tx.send(e) {
            eprintln!("could not report {e}");
        }
        return;
    }
}
pub fn last() {
    if let Err(e) = push(3) {
        eprintln!("{e}");
    }
}
fn push(_: u32) -> Result<(), String> { Ok(()) }
fn count() -> Result<u32, String> { Ok(1) }
`}), []string{
		"advisory src/lib.rs:5 the `if let Err` block only logs: the error is logged and execution continues as if the operation succeeded. Return or propagate the error, or handle it",
		"advisory src/lib.rs:11 the `Err` match arm only logs: the error is logged and execution continues as if the operation succeeded. Return or propagate the error, or handle it",
		"advisory src/lib.rs:20 the `Err` match arm only logs: the error is logged and a constant (`return 0`) is returned as if the operation succeeded. Return or propagate the error, or handle it",
	})
}

// The shared handlers fixture: its Err arm that logs and gives 0 is log and
// continue (review: the input was there, the assertion was not).
func TestLogAndContinueHandlers(t *testing.T) {
	expect(t, run(t, catalog.LogAndContinue, map[string]string{"src/lib.rs": handlers}), []string{
		"advisory src/lib.rs:31 the `Err` match arm only logs: the error is logged and a constant (`0`) is given as if the operation succeeded. Return or propagate the error, or handle it",
	})
}
