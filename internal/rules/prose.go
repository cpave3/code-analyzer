package rules

import (
	"regexp"
	"strings"
	"unicode"
)

// narration is the change-narration and deferral lexicon. Each phrase is
// anchored against its false friends: "returns the new value", "used to
// compute", "removed entries are skipped", "a temporary file" and "the
// input's placeholder" describe code, not an edit.
var narration = []struct {
	label string
	re    *regexp.Regexp
}{
	// "now uses" and "the new implementation" narrate when they open a
	// sentence or follow the code's own subject; "each file now uses the
	// new name" and "the rest of the new code it reaches" describe.
	{"now uses", regexp.MustCompile(`(?:^|[.;!?]\s+)now uses\b|\b(?:this|it|we|the code|the function|the method) now uses\b`)},
	{"changed to", regexp.MustCompile(`^(?:changed|updated|switched) (?:to|this|it|the)\b`)},
	{"previously", regexp.MustCompile(`^previously[,:]|^previously (?:this|it|we|the|used|called|returned|was)\b|\b(?:this|it|we|the code) previously\b`)},
	{"used to", regexp.MustCompile(`\b(?:this|it|we|the code|the function|the method) used to\b`)},
	// "no longer" narrates an edit when it opens a sentence about the code
	// ("This no longer retries") or says "we"; mid-sentence it describes
	// behaviour ("lowers the sum (it no longer pays its nesting)").
	{"no longer", regexp.MustCompile(`(?:^|[.;!?]\s+)(?:this|it|the code|the function|the method) no longer\b|\bwe no longer\b`)},
	{"instead of the old", regexp.MustCompile(`\binstead of the (?:old|previous|original)\b`)},
	{"the new implementation", regexp.MustCompile(`(?:^|[.;!?]\s+)the new (?:implementation|approach|version|logic|code)\b`)},
	{"refactored", regexp.MustCompile(`^refactored\b|\b(?:was|been|has|have|we|i) refactored\b`)},
	{"fixed:", regexp.MustCompile(`^fixed:|^fixed (?:the|a|an|bug|issue)\b`)},
	{"as requested", regexp.MustCompile(`\bas requested\b`)},
	{"per review", regexp.MustCompile(`\bper (?:the )?(?:review|code review|reviewer|pr feedback|feedback)\b`)},
	{"NEW:", regexp.MustCompile(`^new:`)},
	{"added/removed", regexp.MustCompile(`^(?:added|removed|replaced) (?:the|a|an|this|that|these|support|handling|logic|check|checks|call|calls|code|unused|extra|old|new)\b`)},
	{"for now", regexp.MustCompile(`\bfor now\b`)},
	{"in a real implementation", regexp.MustCompile(`\bin a real (?:implementation|app|application|system|project|world|scenario)\b`)},
	// "placeholder" defers work when it opens the comment, when the comment
	// says the code is one ("this is a placeholder"), or with a deferral
	// after it ("placeholder until ..."); a detector's "is a placeholder"
	// and "the input's placeholder" are about something else.
	{"placeholder", regexp.MustCompile(`^placeholder\b|^(?:this|it) is (?:just |only )?a placeholder\b|\b(?:temporary|simple|dummy) placeholder\b|\bplaceholder\b.*\b(?:until|for now)\b`)},
	{"simplified version", regexp.MustCompile(`\bsimplified (?:version|implementation|logic)\b`)},
	{"temporary", regexp.MustCompile(`\btemporary (?:fix|hack|workaround|solution|implementation|code|stub|measure)\b`)},
}

// quoted is text in double quotes or backticks: a comment that quotes a
// phrase is about the phrase, not narrating an edit.
var quoted = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|“[^”]*”")

// CommentBody is a comment's text without its markers (//, /* */, #, leading
// *) and surrounding space, on one line.
func CommentBody(text string) string {
	text = strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(text, "//"):
		text = strings.TrimLeft(text, "/")
	case strings.HasPrefix(text, "/*"):
		text = strings.TrimSuffix(strings.TrimPrefix(text, "/*"), "*/")
	case strings.HasPrefix(text, "#"):
		text = strings.TrimLeft(text, "#")
	}
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "*")); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, " ")
}

