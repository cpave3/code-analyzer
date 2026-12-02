package all

// Kotlin's recorded gaps (see knownGaps).
func init() {
	for _, rule := range []string{"dependencies/undeclared-dependency", "dependencies/unused-dependency"} {
		knownGaps[rule]["kotlin"] = "needs Gradle dependency declarations (version catalogs, convention plugins) and a mapping from artifact coordinates to the packages each provides"
	}
}
