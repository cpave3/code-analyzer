package rules

import "testing"

// Each narration phrase matches the edit it narrates and not its false
// friends in ordinary comments.
func TestNarration(t *testing.T) {
	hits := map[string]string{
		"Now uses the shared cache":                         "now uses",
		"Parses once. It now uses the cache":                "now uses",
		"Changed to read the whole file at once":            "changed to",
		"updated to handle empty input":                     "changed to",
		"Previously, this parsed twice.":                    "previously",
		"this used to call the API directly":                "used to",
		"We no longer need the lock here":                   "no longer",
		"uses a map instead of the old slice":               "instead of the old",
		"The new implementation streams rows":               "the new implementation",
		"Refactored for clarity":                            "refactored",
		"fixed: off-by-one on the last page":                "fixed:",
		"split in two as requested":                         "as requested",
		"renamed per review":                                "per review",
		"NEW: retry on timeout":                             "NEW:",
		"Added the retry loop":                              "added/removed",
		"Removed unused imports":                            "added/removed",
		"only the first page for now":                       "for now",
		"In a real implementation this would hit the cache": "in a real implementation",
		"placeholder until the API exists":                  "placeholder",
		"This is just a placeholder":                        "placeholder",
		"a placeholder value until the schema lands":        "placeholder",
		"Retries once. This no longer waits between tries":  "no longer",
		"simplified version of the parser":                  "simplified version",
		"temporary fix for the flaky clock":                 "temporary",
	}
	for body, want := range hits {
		if got := Narration(body); got != want {
			t.Errorf("%q: got %q, want %q", body, got, want)
		}
	}
	for _, body := range []string{
		"Now returns the current time.",         // doc comment of a function named Now
		"returns the new value",                 // describes the code
		"used to compute the checksum",          // "used to" as "employed to"
		"keys no longer referenced are dropped", // runtime state
		"previously seen keys",                  // adjective
		"removed entries are skipped",           // adjective
		"added items go to the end",             // adjective
		"writes to a temporary file",            // a temp file
		"the input's placeholder text",          // UI placeholder
		"weak reports whether a piece's name is a placeholder, or the original's name with a number.",            // a detector's subject
		"each of those files now uses the new name, and the old name is used nowhere.",                           // the files' state
		"of it, its pieces and the rest of the new code it reaches after.",                                       // the change's new code
		"not paired: the new code is judged as new, and 29 passes.",                                              // a test's subject
		"nested block lowers the sum (it no longer pays its surroundings' nesting); cutting flat code does not.", // behaviour, mid-sentence
		"%s placeholders are filled from args",                                                                   // format placeholders
		"fixed-size buffer",                                                                                      // adjective
		"the refactored tree passes too",                                                                         // a test scenario, not an edit
		"x is updated to the latest value on each tick",                                                          // runtime, not the edit
		`matches phrases ("now uses", "for now") in comments`,                                                    // quoted, so about the phrase
	} {
		if got := Narration(body); got != "" {
			t.Errorf("%q: false friend matched %q", body, got)
		}
	}
}

func TestRestates(t *testing.T) {
	for _, c := range []struct {
		comment, stmt string
		want          bool
	}{
		{"increment the counter", "counter++", true},
		{"return the result", "return result", true},
		{"Close the writer", "writer.Close()", true},
		{"Close the file", "f.Close()", false}, // f is not "file"
		{"set the user name", "user.Name = name", true},
		{"close the file so the lock is released", "f.Close()", false}, // a reason
		{"retry", "retry()", false},                                    // one content word
		{"flush before exit: the buffer is lost otherwise", "w.Flush()", false},
		{"counts start at one", "count := 1", false},
	} {
		if got := Restates(c.comment, c.stmt); got != c.want {
			t.Errorf("%q above %q: got %v", c.comment, c.stmt, got)
		}
	}
	if w := Words("parseHTTPHeader_value"); len(w) != 4 || w[0] != "parse" || w[1] != "http" || w[2] != "header" {
		t.Errorf("Words: %v", w)
	}
}
