package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRegisterProjectForThread(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	state := []byte(`{
  "local-projects": {},
  "project-order": [],
  "electron-saved-workspace-roots": [],
  "thread-project-assignments": {}
}`)
	if err := os.WriteFile(statePath, state, 0644); err != nil {
		t.Fatal(err)
	}

	first, err := registerProjectAt(statePath, "/tmp/example-project", "thread-1")
	if err != nil {
		t.Fatal(err)
	}
	if !first.Registered || first.ID == "" {
		t.Fatalf("unexpected registration: %+v", first)
	}
	if _, err := os.Stat(first.BackupPath); err != nil {
		t.Fatalf("expected backup: %v", err)
	}

	second, err := registerProjectAt(statePath, "/tmp/example-project", "thread-2")
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("expected project id reuse, got %q and %q", first.ID, second.ID)
	}

	data, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	assignments := decoded["thread-project-assignments"].(map[string]any)
	if assignments["thread-2"].(map[string]any)["projectId"] != first.ID {
		t.Fatalf("thread assignment was not persisted: %#v", assignments)
	}
}

func TestRegisterProjectRejectsMissingState(t *testing.T) {
	_, err := registerProjectAt(filepath.Join(t.TempDir(), "missing.json"), "/tmp/example-project", "thread-1")
	if err == nil {
		t.Fatal("expected missing state error")
	}
}
