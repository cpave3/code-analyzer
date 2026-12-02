use crate::model::Order;

/// The price of an order: shipping surcharges, then discounts.
pub fn price(o: &Order) -> u32 {
    let total = shipping(o, o.subtotal);
    discounts(o, total)
}

fn shipping(o: &Order, mut total: u32) -> u32 {
    if o.express {
        total += 10;
    }
    if o.heavy() {
        total += 5;
    }
    total
}

fn discounts(o: &Order, mut total: u32) -> u32 {
    if !o.coupon.is_empty() {
        total -= 3;
    }
    if o.member {
        total -= 2;
    }
    total
}
