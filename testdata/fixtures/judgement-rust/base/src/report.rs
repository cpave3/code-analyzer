use crate::model::Order;

/// A one-line summary of an order.
pub fn summary(o: &Order) -> String {
    format!("{} items, {} total", o.items, o.total)
}
