use crate::model::{Order, User};

/// The fee for an order.
pub fn fee(order: &Order) -> u32 {
    order.weight * 2
}

/// How a user is greeted.
pub fn greeting(user: &User) -> String {
    user.name.to_uppercase()
}
