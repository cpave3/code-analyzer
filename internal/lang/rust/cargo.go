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

// ParseManifest reads a Cargo.toml.
func ParseManifest(p string, data []byte) *Manifest {
	m := &Manifest{Path: p, Dir: path.Dir(p), WorkspaceDeps: map[string]Dep{}}
	var table []string
	var current *Target
	var depAt *Dep // [dependencies.foo]
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		l := strings.TrimSpace(stripComment(lines[i]))
		if l == "" {
			continue
		}
		if strings.HasPrefix(l, "[") {
			array := strings.HasPrefix(l, "[[")
			h := strings.Trim(l, "[] \t")
			table = splitKey(h)
			current, depAt = nil, nil
			switch {
			case array && len(table) == 1 && table[0] == "bin":
				m.Bins = append(m.Bins, Target{})
				current = &m.Bins[len(m.Bins)-1]
			case !array && len(table) == 1 && table[0] == "lib":
				m.Lib = &Target{}
				current = m.Lib
			case len(table) == 1 && table[0] == "workspace":
				m.Workspace = true
			}
			if kind, ok := depTable(table[:max(len(table)-1, 0)]); ok && len(table) >= 2 {
				m.Deps = append(m.Deps, Dep{Key: table[len(table)-1], Kind: kind, Line: lineNo})
				depAt = &m.Deps[len(m.Deps)-1]
			}
			continue
		}
		eq := indexOutside(l, '=')
		if eq < 0 {
			continue
		}
		key := splitKey(strings.TrimSpace(l[:eq]))
		raw := strings.TrimSpace(l[eq+1:])
		for !balanced(raw) && i+1 < len(lines) {
			i++
			raw += "\n" + stripComment(lines[i])
		}
		v := parseValue(raw)
		m.assign(table, key, v, lineNo, current, depAt)
	}
	return m
}

func (m *Manifest) assign(table, key []string, v value, line int, current *Target, depAt *Dep) {
	if len(key) == 0 {
		return
	}
	full := append(append([]string{}, table...), key...)
	switch {
	case current != nil && len(key) == 1 && (key[0] == "name" || key[0] == "path"):
		if key[0] == "name" {
			current.Name = v.str
		} else {
			current.Path = v.str
		}
	case depAt != nil:
		depAt.set(key[0], v)
	case len(full) == 2 && full[0] == "package" && full[1] == "name":
		m.Package = v.str
	case len(full) == 2 && full[0] == "package" && full[1] == "build":
		m.Build = v.str
	case len(full) == 2 && full[0] == "workspace" && full[1] == "members":
		m.Workspace = true
		m.Members = strs(v)
	case len(full) == 2 && full[0] == "workspace" && full[1] == "exclude":
		m.Exclude = strs(v)
	case len(full) >= 3 && full[0] == "workspace" && full[1] == "dependencies":
		d := m.WorkspaceDeps[full[2]]
		d.Key, d.Line = full[2], line
		if len(full) == 3 {
			d.setAll(v)
		} else {
			d.set(full[3], v)
		}
		m.WorkspaceDeps[full[2]] = d
	case len(full) >= 3 && (full[0] == "lints" || len(full) >= 4 && full[0] == "workspace" && full[1] == "lints"):
		n := 2
		if full[0] == "workspace" {
			n = 3
		}
		if len(full) < n+1 {
			return
		}
		level := v.str
		if v.kind == 't' {
			level = v.table["level"].str
		}
		if len(full) > n+1 {
			if full[n+1] != "level" {
				return
			}
		}
		tool := full[n-1]
		name := full[n]
		if tool != "rust" {
			name = tool + "::" + name
		}
		m.Lints = append(m.Lints, Lint{Table: strings.Join(full[:n], "."), Name: name, Level: level, Line: line})
	default:
		kind, ok := depTable(table)
		if !ok {
			return
		}
		// [dependencies] serde = "1" / serde = {..} / serde.workspace = true
		for j := range m.Deps {
			if d := &m.Deps[j]; d.Key == key[0] && d.Kind == kind && len(key) > 1 {
				d.set(key[1], v)
				return
			}
		}
		d := Dep{Key: key[0], Kind: kind, Line: line}
		if len(key) > 1 {
			d.set(key[1], v)
		} else {
			d.setAll(v)
		}
		m.Deps = append(m.Deps, d)
	}
}

func (d *Dep) setAll(v value) {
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

// stripComment drops a # comment outside strings.
func stripComment(l string) string {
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

// parseValue parses one TOML value.
func parseValue(s string) value {
	v, _ := parseAt(strings.TrimSpace(s), 0)
	return v
}

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == ',') {
		i++
	}
	return i
}

func parseAt(s string, i int) (value, int) {
	i = skipSpace(s, i)
	if i >= len(s) {
		return value{kind: 's'}, i
	}
	switch s[i] {
	case '"', '\'':
		q := s[i]
		if strings.HasPrefix(s[i:], string([]byte{q, q, q})) {
			end := strings.Index(s[i+3:], string([]byte{q, q, q}))
			if end < 0 {
				return value{kind: 's', str: s[i+3:]}, len(s)
			}
			return value{kind: 's', str: s[i+3 : i+3+end]}, i + 6 + end
		}
		var b strings.Builder
		j := i + 1
		for ; j < len(s) && s[j] != q; j++ {
			if s[j] == '\\' && q == '"' && j+1 < len(s) {
				j++
			}
			b.WriteByte(s[j])
		}
		return value{kind: 's', str: b.String()}, j + 1
	case '[':
		v := value{kind: 'a'}
		j := i + 1
		for {
			j = skipSpace(s, j)
			if j >= len(s) || s[j] == ']' {
				return v, j + 1
			}
			var x value
			x, j = parseAt(s, j)
			v.arr = append(v.arr, x)
		}
	case '{':
		v := value{kind: 't', table: map[string]value{}}
		j := i + 1
		for {
			j = skipSpace(s, j)
			if j >= len(s) || s[j] == '}' {
				return v, j + 1
			}
			eq := indexOutside(s[j:], '=')
			if eq < 0 {
				return v, len(s)
			}
			key := splitKey(strings.TrimSpace(s[j : j+eq]))
			var x value
			x, j = parseAt(s, j+eq+1)
			if len(key) == 1 {
				v.table[key[0]] = x
			} else if len(key) > 1 {
				v.table[key[len(key)-1]] = x // a.b = c in an inline table: keep the leaf
			}
		}
	}
	j := i
	for j < len(s) && !strings.ContainsRune(",]}\n", rune(s[j])) {
		j++
	}
	return value{kind: 's', str: strings.TrimSpace(s[i:j])}, j
}
