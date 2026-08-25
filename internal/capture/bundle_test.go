package capture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-handoff/internal/model"
)

func TestWriteBundle(t *testing.T) {
	dir := t.TempDir()
	manifest, err := WriteBundle(dir, model.SourceSession{
		ID:          "source-1",
		Harness:     model.AgentHarnessCodexDesktop,
		SessionPath: "/private/source.jsonl",
		RecordCount: 2,
	}, []json.RawMessage{
		json.RawMessage(`{"type":"message","role":"user"}`),
		json.RawMessage(`{"type":"message","role":"assistant"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Source.SessionPath != "" || manifest.Stats.InjectedItems != 2 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	for _, name := range []string{"response-items.jsonl", "manifest.json", "checksums.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	checksums, err := os.ReadFile(filepath.Join(dir, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(checksums), "response-items.jsonl") || !strings.Contains(string(checksums), "manifest.json") {
		t.Fatalf("checksums do not include bundle files: %s", checksums)
	}
}
