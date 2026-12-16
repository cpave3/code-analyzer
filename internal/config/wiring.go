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
	// Stores are the databases, storage and external services the code
	// reaches through a client type: a call on a value of one of Types is
	// a call to the store.
	Stores []Store `json:"stores,omitempty"`
	// Entrypoints adds entrypoint kinds beyond the wired HTTP functions
	// and event handlers.
	Entrypoints Entrypoints `json:"entrypoints,omitzero"`
	// Layers replaces the default layers a component's classes and files
	// are sorted into (first match wins; the rest are "Other").
	Layers []MapLayer `json:"layers,omitempty"`
}

// Store is one store or external service.
type Store struct {
	Name  string   `json:"name"`
	Kind  string   `json:"kind,omitempty"` // database, storage, queue or external
	Types []string `json:"types"`
}

// Entrypoints are further ways code is entered.
type Entrypoints struct {
	// Attributes maps a C# method or parameter attribute to its entrypoint
	// kind, e.g. "TimerTrigger": "timer".
	Attributes map[string]string `json:"attributes,omitempty"`
	// Pages are globs of TypeScript files whose default export is a page.
	Pages []string `json:"pages,omitempty"`
	// Bases maps a C# base type to an entrypoint kind for the public
	// methods of the classes deriving from it, e.g. "Migration": "migration".
	Bases map[string]string `json:"bases,omitempty"`
}

// MapLayer is one layer of a component: a class or file is in it when its
// path holds one of Paths or its name ends in one of Suffixes.
type MapLayer struct {
	Name     string   `json:"name"`
	Paths    []string `json:"paths,omitempty"`
	Suffixes []string `json:"suffixes,omitempty"`
}

func (m ChangeMap) validate() error {
	errs := []error{m.Wiring.validate()}
	for _, s := range m.Stores {
		if s.Name == "" || len(s.Types) == 0 {
			errs = append(errs, fmt.Errorf("map.stores entry %q needs name and types", s.Name))
		}
	}
	for _, l := range m.Layers {
		if l.Name == "" || len(l.Paths)+len(l.Suffixes) == 0 {
			errs = append(errs, fmt.Errorf("map.layers entry %q needs name and paths or suffixes", l.Name))
		}
	}
	return errors.Join(errs...)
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
