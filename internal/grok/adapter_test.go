package grok

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestAdapterLoad(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), []byte(`{"info":{"id":"grok-1","cwd":"/tmp/project"},"chat_format_version":1}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chat_history.jsonl"), []byte(`{"type":"user","content":"hello"}
{"type":"assistant","content":"world"}
{"type":"reasoning","content":null}
`), 0644); err != nil {
		t.Fatal(err)
	}
	source, items, err := (Adapter{}).Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if source.Harness != "grok-build" || source.ID != "grok-1" {
		t.Fatalf("unexpected source: %+v", source)
	}
	if source.HistoryMode != "1" {
		t.Fatalf("unexpected history mode: %q", source.HistoryMode)
	}
	if source.Machine.Hostname != "" || len(items) != 2 {
		t.Fatalf("unexpected source machine/items: %+v %d", source.Machine, len(items))
	}
}
