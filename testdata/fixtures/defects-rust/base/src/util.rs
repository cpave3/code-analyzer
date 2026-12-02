/// Lower-cases and trims a name.
pub(crate) fn normalise(name: &str) -> String {
    name.trim().to_lowercase()
}
