/// A shelf label for a product name.
pub fn label(name: &str) -> String {
    let t = name.trim();
    format!("[{t}]")
}
