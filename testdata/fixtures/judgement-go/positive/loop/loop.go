// Package loop validates definitions.
package loop

import "errors"

// Def is a definition to validate.
type Def struct {
	Name  string
	Off   string
	Steps []string
}

// Problems lists what is wrong with a definition.
func Problems(d Def) []string {
	var out []string
	add := func(path string, err error) { out = append(out, path+": "+err.Error()) }
	for _, checked := range []struct {
		path string
		err  error
	}{{"name", nameProblem(d)}, {"managed_hooks.off", offProblem(d)}} {
		if checked.err != nil {
			add(checked.path, checked.err)
		}
	}
	if len(d.Steps) == 0 {
		add("steps", errors.New("at least one step is required"))
	}
	return out
}

// Kinds lists the kinds a definition is.
func Kinds(d Def) []string {
	var out []string
	for _, k := range []struct {
		name string
		ok   bool
	}{{"named", d.Name != ""}} {
		if k.ok {
			out = append(out, k.name)
		}
	}
	return out
}

func nameProblem(d Def) error {
	if d.Name == "all" {
		return errors.New("is reserved")
	}
	return nil
}

func offProblem(d Def) error {
	if d.Off == "?" {
		return errors.New("must be a name")
	}
	return nil
}
