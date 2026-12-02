/// The charge for a small parcel.
pub fn small(x: u32) -> u32 {
    rated(x, 3, false)
}

/// The charge for a large parcel: another rate, and the flag is read.
pub fn large(y: u32) -> u32 {
    rated(y, 6, true)
}

fn rated(amount: u32, rate: u32, verbose: bool) -> u32 {
    if verbose {
        println!("{amount} at {rate}");
    }
    amount * rate
}
