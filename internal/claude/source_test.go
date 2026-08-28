package claude

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent-handoff/internal/model"
)

func TestAdapterLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	data := `{"type":"user","sessionId":"session-1","cwd":"/tmp/project","uuid":"u-1","timestamp":"2026-08-28T00:00:00Z","message":{"role":"user","content":"hello"}}
{"type":"assistant","sessionId":"session-1","cwd":"/tmp/project","uuid":"a-1","timestamp":"2026-08-28T00:00:01Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"checking"},{"type":"tool_use","id":"call-1","name":"read_file","input":{"path":"README.md"}},{"type":"text","text":"done"}]}}
{"type":"user","sessionId":"session-1","cwd":"/tmp/project","uuid":"u-2","timestamp":"2026-08-28T00:00:02Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-1","is_error":false,"content":"file contents"}]}}
`
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	source, items, err := (Adapter{}).Load(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if source.Harness != model.AgentHarnessClaudeCodeCLI || source.ID != "session-1" || source.CWD != "/tmp/project" || source.RecordCount != 3 {
		t.Fatalf("unexpected source: %+v", source)
	}
	if len(items) != 5 || items[0].Role != model.RoleUser || items[1].Kind != model.ItemKindReasoning || items[2].ToolCall == nil || items[3].Kind != model.ItemKindMessage || items[4].ToolResult == nil {
		t.Fatalf("unexpected normalized items: %+v", items)
	}
	if items[2].ToolCall.Name != "read_file" || items[4].ToolResult.ToolCallID != "call-1" {
		t.Fatalf("structured tool data was not preserved: %+v %+v", items[2].ToolCall, items[4].ToolResult)
	}
	for index, item := range items {
		if item.Sequence != index+1 {
			t.Fatalf("unexpected sequence at %d: %d", index, item.Sequence)
		}
	}
}

func TestAdapterRejectsInvalidJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"user"}
{"type":"assistant"`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := (Adapter{}).Load(context.Background(), path); err == nil {
		t.Fatal("expected invalid JSONL error")
	}
}
