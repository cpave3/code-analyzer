package rules

// StripYAMLComment drops a # comment that is not inside quotes from a line
// of YAML, for the readers of analysis configs (golangci-lint, detekt).
func StripYAMLComment(l string) string {
	var quote rune
	for i, r := range l {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#' && (i == 0 || l[i-1] == ' ' || l[i-1] == '\t'):
			return l[:i]
		}
	}
	return l
}
