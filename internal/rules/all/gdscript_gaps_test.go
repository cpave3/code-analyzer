package all

// GDScript's recorded gaps (see knownGaps).
func init() {
	gap := func(rule, reason string) {
		if knownGaps[rule] == nil {
			knownGaps[rule] = map[string]string{}
		}
		knownGaps[rule]["gdscript"] = reason
	}
	const exceptions = "GDScript has no exceptions or catch blocks: an error is a returned Error code or a push_error report (the error-code case is lost-errors/empty-handler)"
	for _, rule := range []string{"lost-errors/error-to-success", "lost-errors/log-and-continue", "lost-errors/log-and-rethrow", "defensive/useless-catch"} {
		gap(rule, exceptions)
	}
	for _, rule := range []string{"dependencies/undeclared-dependency", "dependencies/unused-dependency"} {
		gap(rule, "Godot has no package manager or dependency manifest: add-ons are copied into the project's addons/ directory as source")
	}
	gap("dead-code/unused-export", "every GDScript member is public, and the engine, scenes (signal connections), call()/callv() and Callable(obj, \"name\") reach methods by name; name-based results would be mostly noise")
	gap("defensive/needless-check", "types are optional and an Object can be freed at any time, so a null or is_instance_valid() check is rarely provably needless from syntax")
}
