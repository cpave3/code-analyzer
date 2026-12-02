/// The charge for a small parcel.
pub fn small(x: u32) -> u32 {
    rated(x, 3, false)
}

/// The charge for a large parcel.
pub fn large(y: u32) -> u32 {
    rated(y * 2, 3, false)
}

fn rated(amount: u32, rate: u32, verbose: bool) -> u32 {
    amount * rate
}
