package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/capture"
	"agent-handoff/internal/model"
)

type rolloutEnvelope struct {
	Type      string          `json:"type"`
	Timestamp time.Time       `json:"timestamp,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type sessionMetadata struct {
	ID          string `json:"id"`
	SessionID   string `json:"session_id"`
	CWD         string `json:"cwd"`
	HistoryMode string `json:"history_mode"`
	Originator  string `json:"originator"`
	Source      string `json:"source"`
}

type codexMessage struct {
	Type    string          `json:"type"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type codexToolCall struct {
	Type      string          `json:"type"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type codexToolOutput struct {
	Type   string          `json:"type"`
	CallID string          `json:"call_id"`
	Output json.RawMessage `json:"output"`
}

type codexReasoning struct {
	Type    string          `json:"type"`
	Summary json.RawMessage `json:"summary"`
}

var _ adapter.SourceAdapter = Adapter{}

// Load reads a Codex response-items bundle or rollout JSONL file and converts
// its portable response items into the common semantic model.
func (Adapter) Load(_ context.Context, sourcePath string) (model.SourceSession, []model.NormalizedItem, error) {
	absolutePath, records, err := loadSourceRecords(sourcePath)
	if err != nil {
		return model.SourceSession{}, nil, err
	}
	metadata, items, sourceRecords, startedAt, updatedAt := normalizeSourceRecords(records)
	if len(items) == 0 {
		return model.SourceSession{}, nil, fmt.Errorf("Codex source %q has no response items", sourcePath)
	}
	if metadata.ID == "" {
		metadata.ID = metadata.SessionID
	}
	if metadata.ID == "" {
		metadata.ID = strings.TrimSuffix(filepath.Base(absolutePath), filepath.Ext(absolutePath))
	}
	return model.SourceSession{
		SchemaVersion: "1",
		ID:            metadata.ID,
		Harness:       sourceHarness(metadata),
		SessionPath:   absolutePath,
		CWD:           metadata.CWD,
		HistoryMode:   metadata.HistoryMode,
		StartedAt:     startedAt,
		UpdatedAt:     updatedAt,
		RecordCount:   sourceRecords,
	}, items, nil
}

func loadSourceRecords(sourcePath string) (string, []json.RawMessage, error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return "", nil, fmt.Errorf("stat Codex source: %w", err)
	}
	path := sourcePath
	if info.IsDir() {
		path = filepath.Join(sourcePath, "response-items.jsonl")
		if _, err := os.Stat(path); err != nil {
			return "", nil, fmt.Errorf("Codex bundle has no response-items.jsonl: %w", err)
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", nil, fmt.Errorf("resolve Codex source path: %w", err)
	}
	records, err := capture.LoadItems(abs)
	if err != nil {
		return "", nil, fmt.Errorf("read Codex source: %w", err)
	}
	return abs, records, nil
}

func normalizeSourceRecords(records []json.RawMessage) (sessionMetadata, []model.NormalizedItem, int, time.Time, time.Time) {
	var metadata sessionMetadata
	items := make([]model.NormalizedItem, 0, len(records))
	sourceRecords := 0
	var startedAt, updatedAt time.Time
	for index, raw := range records {
		var envelope rolloutEnvelope
		if err := json.Unmarshal(raw, &envelope); err != nil {
			continue
		}
		if envelope.Timestamp.After(updatedAt) {
			updatedAt = envelope.Timestamp
		}
		if startedAt.IsZero() || (!envelope.Timestamp.IsZero() && envelope.Timestamp.Before(startedAt)) {
			startedAt = envelope.Timestamp
		}

		payload := raw
		sourceType := envelope.Type
		switch envelope.Type {
		case "session_meta":
			var value sessionMetadata
			if json.Unmarshal(envelope.Payload, &value) == nil {
				mergeSessionMetadata(&metadata, value)
			}
			continue
		case "response_item":
			payload = envelope.Payload
			sourceType = responseItemType(payload)
		case "event_msg", "turn_context", "world_state", "compacted", "task_started", "task_complete":
			continue
		}

		sourceRecords++
		item, ok := normalizeResponseItem(payload, index+1, sourceType)
		if !ok {
			continue
		}
		item.Sequence = len(items) + 1
		item.Timestamp = envelope.Timestamp
		items = append(items, item)
	}
	return metadata, items, sourceRecords, startedAt, updatedAt
}

func mergeSessionMetadata(target *sessionMetadata, value sessionMetadata) {
	if value.ID != "" {
		target.ID = value.ID
	}
	if value.SessionID != "" {
		target.SessionID = value.SessionID
	}
	if value.CWD != "" {
		target.CWD = value.CWD
	}
	if value.HistoryMode != "" {
		target.HistoryMode = value.HistoryMode
	}
	if value.Originator != "" {
		target.Originator = value.Originator
	}
	if value.Source != "" {
		target.Source = value.Source
	}
}

func sourceHarness(metadata sessionMetadata) model.AgentHarness {
	identity := strings.ToLower(metadata.Originator + " " + metadata.Source)
	if strings.Contains(identity, "cli") {
		return model.AgentHarnessCodexCLI
	}
	return model.AgentHarnessCodexDesktop
}

func responseItemType(raw json.RawMessage) string {
	var value struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &value); err != nil || value.Type == "" {
		return "response_item"
	}
	return value.Type
}

func normalizeResponseItem(raw json.RawMessage, sourceIndex int, sourceType string) (model.NormalizedItem, bool) {
	var header struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return model.NormalizedItem{}, false
	}
	if sourceType == "" {
		sourceType = header.Type
	}
	base := model.NormalizedItem{
		ID:     fmt.Sprintf("codex-record-%d", sourceIndex),
		Kind:   model.ItemKindEvent,
		Source: model.SourceRecordRef{Index: sourceIndex, Line: sourceIndex, RecordType: sourceType, Type: sourceType},
	}

	switch header.Type {
	case "message":
		var message codexMessage
		if json.Unmarshal(raw, &message) != nil {
			return model.NormalizedItem{}, false
		}
		text, ok := codexText(message.Content)
		if !ok {
			return model.NormalizedItem{}, false
		}
		role := parseRole(message.Role)
		if role == "" {
			return model.NormalizedItem{}, false
		}
		base.Kind = model.ItemKindMessage
		base.Role = role
		base.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: text}}
		return base, true
	case "custom_tool_call":
		var call codexToolCall
		if json.Unmarshal(raw, &call) != nil {
			return model.NormalizedItem{}, false
		}
		arguments := call.Input
		if len(arguments) == 0 {
			arguments = call.Arguments
		}
		text := call.Name + "(" + strings.TrimSpace(string(arguments)) + ")"
		if call.Name == "" {
			text = "custom_tool_call(" + strings.TrimSpace(string(arguments)) + ")"
		}
		base.Kind = model.ItemKindToolCall
		base.Role = model.RoleAssistant
		base.ToolCallID = call.CallID
		base.ToolName = call.Name
		base.ToolCall = &model.ToolCall{ID: call.CallID, Name: call.Name, Arguments: append(json.RawMessage(nil), arguments...)}
		base.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: text}}
		return base, true
	case "custom_tool_call_output":
		var output codexToolOutput
		if json.Unmarshal(raw, &output) != nil {
			return model.NormalizedItem{}, false
		}
		text, ok := codexText(output.Output)
		if !ok {
			return model.NormalizedItem{}, false
		}
		base.Kind = model.ItemKindToolResult
		base.Role = model.RoleTool
		base.ToolCallID = output.CallID
		base.ToolResult = &model.ToolResult{
			ToolCallID: output.CallID,
			Content:    []model.ContentPart{{Kind: model.ContentKindText, Text: text}},
		}
		base.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: text}}
		return base, true
	case "reasoning":
		var reasoning codexReasoning
		if json.Unmarshal(raw, &reasoning) != nil {
			return model.NormalizedItem{}, false
		}
		text, ok := codexText(reasoning.Summary)
		if !ok {
			return model.NormalizedItem{}, false
		}
		base.Kind = model.ItemKindReasoning
		base.Role = model.RoleAssistant
		base.Reasoning = &model.Reasoning{Summary: text}
		base.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: text}}
		return base, true
	default:
		// Keep unknown response items as auditable text in the MVP. The raw
		// source path in SourceSession remains the lossless fallback.
		base.Role = model.RoleUser
		base.Content = []model.ContentPart{{Kind: model.ContentKindText, Text: "[Imported Codex event]\n" + string(raw)}}
		return base, true
	}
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

func codexText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, text != ""
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		texts := make([]string, 0, len(parts))
		for _, part := range parts {
			if part.Text != "" {
				texts = append(texts, part.Text)
			}
		}
		if len(texts) > 0 {
			return strings.Join(texts, "\n"), true
		}
	}
	var value any
	if json.Unmarshal(raw, &value) == nil {
		data, err := json.Marshal(value)
		if err == nil {
			return string(data), true
		}
	}
	return "", false
}
