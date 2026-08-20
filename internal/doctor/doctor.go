package doctor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"agent-handoff/internal/codex"
)

type Report struct {
	WorkingDirectory string     `json:"working_directory"`
	RepositoryRoot   string     `json:"repository_root,omitempty"`
	GoVersion        string     `json:"go_version"`
	OS               string     `json:"os"`
	Arch             string     `json:"arch"`
	Git              Dependency `json:"git"`
	Codex            Dependency `json:"codex"`
	Errors           []string   `json:"errors,omitempty"`
}

type Dependency struct {
	Available bool   `json:"available"`
	Path      string `json:"path,omitempty"`
}

func Collect(ctx context.Context, dir string) Report {
	if dir == "" {
		dir, _ = os.Getwd()
	}

	workingDirectory, err := filepath.Abs(dir)
	if err != nil {
		workingDirectory = dir
	}

	report := Report{
		WorkingDirectory: workingDirectory,
		GoVersion:        runtime.Version(),
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		Git:              findDependency("git"),
		Codex:            findCodexDependency(),
	}

	if report.Git.Available {
		report.RepositoryRoot, err = gitRoot(ctx, workingDirectory)
		if err != nil {
			report.Errors = append(report.Errors, "not inside a Git repository")
		}
	} else {
		report.Errors = append(report.Errors, "git executable not found")
	}
	if !report.Codex.Available {
		report.Errors = append(report.Errors, "codex executable not found; open Codex Desktop or set CODEX_PATH=/path/to/codex")
	}

	return report
}

func findCodexDependency() Dependency {
	path, err := codex.ResolvePath()
	if err != nil {
		return Dependency{}
	}
	return Dependency{Available: true, Path: path}
}

func findDependency(name string) Dependency {
	path, err := exec.LookPath(name)
	if err != nil {
		return Dependency{}
	}
	return Dependency{Available: true, Path: path}
}

func gitRoot(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}
