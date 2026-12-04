// One instance of every Rust rule (bad variant).
use std::fs;

use regex::Regex;

use crate::api::answer;
use crate::store::Shelf;

#[allow(clippy::too_many_arguments)]
pub(crate) fn unused_export() -> u32 {
    1
}

fn orphan() {}

pub fn report(store: &crate::Store, name: &str) -> String {
    let unused = 3;
    // answer the store name
    let text = answer(store, name);
    // Now uses the new api instead of the old lookup.
    return text;
    println!("done");
}

pub fn read_count(path: &str) -> Option<u32> {
    match std::fs::read_to_string(path) {
        Ok(t) => t.trim().parse().ok(),
        Err(_) => None,
    }
}

pub fn save(path: &str, body: &str) {
    if let Err(_) = std::fs::write(path, body) {}
    if let Err(e) = std::fs::write(path, body) {
        eprintln!("write failed: {e}");
    }
    let pattern = Regex::new("x");
    println!("{:?}", pattern.is_ok());
}

pub fn later() -> u32 {
    todo!()
}

pub fn audit_topic() -> Option<String> {
    std::env::var("RS_AUDIT_TOPIC").ok()
}

/// Alternates && and || four levels deep: readability/mixed-condition.
pub fn ready(paid: bool, packed: bool, held: bool, express: bool) -> bool {
    paid && (packed || (express && !held)) || express && held
}

pub fn doubled(n: u32) -> u32 {
    // let n = n * 2;
    n
}

/// Spells out its condition's value: readability/redundant-boolean.
pub fn positive(n: i32) -> bool {
    if n > 0 { true } else { false }
}

/// Both branches are the same: readability/identical-branches.
pub fn unit(n: u32) -> &'static str {
    if n > 1 { "item" } else { "item" }
}

/// Logs the error and returns it too: lost-errors/log-and-rethrow.
pub fn reread(path: &str) -> Result<String, std::io::Error> {
    match std::fs::read_to_string(path) {
        Ok(t) => Ok(t),
        Err(e) => {
            eprintln!("read failed: {e}");
            Err(e)
        }
    }
}
