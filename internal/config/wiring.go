package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ChangeMap configures `codeeval map`. Omitted when empty.
type ChangeMap struct {
	Wiring Wiring `json:"wiring,omitzero"`
}

// Wiring names a project's runtime-wiring conventions, which the map draws
// as event and http edges. Each part is off unless set: CodeEval knows no
// project's conventions by itself.
type Wiring struct {
	Events *EventWiring `json:"events,omitempty"`
	HTTP   *HTTPWiring  `json:"http,omitempty"`
}

// EventWiring links C# event publishers to subscribers. An event type is a
// top-level C# type under a ContractDir directory whose name ends in
// TypeSuffix. `new X` in a source file publishes X; an attribute in
// Subscribe with typeof(X) subscribes to it, and, where no file does, an
// attribute in Queue naming the queue lower(X) does.
type EventWiring struct {
	ContractDir string   `json:"contractDir"`
	TypeSuffix  string   `json:"typeSuffix,omitempty"`
	Subscribe   []string `json:"subscribeAttributes"`
	Queue       []string `json:"queueAttributes,omitempty"`
}

// HTTPWiring links TypeScript client calls to C# HTTP functions. A C#
// method with a parameter attribute in Trigger is the function named by
// its NameAttribute attribute's argument (a string or nameof), else by the
// method. A TypeScript file calls function Fn when an import path matches
// ClientImport, whose first group names a service, the file names one of
// CallNames ({Fn} is the name, {fn} it with a lower-case first letter),
// and the function's file has a directory named after the service
// (compared without case or "-").
type HTTPWiring struct {
	Trigger       []string `json:"triggerAttributes"`
	NameAttribute string   `json:"nameAttribute,omitempty"`
	ClientImport  string   `json:"clientImport"`
	CallNames     []string `json:"callNames"`
}

func (w Wiring) validate() error {
	var errs []error
	if e := w.Events; e != nil && (e.ContractDir == "" || len(e.Subscribe) == 0) {
		errs = append(errs, errors.New("map.wiring.events needs contractDir and subscribeAttributes"))
	}
	if h := w.HTTP; h != nil {
		errs = append(errs, h.validate())
	}
	return errors.Join(errs...)
}

func (h *HTTPWiring) validate() error {
	if len(h.Trigger) == 0 || len(h.CallNames) == 0 {
		return errors.New("map.wiring.http needs triggerAttributes and callNames")
	}
	re, err := regexp.Compile(h.ClientImport)
	if err != nil || re.NumSubexp() < 1 {
		return fmt.Errorf("map.wiring.http.clientImport %q must be a regular expression with a group naming the service", h.ClientImport)
	}
	for _, n := range h.CallNames {
		if !strings.Contains(n, "{Fn}") && !strings.Contains(n, "{fn}") {
			return fmt.Errorf("map.wiring.http.callNames %q must hold {Fn} or {fn}", n)
		}
	}
	return nil
}
