package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/combined"
	"github.com/cameron/code-evaluator/internal/memlimit"
	"github.com/cameron/code-evaluator/internal/scorev2"
	"github.com/cameron/code-evaluator/internal/transcript"
)

// exitTooLarge is the exit code of a change that was not analysed because it
// is past a limit or the analysis reached its memory budget: neither a pass
// nor a failure. The hooks let it through and say so.
const exitTooLarge = 5

// overLimit says that a change is past the configured limits (nil when it is
// not). Only files in scope that have a parse result count: the others cost
// next to nothing.
func (a analysis) overLimit(cs *change.Set) *combined.Skip {
	files, lines := 0, 0
	for _, f := range cs.Files {
		if f.Supported && a.scope.Match(f.Path) {
			files++
			lines += f.Added + f.Deleted
		}
	}
	over := func(n int, what string, limit int, key string) *combined.Skip {
		return &combined.Skip{Reason: combined.TooLarge, Message: fmt.Sprintf(
			"change too large to analyse: %d changed source %s (the limit is %d, limits.%s in the configuration). Analyse part of it with --path, or raise the limit.", n, what, limit, key)}
	}
	if limit := a.cfg.Limits.Files(); files > limit {
		return over(files, "files", limit, "maxFiles")
	}
	if limit := a.cfg.Limits.Lines(); lines > limit {
		return over(lines, "lines", limit, "maxLines")
	}
	return nil
}

// defaultMemoryMB is the memory budget of a command, in MB.
const defaultMemoryMB = 2048

// memoryBudget is CODEEVAL_MAX_MEMORY in bytes, or the default (0: none).
func memoryBudget() (int64, error) {
	v := os.Getenv("CODEEVAL_MAX_MEMORY")
	if v == "" {
		return defaultMemoryMB << 20, nil
	}
	mb, err := strconv.ParseInt(v, 10, 32)
	if err != nil || mb < 0 {
		return 0, fmt.Errorf("CODEEVAL_MAX_MEMORY must be a number of MB, 0 for no limit: %q", v)
	}
	return mb << 20, nil
}

// watchMemory ends the process, with the code report returns, when it goes
// over its memory budget.
func watchMemory(limit int64, report func(*combined.Skip) int) (stop func()) {
	if limit == 0 {
		return func() {}
	}
	return memlimit.Watch(limit, func(used int64) {
		os.Exit(report(&combined.Skip{Reason: combined.Memory, Message: fmt.Sprintf(
			"too large to analyse: the work reached %d MB of memory (the limit is %d MB, CODEEVAL_MAX_MEMORY). Narrow it with --path or exclude files in the configuration, or raise the limit.", used>>20, limit>>20)}))
	})
}

// notAnalysed reports why there is no analysis: the change was skipped, or an
// error.
func (c *common) notAnalysed(err error, stdout, stderr io.Writer) int {
	var why *combined.Skip
	if errors.As(err, &why) {
		return c.skipped(why, stdout, stderr)
	}
	return fail(stderr, err)
}

// skipped reports a change that was not analysed, and why.
func (c *common) skipped(why *combined.Skip, stdout, stderr io.Writer) int {
	repo, _ := filepath.Abs(c.repo)
	r := combined.Skipped(filepath.Base(repo), why)
	var md bytes.Buffer
	combined.WriteMarkdown(&md, r, 0, 0, 0)
	if code := c.emit(r, md.Bytes(), stdout, stderr); code != 0 {
		return code
	}
	fmt.Fprintln(stderr, "codeeval: skipped:", why.Message)
	if why.Reason == combined.NoEdits {
		return 0
	}
	return exitTooLarge
}

// editedIn narrows a scope to the files a transcript shows being edited; with
// none, there is nothing to analyse.
func editedIn(scope scorev2.Scope, path, root string) (scorev2.Scope, error) {
	edited, err := transcript.Edited(path, root)
	if err != nil {
		return scope, fmt.Errorf("--transcript: %w", err)
	}
	edited = slices.DeleteFunc(edited, func(p string) bool { return !scope.Match(p) })
	if len(edited) == 0 {
		return scope, &combined.Skip{Reason: combined.NoEdits, Message: "the transcript shows no edit to a file in scope"}
	}
	return scorev2.Scope{Paths: edited}, nil
}
