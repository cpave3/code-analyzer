package rust

import (
	"path"
	"strings"
)

// Manifest is what CodeEval reads of a Cargo.toml: no TOML library, a small
// reader for the subset Cargo manifests use (tables, array tables, dotted
// and quoted keys, strings, booleans, arrays and inline tables).
type Manifest struct {
	Path    string // the Cargo.toml path in the snapshot
	Dir     string
	Package string // [package] name; "" for a virtual workspace manifest
	Lib     *Target
	Bins    []Target
	Build   string // [package] build: a path, "false", or "" (build.rs when present)
	Edition string // [package] edition; "workspace" when inherited, "" when unset (2015)
	Deps    []Dep
	// Workspace members and excludes ([workspace]), and dependencies a member
	// may inherit ([workspace.dependencies]).
	Workspace     bool
	Members       []string
	Exclude       []string
	WorkspaceDeps map[string]Dep
	// Lints are [lints.<tool>] and [workspace.lints.<tool>] settings.
	Lints []Lint
}

// Target is a [lib] or [[bin]] entry.
type Target struct{ Name, Path string }

// Dep is one declared dependency.
type Dep struct {
	Key       string // the name code uses (before - becomes _)
	Package   string // package = "...", for a renamed dependency
	Path      string // path = "...", relative to the manifest's directory
	Kind      string // normal | dev | build
	Workspace bool   // workspace = true
	Line      int
}

// CrateName is the identifier code uses for a dependency.
func (d Dep) CrateName() string { return strings.ReplaceAll(d.Key, "-", "_") }

// Lint is one lint level setting.
type Lint struct {
	Table string // lints.clippy, workspace.lints.rust ...
	Name  string // the lint or group: dead_code, clippy::all ...
	Level string // allow | warn | deny | forbid | expect
	Line  int
}

// value is a parsed TOML value: a string (str), a boolean or bare word
// (str), an array of values or an inline table.
type value struct {
	str   string
	arr   []value
	table map[string]value
	kind  byte // 's' string/word, 'a' array, 't' table
}

// manifestReader is the state of one ParseManifest: the current table, and
// the target or dependency a table header opened.
type manifestReader struct {
	m       *Manifest
	table   []string
	current *Target // [lib] or [[bin]]
	depAt   *Dep    // [dependencies.foo]
}

// ParseManifest reads a Cargo.toml.
func ParseManifest(p string, data []byte) *Manifest {
	r := &manifestReader{m: &Manifest{Path: p, Dir: path.Dir(p), WorkspaceDeps: map[string]Dep{}}}
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		l := strings.TrimSpace(StripTOMLComment(lines[i]))
		if strings.HasPrefix(l, "[") {
			r.header(l, lineNo)
			continue
		}
		eq := indexOutside(l, '=')
		if eq < 0 {
			continue
		}
		raw := strings.TrimSpace(l[eq+1:])
		for i+1 < len(lines) {
			if open := openString(raw); open { // a multi-line string: its lines are its value
				i++
				raw += "\n" + lines[i]
			} else if !balanced(raw) { // a multi-line array or inline table
				i++
				raw += "\n" + StripTOMLComment(lines[i])
			} else {
				break
			}
		}
		v, _ := parseAt(raw, 0)
		r.assign(splitKey(strings.TrimSpace(l[:eq])), v, lineNo)
	}
	return r.m
}

// header opens a table: [package], [[bin]], [dependencies.foo] ...
func (r *manifestReader) header(l string, line int) {
	array := strings.HasPrefix(l, "[[")
	r.table = splitKey(strings.Trim(l, "[] \t"))
	r.current, r.depAt = nil, nil
	m, t := r.m, r.table
	switch {
	case array && len(t) == 1 && t[0] == "bin":
		m.Bins = append(m.Bins, Target{})
		r.current = &m.Bins[len(m.Bins)-1]
	case !array && len(t) == 1 && t[0] == "lib":
		m.Lib = &Target{}
		r.current = m.Lib
	case len(t) == 1 && t[0] == "workspace":
		m.Workspace = true
	case len(t) >= 2:
		if kind, ok := depTable(t[:len(t)-1]); ok {
			m.Deps = append(m.Deps, Dep{Key: t[len(t)-1], Kind: kind, Line: line})
			r.depAt = &m.Deps[len(m.Deps)-1]
		}
	}
}

