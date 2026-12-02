use crate::model::Order;

/// A one-line summary of an order, now as CSV: older code calls the new
/// functions, so they are wired in.
pub fn summary(o: &Order) -> String {
    csv_row(o)
}

fn csv_row(o: &Order) -> String {
    let address = csv_escape(&o.address);
    let coupon = csv_escape(&o.coupon);
    let fields = [o.items.to_string(), o.total.to_string(), address, coupon];
    fields.join(",")
}

fn csv_escape(s: &str) -> String {
    s.replace(',', ";")
}
