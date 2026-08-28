// Package claude reads Claude Code project session JSONL files.
package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/capture"
	"agent-handoff/internal/model"
)

type record struct {
	Type      string    `json:"type"`
	SessionID string    `json:"sessionId"`
	CWD       string    `json:"cwd"`
	UUID      string    `json:"uuid"`
	Timestamp time.Time `json:"timestamp,omitempty"`
	Message   message   `json:"message"`
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

var _ adapter.SourceAdapter = Adapter{}

// Adapter reads Claude Code session files into the common semantic model.
type Adapter struct{}

func (Adapter) AgentHarness() model.AgentHarness {
	return model.AgentHarnessClaudeCodeCLI
}

func (Adapter) Load(_ context.Context, sourcePath string) (model.SourceSession, []model.NormalizedItem, error) {
	records, err := capture.LoadItems(sourcePath)
	if err != nil {
		return model.SourceSession{}, nil, fmt.Errorf("read Claude Code session: %w", err)
	}
	if len(records) == 0 {
		return model.SourceSession{}, nil, fmt.Errorf("Claude Code session %q is empty", sourcePath)
	}
	items := make([]model.NormalizedItem, 0, len(records))
	var source model.SourceSession
	var startedAt, updatedAt time.Time
	for index, raw := range records {
		var value record
		if err := json.Unmarshal(raw, &value); err != nil {
			return model.SourceSession{}, nil, fmt.Errorf("decode Claude Code record %d: %w", index+1, err)
		}
		if source.ID == "" {
			source.ID = value.SessionID
			source.CWD = value.CWD
		}
		if value.Timestamp.After(updatedAt) {
			updatedAt = value.Timestamp
		}
		if startedAt.IsZero() || (!value.Timestamp.IsZero() && value.Timestamp.Before(startedAt)) {
			startedAt = value.Timestamp
		}
		items = append(items, normalizeRecord(value, index+1)...)
	}
	if source.ID == "" {
		return model.SourceSession{}, nil, fmt.Errorf("Claude Code session has no sessionId")
	}
	absolutePath, err := filepath.Abs(sourcePath)
	if err != nil {
		return model.SourceSession{}, nil, fmt.Errorf("resolve Claude Code session path: %w", err)
	}
	source.SchemaVersion = "1"
	source.Harness = (Adapter{}).AgentHarness()
	source.SessionPath = absolutePath
	source.StartedAt = startedAt
	source.UpdatedAt = updatedAt
	source.RecordCount = len(records)
	for index := range items {
		items[index].Sequence = index + 1
	}
	return source, items, nil
}

func normalizeRecord(value record, sourceLine int) []model.NormalizedItem {
	role := parseRole(value.Message.Role)
	if role == "" {
		switch value.Type {
		case "user":
			role = model.RoleUser
		case "assistant":
			role = model.RoleAssistant
		case "system":
			role = model.RoleSystem
		default:
			return nil
		}
	}
	blocks, isArray := contentBlocks(value.Message.Content)
	if !isArray {
		text, ok := scalarText(value.Message.Content)
		if !ok {
			return nil
		}
		return []model.NormalizedItem{newItem(value, sourceLine, model.ItemKindMessage, role, text)}
	}
	items := make([]model.NormalizedItem, 0, len(blocks))
	for blockIndex, block := range blocks {
		item := newItem(value, sourceLine, model.ItemKindMessage, role, "")
		item.ID = fmt.Sprintf("claude-record-%d-%d", sourceLine, blockIndex+1)
		switch block.Type {
		case "text":
			if block.Text == "" {
				continue
			}
			item.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: block.Text}}
		case "thinking":
			if block.Thinking == "" {
				continue
			}
			item.Kind = model.ItemKindReasoning
			item.Role = model.RoleAssistant
			item.Reasoning = &model.Reasoning{Summary: block.Thinking}
			item.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: block.Thinking}}
		case "tool_use":
			item.Kind = model.ItemKindToolCall
			item.Role = model.RoleAssistant
			item.ToolCallID = block.ID
			item.ToolName = block.Name
			item.ToolCall = &model.ToolCall{ID: block.ID, Name: block.Name, Arguments: append(json.RawMessage(nil), block.Input...)}
			item.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: formatToolCall(block.Name, block.Input)}}
		case "tool_result":
			text, ok := contentText(block.Content)
			if !ok {
				continue
			}
			item.Kind = model.ItemKindToolResult
			item.Role = model.RoleTool
			item.ToolCallID = block.ToolUseID
			item.ToolResult = &model.ToolResult{ToolCallID: block.ToolUseID, IsError: block.IsError, Content: []model.ContentPart{{Kind: model.ContentKindText, Text: text}}}
			item.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: text}}
		default:
			continue
		}
		items = append(items, item)
	}
	return items
}

func newItem(value record, sourceLine int, kind model.ItemKind, role model.Role, text string) model.NormalizedItem {
	item := model.NormalizedItem{
		ID:        fmt.Sprintf("claude-record-%d", sourceLine),
		Kind:      kind,
		Role:      role,
		Timestamp: value.Timestamp,
		Source: model.SourceRecordRef{
			RecordID:   value.UUID,
			RecordType: value.Type,
			Line:       sourceLine,
			Index:      sourceLine,
			Type:       value.Type,
			ID:         value.UUID,
		},
	}
	if text != "" {
		item.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: text}}
	}
	return item
}

func parseRole(value string) model.Role {
	switch value {
	case "system":
		return model.RoleSystem
	case "developer":
		return model.RoleDeveloper
	case "user":
		return model.RoleUser
	case "assistant":
		return model.RoleAssistant
	default:
		return ""
	}
}

func contentBlocks(raw json.RawMessage) ([]contentBlock, bool) {
	var blocks []contentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, false
	}
	return blocks, true
}

func scalarText(raw json.RawMessage) (string, bool) {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", false
	}
	return text, text != ""
}

func contentText(raw json.RawMessage) (string, bool) {
	if text, ok := scalarText(raw); ok {
		return text, true
	}
	blocks, ok := contentBlocks(raw)
	if !ok {
		return "", false
	}
	texts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			texts = append(texts, block.Text)
		}
	}
	return strings.Join(texts, "\n"), len(texts) > 0
}

func formatToolCall(name string, arguments json.RawMessage) string {
	if name == "" {
		name = "unknown"
	}
	args := strings.TrimSpace(string(arguments))
	if args == "" {
		args = "{}"
	}
	return name + "(" + args + ")"
}