// assign sets key = v in the current table.
func (r *manifestReader) assign(key []string, v value, line int) {
	if len(key) == 0 {
		return
	}
	full := append(append([]string{}, r.table...), key...)
	switch {
	case r.current != nil:
		r.current.set(key, v)
	case r.depAt != nil:
		r.depAt.set(key[0], v)
	case len(full) == 3 && full[0] == "package" && full[1] == "edition" && full[2] == "workspace":
		r.m.Edition = "workspace"
	case len(full) == 2 && full[0] == "package":
		r.m.setPackage(full[1], v)
	case full[0] == "workspace" && len(full) >= 2:
		r.m.setWorkspace(full[1:], v, line)
	case full[0] == "lints":
		r.m.addLint(full, 2, v, line)
	default:
		r.m.addDep(r.table, key, v, line)
	}
}

func (t *Target) set(key []string, v value) {
	if len(key) != 1 {
		return
	}
	switch key[0] {
	case "name":
		t.Name = v.str
	case "path":
		t.Path = v.str
	}
}

func (m *Manifest) setPackage(key string, v value) {
	switch key {
	case "name":
		m.Package = v.str
	case "build":
		m.Build = v.str
	case "edition":
		m.Edition = v.str
	}
}

// setWorkspace sets a [workspace] key: members, exclude, dependencies.x,
// lints.tool.x.
func (m *Manifest) setWorkspace(key []string, v value, line int) {
	switch {
	case len(key) == 1 && key[0] == "members":
		m.Workspace, m.Members = true, strs(v)
	case len(key) == 1 && key[0] == "exclude":
		m.Exclude = strs(v)
	case len(key) >= 2 && key[0] == "dependencies":
		d := m.WorkspaceDeps[key[1]]
		d.Key, d.Line = key[1], line
		d.setKey(key[2:], v)
		m.WorkspaceDeps[key[1]] = d
	case key[0] == "lints":
		m.addLint(append([]string{"workspace"}, key...), 3, v, line)
	}
}

// addLint records [lints.<tool>] name = level (or {level = ...}, or
// name.level = ...). n is the length of the table prefix (lints.tool or
// workspace.lints.tool).
func (m *Manifest) addLint(full []string, n int, v value, line int) {
	if len(full) < n+1 || len(full) > n+2 || len(full) == n+2 && full[n+1] != "level" {
		return
	}
	level := v.str
	if v.kind == 't' {
		level = v.table["level"].str
	}
	tool, name := full[n-1], full[n]
	if tool != "rust" {
		name = tool + "::" + name
	}
	m.Lints = append(m.Lints, Lint{Table: strings.Join(full[:n], "."), Name: name, Level: level, Line: line})
}

// addDep records a key of a dependency table: serde = "1", serde = {..},
// serde.workspace = true.
func (m *Manifest) addDep(table, key []string, v value, line int) {
	kind, ok := depTable(table)
	if !ok {
		return
	}
	for j := range m.Deps {
		if d := &m.Deps[j]; d.Key == key[0] && d.Kind == kind && len(key) > 1 {
			d.set(key[1], v)
			return
		}
	}
	d := Dep{Key: key[0], Kind: kind, Line: line}
	d.setKey(key[1:], v)
	m.Deps = append(m.Deps, d)
}

// setKey sets a dependency's dotted key, or all of an inline table's keys
// when there is none.
func (d *Dep) setKey(key []string, v value) {
	if len(key) > 0 {
		d.set(key[0], v)
		return
	}
	for k, x := range v.table {
		d.set(k, x)
	}
}

func (d *Dep) set(k string, v value) {
	switch k {
	case "path":
		d.Path = v.str
	case "package":
		d.Package = v.str
	case "workspace":
		d.Workspace = v.str == "true"
	}
}

// depTable reports a dependency table and its kind: [dependencies],
// [dev-dependencies], [build-dependencies], also under [target.'cfg'].
func depTable(t []string) (string, bool) {
	if len(t) >= 3 && t[0] == "target" {
		t = t[2:]
	}
	if len(t) != 1 {
		return "", false
	}
	switch t[0] {
	case "dependencies":
		return "normal", true
	case "dev-dependencies", "dev_dependencies":
		return "dev", true
	case "build-dependencies", "build_dependencies":
		return "build", true
	}
	return "", false
}

