/// A square with a side length.
pub struct Square(pub f64);

/// A circle with a radius.
pub struct Circle(pub f64);

/// Something with an area: two types implement it.
pub trait Area {
    fn area(&self) -> f64;
}

impl Area for Square {
    fn area(&self) -> f64 {
        self.0 * self.0
    }
}

impl Area for Circle {
    fn area(&self) -> f64 {
        3.14159 * self.0 * self.0
    }
}
