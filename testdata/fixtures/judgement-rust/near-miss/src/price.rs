use crate::model::Order;

/// The price of an order: edited in place, nothing extracted.
pub fn price(o: &Order) -> u32 {
    let mut total = o.subtotal;
    if o.express {
        total += 10;
    }
    if o.heavy() {
        total += 5;
    }
    if !o.coupon.is_empty() {
        total -= 3;
    }
    if o.member {
        total -= 2;
    }
    if o.items > 10 {
        total -= 1;
    }
    total
}
