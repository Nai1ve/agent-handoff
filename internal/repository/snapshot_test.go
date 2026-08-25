package repository

import (
	"context"
	"os"
	"testing"
)

func TestSnapshotCurrentRepository(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := Snapshot(context.Background(), cwd)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Root == "" || snapshot.Commit == "" {
		t.Fatalf("missing repository identity: %+v", snapshot)
	}
}
