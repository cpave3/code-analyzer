use crate::model::{Order, User};

/// The label printed on an order's box.
pub fn order_label(o: &Order) -> String {
    let mut parts = Vec::new();
    if o.address.is_empty() {
        parts.push(String::from("NO ADDRESS"));
    }
    parts.push(format!("{} items", o.items));
    parts.push(format!("{} kg", o.weight));
    parts.push(o.address.trim().to_string());
    parts.join(" / ")
}

/// The label printed on a customer's card.
pub fn user_label(u: &User) -> String {
    let mut parts = Vec::new();
    if u.name.is_empty() {
        parts.push(String::from("GUEST"));
    }
    parts.push(format!("{} visits", u.visits));
    parts.push(format!("{} kg", u.visits));
    parts.push(u.name.trim().to_string());
    parts.join(" / ")
}
