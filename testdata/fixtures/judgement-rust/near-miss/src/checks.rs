use crate::model::Order;

/// What stops an order from shipping: the same branches, reordered.
pub fn problems(o: &Order) -> Vec<&'static str> {
    let mut out = Vec::new();
    if o.address.is_empty() {
        out.push("no address");
    }
    if o.items == 0 {
        out.push("empty order");
    }
    if o.total > 1000 {
        out.push("needs approval");
    }
    out
}
