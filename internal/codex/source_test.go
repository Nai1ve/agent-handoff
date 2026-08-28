package codex

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"agent-handoff/internal/model"
)

func TestAdapterLoadBundle(t *testing.T) {
	dir := t.TempDir()
	itemsPath := filepath.Join(dir, "response-items.jsonl")
	data := `{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}
{"type":"message","role":"assistant","content":[{"type":"output_text","text":"world"}]}
{"type":"custom_tool_call","call_id":"call-1","name":"read_file","input":{"path":"README.md"}}
{"type":"custom_tool_call_output","call_id":"call-1","output":"file contents"}
{"type":"reasoning","summary":[{"type":"summary_text","text":"checking"}]}
`
	if err := os.WriteFile(itemsPath, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}

	source, items, err := (Adapter{}).Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if source.Harness != model.AgentHarnessCodexDesktop || source.RecordCount != 5 || len(items) != 5 {
		t.Fatalf("unexpected source/items: %+v %d", source, len(items))
	}
	if items[0].Role != "user" || items[1].Role != "assistant" {
		t.Fatalf("unexpected message roles: %+v", items[:2])
	}
	if items[2].Kind != "tool_call" || items[2].ToolName != "read_file" {
		t.Fatalf("unexpected tool call: %+v", items[2])
	}
	if items[2].ToolCall == nil || string(items[2].ToolCall.Arguments) != `{"path":"README.md"}` {
		t.Fatalf("structured tool call was not preserved: %+v", items[2].ToolCall)
	}
	if items[3].Kind != "tool_result" || items[3].ToolCallID != "call-1" {
		t.Fatalf("unexpected tool output: %+v", items[3])
	}
	if items[3].ToolResult == nil || items[3].ToolResult.ToolCallID != "call-1" {
		t.Fatalf("structured tool result was not preserved: %+v", items[3].ToolResult)
	}
	if items[4].Kind != "reasoning" {
		t.Fatalf("unexpected reasoning: %+v", items[4])
	}
	if items[4].Reasoning == nil || items[4].Reasoning.Summary != "checking" {
		t.Fatalf("structured reasoning was not preserved: %+v", items[4].Reasoning)
	}
}

func TestAdapterLoadRolloutSkipsMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-test.jsonl")
	data := `{"timestamp":"2026-08-21T00:00:00Z","type":"session_meta","payload":{"id":"thread-1","session_id":"session-1","cwd":"/tmp/project","originator":"Codex CLI"}}
{"timestamp":"2026-08-21T00:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"duplicate metadata"}}
{"timestamp":"2026-08-21T00:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"continue"}]}}
`
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}

	source, items, err := (Adapter{}).Load(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if source.ID != "thread-1" || source.CWD != "/tmp/project" || source.Harness != model.AgentHarnessCodexCLI || len(items) != 1 {
		t.Fatalf("unexpected rollout source/items: %+v %d", source, len(items))
	}
}
