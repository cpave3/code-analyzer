// Package workflow reconstructs the splits of LEG-727 (cpave3/legato#506,
// commit 8c69c1e2) with only what they touch.
package workflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Store finds what was recorded of an agent.
type Store struct{ executions map[string]string }

// SlotMain is a task's main slot.
const SlotMain = "main"

// LatestManagedHooksExecution is the newest execution of a slot.
func (s *Store) LatestManagedHooksExecution(_ context.Context, taskID, slot string) (string, error) {
	id, ok := s.executions[taskID+"/"+slot]
	if !ok {
		return "", errors.New("no execution")
	}
	return id, nil
}

// SpawnOptions are what an agent is started with.
type SpawnOptions struct {
	HooksOff  []string
	Resources []string
}

func keepHookOffs(_ context.Context, _ *Store, executionID string, opt *SpawnOptions) {
	opt.HooksOff = append(opt.HooksOff, executionID)
}

// Step is a resolved workflow step.
type Step struct {
	With  map[string]any
	offs  []string
	isOff bool
}

func workflowString(with map[string]any, key string, required bool) (string, error) {
	text, ok := with[key].(string)
	if required && !ok {
		return "", fmt.Errorf("%s is required", key)
	}
	return text, nil
}

func (s Step) hookOffs() ([]string, error) {
	if s.isOff && len(s.offs) == 0 {
		return nil, errors.New("hooks_off names nothing")
	}
	return s.offs, nil
}

// Definition is a workflow's file.
type Definition struct {
	Name  string
	Off   []string
	Hooks bool
	Steps []Step
}

const hooksOffInvalid = "must be all or a list of names"

func hooksOffValid(names []string) bool { return len(names) > 0 }

func (d *Definition) reservedNameProblem() error {
	if strings.HasPrefix(d.Name, "legato-") {
		return errors.New("legato- is reserved")
	}
	return nil
}

// Field is one field of a step.
type Field struct {
	Name, Kind string
	Checked    bool
}

type schemaObject map[string]any

func gateOptionsValid(value any) bool { return value != nil }
func labelsValid(value any) bool      { return value != nil }
func hasExpression(text string) bool  { return strings.Contains(text, "${{") }

func taskCondition(value any) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", errors.New("not a condition")
	}
	return text, nil
}

// ResumeAuthor is the options an author is resumed with.
func ResumeAuthor(ctx context.Context, db *Store, taskID string, resources []string) SpawnOptions {
	var opts SpawnOptions
	opts.Resources = resources
	// The hooks turned off for the agent it resumes stay off.
	keepSlotHookOffs(ctx, db, taskID, &opts)
	return opts
}

// Start starts a step's agent.
func (step Step) Start(repo string) (string, error) {
	engram, hooksOff, err := step.agentExtras()
	if err != nil {
		return "", err
	}
	return fmt.Sprint(repo, engram, hooksOff), nil
}

// StartOnTask starts a step's agent on a task.
func (step Step) StartOnTask(taskID string) (string, error) {
	engram, hooksOff, err := step.agentExtras()
	if err != nil {
		return "", err
	}
	return fmt.Sprint(taskID, hooksOff, engram), nil
}

// Problems are what is wrong with a definition.
func (d *Definition) Problems() []string {
	var out []string
	add := func(path string, err error) { out = append(out, path+": "+err.Error()) }
	for _, checked := range []struct {
		path string
		err  error
	}{{"managed_hooks.off", d.hooksOffProblem()}, {"name", d.reservedNameProblem()}} {
		if checked.err != nil {
			add(checked.path, checked.err)
		}
	}
	if len(d.Steps) == 0 {
		add("steps", fmt.Errorf("at least one step is required"))
	}
	return out
}

// Accepts says whether a field takes a value.
func (f Field) Accepts(value any) bool {
	text, isText := value.(string)
	switch f.Kind {
	case "column":
		return isText && strings.TrimSpace(text) != ""
	case "json":
		return isText && hasExpression(text) || f.acceptsJSON(value)
	default:
		return isText
	}
}

// Schema is a field's JSON schema.
func Schema(field Field) schemaObject {
	var value schemaObject
	switch field.Kind {
	case "json":
		value = schemaObject{}
	case "task":
		value = taskSchema(field)
	case "macro":
		value = schemaObject{"type": "string", "minLength": 1}
	}
	return value
}

// keepSlotHookOffs is keepHookOffs from the newest agent of a task's main
// slot, running or not.
func keepSlotHookOffs(ctx context.Context, db *Store, taskID string, opt *SpawnOptions) {
	if executionID, err := db.LatestManagedHooksExecution(ctx, taskID, SlotMain); err == nil {
		keepHookOffs(ctx, db, executionID, opt)
	}
}

// agentExtras are the engram and the managed hook offs of the agent a step
// starts.
func (s Step) agentExtras() (engram string, hooksOff []string, err error) {
	if engram, err = workflowString(s.With, "engram", false); err != nil {
		return "", nil, err
	}
	hooksOff, err = s.hookOffs()
	return engram, hooksOff, err
}

// hooksOffProblem is what is wrong with the workflow's managed hooks.
func (d *Definition) hooksOffProblem() error {
	if !d.Hooks || hooksOffValid(d.Off) {
		return nil
	}
	return fmt.Errorf("managed_hooks off %s", hooksOffInvalid)
}

// acceptsJSON is Accepts for a JSON field's literal value.
func (f Field) acceptsJSON(value any) bool {
	switch {
	case f.Name == "options" && f.Checked:
		return gateOptionsValid(value)
	case f.Name == "where" && f.Checked:
		_, err := taskCondition(value)
		return err == nil
	case f.Name == "labels" && f.Checked:
		return labelsValid(value)
	}
	return true
}

// taskSchema is a task reference.
func taskSchema(field Field) schemaObject {
	value := schemaObject{"type": "string"}
	if field.Checked {
		// Only where the engine checks it at load is a task a whole
		// reference; elsewhere an earlier step's task output is one too.
		value["pattern"] = `^\$\{\{\s*workflow\.(task|inputs\.[^.}\s]+)\s*\}\}$`
	}
	return value
}
