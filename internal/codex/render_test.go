package codex

import (
	"encoding/json"
	"testing"

	"agent-handoff/internal/model"
)

func TestRenderItems(t *testing.T) {
	items, err := RenderItems([]model.NormalizedItem{
		{Kind: model.ItemKindMessage, Role: model.RoleSystem, Content: []model.ContentPart{{Type: "text", Text: "rules"}}},
		{Kind: model.ItemKindMessage, Role: model.RoleAssistant, Content: []model.ContentPart{{Type: "text", Text: "answer"}}},
		{Kind: model.ItemKindToolResult, Role: model.RoleTool, Content: []model.ContentPart{{Type: "text", Text: "result"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	var decoded struct {
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(items[0], &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Role != "developer" || decoded.Content[0].Type != "input_text" {
		t.Fatalf("unexpected system rendering: %+v", decoded)
	}
	if err := json.Unmarshal(items[2], &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Role != "user" || decoded.Content[0].Text != "[Imported tool result]\nresult" {
		t.Fatalf("unexpected tool rendering: %+v", decoded)
	}
}

func TestRenderItemsRejectsUnsupportedItem(t *testing.T) {
	_, err := RenderItems([]model.NormalizedItem{{Role: model.RoleTool, Content: []model.ContentPart{{Type: "text", Text: "tool"}}}})
	if err == nil {
		t.Fatal("expected unsupported role error")
	}
}
