package grok

import (
	"encoding/json"
	"testing"

	"agent-handoff/internal/codex"
	"agent-handoff/internal/model"
)

func TestConvertChatHistory(t *testing.T) {
	history := []json.RawMessage{
		json.RawMessage(`{"type":"system","content":"rules"}`),
		json.RawMessage(`{"type":"user","content":[{"type":"text","text":"hello"}]}`),
		json.RawMessage(`{"type":"assistant","content":"hi"}`),
		json.RawMessage(`{"type":"tool_result","content":"result"}`),
		json.RawMessage(`{"type":"reasoning","content":null,"summary":[{"type":"summary_text","text":"thinking"}]}`),
		json.RawMessage(`{"type":"assistant","content":"","tool_calls":[{"name":"read_file","arguments":"{\"path\":\"README.md\"}"}]}`),
	}

	items, stats, err := ConvertChatHistory(history)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 6 || stats.SkippedRecords != 0 {
		t.Fatalf("unexpected conversion stats: %+v", stats)
	}
	var assistant struct {
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
		} `json:"content"`
	}
	if err := json.Unmarshal(items[2], &assistant); err != nil {
		t.Fatal(err)
	}
	if assistant.Role != "assistant" || assistant.Content[0].Type != "output_text" {
		t.Fatalf("unexpected assistant item: %+v", assistant)
	}
	normalized, _, err := NormalizeChatHistory(history)
	if err != nil {
		t.Fatal(err)
	}
	if normalized[4].Kind != model.ItemKindReasoning || normalized[5].Kind != model.ItemKindToolCall {
		t.Fatalf("expected reasoning and tool call items: %+v", normalized)
	}
}

func TestNormalizeAndRenderChatHistory(t *testing.T) {
	history := []json.RawMessage{
		json.RawMessage(`{"type":"system","content":"rules"}`),
		json.RawMessage(`{"type":"tool_result","content":"result"}`),
	}
	normalized, stats, err := NormalizeChatHistory(history)
	if err != nil {
		t.Fatal(err)
	}
	if len(normalized) != 2 || stats.ConvertedItems != 2 {
		t.Fatalf("unexpected normalized result: items=%+v stats=%+v", normalized, stats)
	}
	if normalized[1].Kind != model.ItemKindToolResult || normalized[1].Role != model.RoleTool {
		t.Fatalf("unexpected tool result: %+v", normalized[1])
	}
	rendered, err := codex.RenderItems(normalized)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered) != 2 || !json.Valid(rendered[1]) {
		t.Fatalf("unexpected rendered items: %s", rendered)
	}
}
