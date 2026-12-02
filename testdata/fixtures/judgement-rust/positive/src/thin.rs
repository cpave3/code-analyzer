/// A shelf label for a product name.
pub fn label(name: &str) -> String {
    let t = trimmed(name);
    format!("[{t}]")
}

fn trimmed(name: &str) -> &str {
    name.trim()
}
