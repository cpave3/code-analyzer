use crate::model::Order;

/// A one-line summary of an order.
pub fn summary(o: &Order) -> String {
    format!("{} items, {} total", o.items, o.total)
}

fn csv_row(o: &Order) -> String {
    let address = csv_escape(&o.address);
    format!("{},{},{address}", o.items, o.total)
}

fn csv_escape(s: &str) -> String {
    s.replace(',', ";")
}