func strs(v value) []string {
	var out []string
	for _, x := range v.arr {
		out = append(out, x.str)
	}
	return out
}

// StripTOMLComment drops a # comment outside strings from a line of TOML.
func StripTOMLComment(l string) string {
	if i := indexOutside(l, '#'); i >= 0 {
		return l[:i]
	}
	return l
}

// indexOutside is the first index of c outside quoted strings, or -1.
func indexOutside(s string, c byte) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		switch {
		case quote != 0:
			if s[i] == '\\' && quote == '"' {
				i++
			} else if s[i] == quote {
				quote = 0
			}
		case s[i] == '"' || s[i] == '\'':
			quote = s[i]
		case s[i] == c:
			return i
		}
	}
	return -1
}

// openString: a triple-quoted string ("""...""" or ”'...”') is opened and
// not closed.
func openString(s string) bool {
	for _, q := range []string{`"""`, "'''"} {
		if i := strings.Index(s, q); i >= 0 && !strings.Contains(s[i+3:], q) {
			return true
		}
	}
	return false
}

// balanced: brackets and braces outside strings are closed.
func balanced(s string) bool {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		switch {
		case quote != 0:
			if s[i] == '\\' && quote == '"' {
				i++
			} else if s[i] == quote {
				quote = 0
			}
		case s[i] == '"' || s[i] == '\'':
			quote = s[i]
		case s[i] == '[' || s[i] == '{':
			depth++
		case s[i] == ']' || s[i] == '}':
			depth--
		}
	}
	return depth <= 0
}

// splitKey splits a dotted key, unquoting its parts: target.'cfg(unix)'.dependencies.
func splitKey(k string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(k); i++ {
		c := k[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '.':
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" || len(out) > 0 {
		out = append(out, s)
	}
	return out
}

func skipSpace(s string, i int) int {
	for i < len(s) && strings.IndexByte(" \t\n\r,", s[i]) >= 0 {
		i++
	}
	return i
}

// parseAt parses the TOML value at s[i:], returning it and the index after
// it.
func parseAt(s string, i int) (value, int) {
	i = skipSpace(s, i)
	if i >= len(s) {
		return value{kind: 's'}, i
	}
	switch s[i] {
	case '"', '\'':
		return parseString(s, i)
	case '[':
		return parseArray(s, i)
	case '{':
		return parseInline(s, i)
	}
	j := i
	for j < len(s) && !strings.ContainsRune(",]}\n", rune(s[j])) {
		j++
	}
	return value{kind: 's', str: strings.TrimSpace(s[i:j])}, j
}

// parseString reads a basic or literal string, single or triple quoted.
func parseString(s string, i int) (value, int) {
	q := s[i]
	if triple := strings.Repeat(string(q), 3); strings.HasPrefix(s[i:], triple) {
		end := strings.Index(s[i+3:], triple)
		if end < 0 {
			return value{kind: 's', str: s[i+3:]}, len(s)
		}
		return value{kind: 's', str: s[i+3 : i+3+end]}, i + 6 + end
	}
	var b strings.Builder
	j := i + 1
	for ; j < len(s) && s[j] != q; j++ {
		if s[j] == '\\' && q == '"' && j+1 < len(s) {
			j++ // an escape: keep the escaped character as written
		}
		b.WriteByte(s[j])
	}
	return value{kind: 's', str: b.String()}, j + 1
}

func parseArray(s string, i int) (value, int) {
	v := value{kind: 'a'}
	for j := i + 1; ; {
		if j = skipSpace(s, j); j >= len(s) || s[j] == ']' {
			return v, j + 1
		}
		var x value
		x, j = parseAt(s, j)
		v.arr = append(v.arr, x)
	}
}

// parseInline reads an inline table; a dotted key keeps only its leaf.
func parseInline(s string, i int) (value, int) {
	v := value{kind: 't', table: map[string]value{}}
	for j := i + 1; ; {
		if j = skipSpace(s, j); j >= len(s) || s[j] == '}' {
			return v, j + 1
		}
		eq := indexOutside(s[j:], '=')
		if eq < 0 {
			return v, len(s)
		}
		key := splitKey(strings.TrimSpace(s[j : j+eq]))
		var x value
		x, j = parseAt(s, j+eq+1)
		if len(key) > 0 {
			v.table[key[len(key)-1]] = x
		}
	}
}
