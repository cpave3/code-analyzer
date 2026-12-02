package e2e

// kotlinGaps mirror the Kotlin entries of knownGaps in internal/rules/all.
var kotlinGaps = map[string]bool{"dependencies/undeclared-dependency": true, "dependencies/unused-dependency": true}
