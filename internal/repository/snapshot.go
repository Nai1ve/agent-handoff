package repository

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"agent-handoff/internal/model"
)

// Snapshot reads only bounded Git metadata needed to associate code state with
// a handoff. It does not enumerate or copy repository files.
func Snapshot(ctx context.Context, cwd string) (model.RepositorySnapshot, error) {
	root, err := gitOutput(ctx, cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return model.RepositorySnapshot{}, fmt.Errorf("find repository root: %w", err)
	}
	commit, err := gitOutput(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return model.RepositorySnapshot{}, fmt.Errorf("read repository commit: %w", err)
	}
	branch, _ := gitOutput(ctx, root, "branch", "--show-current")
	remote, _ := gitOutput(ctx, root, "remote", "get-url", "origin")
	status, _ := gitOutput(ctx, root, "status", "--porcelain")
	return model.RepositorySnapshot{
		Root:   root,
		Commit: commit,
		Branch: branch,
		Remote: remote,
		Dirty:  strings.TrimSpace(status) != "",
	}, nil
}

func gitOutput(ctx context.Context, cwd string, args ...string) (string, error) {
	commandArgs := append([]string{"-C", cwd}, args...)
	output, err := exec.CommandContext(ctx, "git", commandArgs...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
