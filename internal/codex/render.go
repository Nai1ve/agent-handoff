package codex

import (
	"encoding/json"
	"fmt"
	"strings"

	"agent-handoff/internal/model"
)

type message struct {
	Type    string    `json:"type"`
	Role    string    `json:"role"`
	Content []content `json:"content"`
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// RenderItems converts the common semantic representation into Codex
// Responses message items. Unsupported semantic roles fail explicitly so a
// handoff cannot silently lose context.
func RenderItems(items []model.NormalizedItem) ([]json.RawMessage, error) {
	result := make([]json.RawMessage, 0, len(items))
	for index, item := range items {
		text := itemText(item)
		role := string(item.Role)
		if item.Kind == model.ItemKindToolResult {
			role = "user"
			text = "[Imported tool result]\n" + text
		}
		if role == string(model.RoleSystem) || role == string(model.RoleDeveloper) {
			role = "developer"
		}
		if text == "" || (role != "user" && role != "assistant" && role != "developer") {
			return nil, fmt.Errorf("normalized item %d cannot be rendered for Codex", index+1)
		}
		itemData, err := json.Marshal(message{
			Type:    "message",
			Role:    role,
			Content: []content{{Type: contentType(role), Text: text}},
		})
		if err != nil {
			return nil, fmt.Errorf("encode Codex item %d: %w", index+1, err)
		}
		result = append(result, itemData)
	}
	return result, nil
}

func contentText(parts []model.ContentPart) string {
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.Kind == model.ContentKindText && part.Text != "" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func itemText(item model.NormalizedItem) string {
	if text := contentText(item.Content); text != "" {
		return text
	}
	if item.ToolCall != nil {
		arguments := strings.TrimSpace(string(item.ToolCall.Arguments))
		if arguments == "" {
			arguments = "{}"
		}
		name := item.ToolCall.Name
		if name == "" {
			name = "unknown"
		}
		return name + "(" + arguments + ")"
	}
	if item.ToolResult != nil {
		return contentText(item.ToolResult.Content)
	}
	if item.Reasoning != nil {
		return item.Reasoning.Summary
	}
	return ""
}

func contentType(role string) string {
	if role == "assistant" {
		return "output_text"
	}
	return "input_text"
}
