package all

// Rust's recorded gaps (see knownGaps).
func init() {
	knownGaps["defensive/needless-check"]["rust"] = "Rust has no null: references cannot be null and Option is unwrapped by pattern matching the compiler checks, so there is no nil check to find needless"
}