// Tooling reports whether a comment body is a directive or marker for a tool
// rather than prose: build constraints, lint switches, codeeval-ignore.
func Tooling(body string) bool {
	b := strings.ToLower(body)
	for _, p := range []string{"go:", "+build", "nolint", "eslint", "@ts-", "codeeval-ignore", "prettier-ignore", "istanbul", "c8 ", "#region", "#endregion", "@vitest", "@jest", "/ <reference"} {
		if strings.HasPrefix(b, p) {
			return true
		}
	}
	return strings.HasPrefix(body, "export ") && strings.Contains(body, "//") // cgo
}

// Narration returns the phrase a comment body matches when it narrates the
// change that wrote it ("now uses", "changed to", "as requested") or defers
// the work ("for now", "placeholder"), or "".
func Narration(body string) string {
	b := strings.ToLower(strings.TrimSpace(quoted.ReplaceAllString(body, " ")))
	b = strings.TrimLeft(b, "-–— ")
	for _, n := range narration {
		if n.re.MatchString(b) {
			return n.label
		}
	}
	return ""
}

// stop words carry no content in a restating comment.
var stop = map[string]bool{"a": true, "an": true, "the": true, "to": true, "of": true, "and": true, "or": true, "for": true, "in": true,
	"on": true, "at": true, "by": true, "with": true, "from": true, "into": true, "is": true, "are": true, "be": true, "this": true,
	"that": true, "it": true, "its": true, "we": true, "our": true, "then": true, "as": true, "here": true, "now": true, "just": true,
	"value": true, "variable": true}

// stopStems are the stop words as Words returns them.
var stopStems = func() map[string]bool {
	m := map[string]bool{}
	for w := range stop {
		m[stem(w)] = true
	}
	return m
}()

// operator words: what an operator says, for a comment that says it in
// words ("increment the counter" above counter++).
var operatorWords = map[string][]string{
	"++": {"increment", "increase"}, "--": {"decrement", "decrease"}, "+=": {"add", "increment", "increase"},
	"-=": {"subtract", "decrease", "decrement"}, ":=": {"set", "assign", "create", "store"}, "=": {"set", "assign", "store"},
}

// stem strips the endings a restating comment varies: plural, -ing, -ed.
func stem(w string) string {
	switch {
	case len(w) > 5 && strings.HasSuffix(w, "ing"):
		return w[:len(w)-3]
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 4 && strings.HasSuffix(w, "ed"):
		return w[:len(w)-2]
	case len(w) > 4 && strings.HasSuffix(w, "es"):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		return w[:len(w)-1]
	}
	return w
}

// Words splits text into lower-cased, stemmed words: on non-letters, and at
// camelCase and snake_case boundaries.
func Words(text string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, stem(strings.ToLower(string(cur))))
			cur = cur[:0]
		}
	}
	rs := []rune(text)
	for i, r := range rs {
		// A capital starts a word after a lower-case letter (camelCase), or
		// before one (the Case of HTTPCase).
		afterLower := len(cur) > 0 && unicode.IsLower(cur[len(cur)-1])
		beforeLower := len(cur) > 0 && i+1 < len(rs) && unicode.IsLower(rs[i+1])
		switch {
		case !unicode.IsLetter(r):
			flush()
		case unicode.IsUpper(r) && (afterLower || beforeLower):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

// Restates reports whether a comment body says nothing its statement does
// not: at least two content words, each among the statement's words
// (identifiers, keywords, operators in words).
func Restates(body, statement string) bool {
	have := map[string]bool{}
	for _, w := range Words(statement) {
		have[w] = true
	}
	for op, ws := range operatorWords {
		if strings.Contains(statement, op) {
			for _, w := range ws {
				have[stem(w)] = true
			}
		}
	}
	n := 0
	for _, w := range Words(body) {
		if stopStems[w] || len(w) < 2 {
			continue
		}
		if !have[w] {
			return false
		}
		n++
	}
	return n >= 2
}
