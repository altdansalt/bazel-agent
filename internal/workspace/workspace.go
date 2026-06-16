// Package workspace manages the git worktree and branch for a single agent
// run. It enforces the append-only discipline of the project: every file edit
// is a commit, and the only way to undo is git revert — never reset.
//
// git is the one host tool (besides gh) the harness is allowed to shell out
// to; everything else goes through Bazel.
package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// Workspace is a git worktree checked out on a dedicated run branch.
type Workspace struct {
	// Repo is the source (target) repository the worktree was created from.
	Repo string
	// Dir is the worktree directory the agent edits and runs bazel in.
	Dir string
	// Branch is the run branch created in Repo.
	Branch string
}

// Add creates a new worktree of repo at dir, on a fresh branch branchName based
// on baseRef. repo must be an existing git repository; dir must not yet exist.
func Add(ctx context.Context, repo, dir, branchName, baseRef string) (*Workspace, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if _, err := git(ctx, repo, "rev-parse", "--git-dir"); err != nil {
		return nil, fmt.Errorf("%s is not a git repository: %w", repo, err)
	}
	if _, err := git(ctx, repo, "worktree", "add", "-b", branchName, dir, baseRef); err != nil {
		return nil, fmt.Errorf("create worktree: %w", err)
	}
	return &Workspace{Repo: repo, Dir: dir, Branch: branchName}, nil
}

// Head returns the current commit hash of the worktree.
func (w *Workspace) Head(ctx context.Context) (string, error) {
	out, err := git(ctx, w.Dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// CommitAll stages every change in the worktree and commits it. It returns the
// new commit hash. If there is nothing to commit it returns ("", nil) so the
// caller can distinguish a no-op edit.
func (w *Workspace) CommitAll(ctx context.Context, message string) (string, error) {
	if _, err := git(ctx, w.Dir, "add", "-A"); err != nil {
		return "", fmt.Errorf("git add: %w", err)
	}
	// Anything staged?
	if _, err := git(ctx, w.Dir, "diff", "--cached", "--quiet"); err == nil {
		return "", nil // clean: nothing to commit
	}
	if _, err := git(ctx, w.Dir, "commit", "--no-verify", "-m", message); err != nil {
		return "", fmt.Errorf("git commit: %w", err)
	}
	return w.Head(ctx)
}

// Revert reverts the given commit, creating a new commit. This is the only undo
// mechanism the harness offers — there is deliberately no reset.
func (w *Workspace) Revert(ctx context.Context, commit, message string) (string, error) {
	if _, err := git(ctx, w.Dir, "revert", "--no-edit", "--no-commit", commit); err != nil {
		return "", fmt.Errorf("git revert: %w", err)
	}
	return w.CommitAll(ctx, message)
}

// git runs a git command in dir and returns combined stdout. On failure the
// error includes stderr.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
