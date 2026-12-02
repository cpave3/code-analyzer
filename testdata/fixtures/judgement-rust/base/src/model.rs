/// An order as the checkout sees it.
pub struct Order {
    pub items: u32,
    pub total: u32,
    pub subtotal: u32,
    pub weight: u32,
    pub express: bool,
    pub member: bool,
    pub coupon: String,
    pub address: String,
}

/// A customer.
pub struct User {
    pub name: String,
    pub visits: u32,
}

impl Order {
    pub fn heavy(&self) -> bool {
        self.weight > 20
    }
}
