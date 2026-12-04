//! The features of the bad variant, written without its defects.
use regex::Regex;

use crate::api::answer;

pub fn report(store: &crate::Store, name: &str) -> String {
    // the query text is logged by the caller
    answer(store, name)
}

pub fn read_count(path: &str) -> Result<Option<u32>, std::io::Error> {
    let text = std::fs::read_to_string(path)?;
    Ok(text.trim().parse().ok())
}

pub fn save(path: &str, body: &str) -> std::io::Result<bool> {
    std::fs::write(path, body)?;
    let pattern = Regex::new("x");
    Ok(pattern.is_ok())
}

pub fn audit_topic() -> Option<String> {
    std::env::var("TRIM_SUFFIX").ok()
}

/// Names the parts of its condition.
pub fn ready(paid: bool, packed: bool, held: bool, express: bool) -> bool {
    let express_ready = express && !held;
    let shippable = paid && (packed || express_ready);
    let held_express = express && held;
    shippable || held_express
}
