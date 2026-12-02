use crate::model::{Order, User};

/// The fee for an order.
pub fn fee(order: &Order) -> u32 {
    order.weight * 2
}

/// How a user is greeted.
pub fn greeting(user: &User) -> String {
    user.name.to_uppercase()
}

/// Both values come from the order: they share an input.
pub fn parcel(order: &Order) -> (u32, bool) {
    let fee = order.weight.saturating_mul(2);
    let heavy = order.heavy();
    (fee, heavy && fee > 0)
}
