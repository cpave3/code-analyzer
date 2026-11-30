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
	if err := nameProblem(d); err != nil {
		add("name", err)
	}
	if err := offProblem(d); err != nil {
		add("managed_hooks.off", err)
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
