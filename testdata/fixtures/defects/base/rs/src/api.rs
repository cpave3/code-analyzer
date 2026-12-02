use crate::store::Store;

/// Answers a stock query.
pub fn answer(store: &Store, name: &str) -> String {
    match store.count(name) {
        0 => format!("{name}: out of stock"),
        n => format!("{name}: {n}"),
    }
}
