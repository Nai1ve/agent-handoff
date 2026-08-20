package grok

import (
	"encoding/json"
	"testing"
)

func TestConvertChatHistory(t *testing.T) {
	history := []json.RawMessage{
		json.RawMessage(`{"type":"system","content":"rules"}`),
		json.RawMessage(`{"type":"user","content":[{"type":"text","text":"hello"}]}`),
		json.RawMessage(`{"type":"assistant","content":"hi"}`),
		json.RawMessage(`{"type":"tool_result","content":"result"}`),
		json.RawMessage(`{"type":"reasoning","content":null}`),
	}

	items, stats, err := ConvertChatHistory(history)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 || stats.SkippedRecords != 1 {
		t.Fatalf("unexpected conversion stats: %+v", stats)
	}
	var assistant codexMessage
	if err := json.Unmarshal(items[2], &assistant); err != nil {
		t.Fatal(err)
	}
	if assistant.Role != "assistant" || assistant.Content[0].Type != "output_text" {
		t.Fatalf("unexpected assistant item: %+v", assistant)
	}
}
