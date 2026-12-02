/// A shelf label for a product name.
pub fn label(name: &str) -> String {
    let t = trimmed(name);
    format!("[{t}]")
}

/// The same name for the till: a second caller, so `trimmed` is shared.
pub fn till(name: &str) -> String {
    trimmed(name).to_uppercase()
}

fn trimmed(name: &str) -> &str {
    name.trim()
}
