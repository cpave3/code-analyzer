use crate::model::Order;

/// What stops an order from shipping.
pub fn problems(o: &Order) -> Vec<&'static str> {
    let checks: [(fn(&Order) -> bool, &'static str); 3] = [
        (|o| o.items == 0, "empty order"),
        (|o| o.total > 1000, "needs approval"),
        (|o| o.address.is_empty(), "no address"),
    ];
    let mut out = Vec::new();
    for (check, msg) in checks.iter() {
        if check(o) {
            out.push(*msg);
        }
    }
    out
}
