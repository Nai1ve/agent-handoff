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

func TestAdapterLoadPreservesStructuredToolData(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "summary.json"), []byte(`{"info":{"id":"grok-1","cwd":"/tmp/project"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	history := `{"type":"assistant","tool_calls":[{"id":"call-1","name":"read_file","arguments":{"path":"README.md"}}]}
{"type":"tool_result","tool_call_id":"call-1","is_error":true,"content":"missing"}
{"type":"reasoning","summary":[{"type":"summary_text","text":"checking"}]}
`
	if err := os.WriteFile(filepath.Join(dir, "chat_history.jsonl"), []byte(history), 0644); err != nil {
		t.Fatal(err)
	}
	_, items, err := (Adapter{}).Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].ToolCall == nil || items[1].ToolResult == nil || items[2].Reasoning == nil {
		t.Fatalf("structured Grok data was not preserved: %+v", items)
	}
	if items[0].ToolCall.ID != "call-1" || items[1].ToolResult.ToolCallID != "call-1" || !items[1].ToolResult.IsError {
		t.Fatalf("unexpected structured Grok data: %+v", items)
	}
}
