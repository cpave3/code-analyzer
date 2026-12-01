// Package engine opens a repository read-only, resolves revisions and
// indexes snapshots (commits or the working tree) and the changes between
// them, with a cache, for the scoring and defect commands.
package engine

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cameron/code-evaluator/internal/config"
	"github.com/cameron/code-evaluator/internal/gitsrc"
	"github.com/cameron/code-evaluator/internal/index"
	"github.com/cameron/code-evaluator/internal/lang"
)

// Options configures an Evaluator.
type Options struct {
	RepoPath string
	Config   *config.Config
	CacheDir string // "" = in-memory cache
	Langs    *lang.Registry
	// Untracked includes untracked, non-ignored files in worktree mode.
	Untracked bool
}

// Evaluator evaluates changes in one repository.
type Evaluator struct {
	opts    Options
	repo    *gitsrc.Repo
	cache   *index.Cache
	builder *index.Builder
	snaps   []*index.Snapshot // small LRU by commit
}

// New opens the repository and cache. The cache directory must not be inside
// the evaluated repository.
func New(opts Options) (*Evaluator, error) {
	repo, err := gitsrc.Open(opts.RepoPath)
	if err != nil {
		return nil, err
	}
	if opts.CacheDir != "" {
		abs, _ := filepath.Abs(opts.CacheDir)
		if rel, err := filepath.Rel(repo.Path, abs); err == nil && !strings.HasPrefix(rel, "..") {
			repo.Close()
			return nil, fmt.Errorf("cache directory %s is inside the evaluated repository; refusing to write there", opts.CacheDir)
		}
	}
	cache, err := index.OpenCache(opts.CacheDir)
	if err != nil {
		repo.Close()
		return nil, err
	}
	if opts.Config == nil {
		opts.Config = config.Default()
	}
	return &Evaluator{opts: opts, repo: repo, cache: cache,
		builder: &index.Builder{Repo: repo, Langs: opts.Langs, Config: opts.Config, Cache: cache}}, nil
}

// Close releases resources.
func (e *Evaluator) Close() {
	e.repo.Close()
	e.cache.Close()
}

// RepoPath is the resolved repository top level.
func (e *Evaluator) RepoPath() string { return e.repo.Path }

func (e *Evaluator) snapshot(commit string) (*index.Snapshot, error) {
	for _, s := range e.snaps {
		if s.Commit == commit {
			return s, nil
		}
	}
	var s *index.Snapshot
	var err error
	if commit == gitsrc.WorktreeRev {
		s, err = e.builder.Worktree(e.opts.Untracked)
	} else {
		s, err = e.builder.Commit(commit)
	}
	if err != nil {
		return nil, err
	}
	e.snaps = append(e.snaps, s)
	if len(e.snaps) > 3 {
		e.snaps = e.snaps[1:]
	}
	return s, nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
