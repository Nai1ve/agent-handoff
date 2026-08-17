package doctor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestCollectFindsRepositoryRoot(t *testing.T) {
	t.Parallel()

	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	report := Collect(context.Background(), workingDirectory)
	if !report.Git.Available {
		t.Fatal("expected git to be available")
	}
	if report.RepositoryRoot == "" {
		t.Fatal("expected repository root")
	}
	if filepath.Base(report.RepositoryRoot) != "agent-handoff" {
		t.Fatalf("unexpected repository root: %s", report.RepositoryRoot)
	}
}

func TestCollectUsesAbsoluteWorkingDirectory(t *testing.T) {
	t.Parallel()

	report := Collect(context.Background(), ".")
	if !filepath.IsAbs(report.WorkingDirectory) {
		t.Fatalf("expected absolute working directory, got %q", report.WorkingDirectory)
	}
}
