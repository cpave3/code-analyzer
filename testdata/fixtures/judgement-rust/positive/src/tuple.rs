use crate::model::{Order, User};

/// The fee for an order.
pub fn fee(order: &Order) -> u32 {
    order.weight * 2
}

/// How a user is greeted.
pub fn greeting(user: &User) -> String {
    user.name.to_uppercase()
}

/// The fee and the greeting for a checkout page.
pub fn checkout(order: &Order, user: &User) -> String {
    let (f, g) = extras(order, user);
    format!("{g}: {f}")
}

fn extras(order: &Order, user: &User) -> (u32, String) {
    let fee = order.weight.saturating_mul(2);
    let greeting = user.name.to_uppercase();
    (fee, greeting)
}
