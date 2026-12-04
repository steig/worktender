package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/steig/worktender/internal/gitx"
	"github.com/steig/worktender/internal/roles"
	"github.com/steig/worktender/internal/safetext"
)

// errWIPCap marks a refusal that every later start would meet too, so factory
// can tell it from a refusal that belongs to one issue.
var errWIPCap = errors.New("WIP cap")

// openWorktrees is every linked worktree of every repository that is an
// immediate child of one of roots, sorted by path.
//
// Read from git rather than herdr: a worktree made by hand has no workspace,
// and a cap that cannot see it lets the next one through. Anything that cannot
// be read is an error for the same reason.
func openWorktrees(roots []string) ([]gitx.Worktree, error) {
	// Keyed by path: a sibling worktree is itself a child of the root, and
	// lists the same checkouts its main one does.
	open := map[string]gitx.Worktree{}
	for _, root := range roots {
		dir, err := roles.ExpandDir(root, "")
		if err != nil {
			return nil, err
		}
		children, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("open_roots: %w", err)
		}
		for _, child := range children {
			repo := filepath.Join(dir, child.Name())
			if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
				if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
					continue
				}
				return nil, fmt.Errorf("open_roots: %w", err)
			}
			list, err := gitx.Worktrees(repo)
			if err != nil {
				// git ran and refused this directory, which a retry will not
				// change: somebody has to remove or repair it.
				var exit *exec.ExitError
				if errors.As(err, &exit) {
					return nil, withCode(exitNeedsHuman, fmt.Errorf("%w: cannot count the worktrees of %s; remove or repair it: %s",
						errWIPCap, safetext.Escape(repo), safetext.Escape(strings.TrimSpace(string(exit.Stderr)))))
				}
				return nil, fmt.Errorf("count open worktrees: %w", err)
			}
			for _, w := range list {
				if w.IsLinked {
					open[w.Path] = w
				}
			}
		}
	}
	all := make([]gitx.Worktree, 0, len(open))
	for _, w := range open {
		all = append(all, w)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Path < all[j].Path })
	return all, nil
}

// checkWIPCap refuses when max_open linked worktrees are already open.
func checkWIPCap(config *roles.Config) error {
	if config == nil || config.MaxOpen == 0 {
		return nil
	}
	open, err := openWorktrees(config.OpenRoots)
	if err != nil {
		return err
	}
	if len(open) < config.MaxOpen {
		return nil
	}
	var list strings.Builder
	for _, w := range open {
		branch := w.Branch
		if branch == "" {
			branch = "detached"
		}
		fmt.Fprintf(&list, "\n  %s (%s)", safetext.Escape(w.Path), safetext.Escape(branch))
	}
	return withCode(exitNeedsHuman, fmt.Errorf("%w: %d worktrees open and max_open is %d in %s; remove one or raise max_open:%s",
		errWIPCap, len(open), config.MaxOpen, config.Path, list.String()))
}
