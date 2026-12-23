package main

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"

	"github.com/cameron/code-evaluator/internal/change"
	"github.com/cameron/code-evaluator/internal/combined"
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

// skipped reports a change that was not analysed, and why.
func (c *common) skipped(repo string, why *combined.Skip, stdout, stderr io.Writer) int {
	r := combined.Skipped(filepath.Base(repo), why)
	var md bytes.Buffer
	combined.WriteMarkdown(&md, r, 0, 0, 0)
	if code := c.emit(r, md.Bytes(), stdout, stderr); code != 0 {
		return code
	}
	fmt.Fprintln(stderr, "codeeval: skipped:", why.Message)
	return exitTooLarge
}
