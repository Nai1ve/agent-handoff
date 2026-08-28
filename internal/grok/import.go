package grok

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/codex"
	"agent-handoff/internal/model"
)

type Summary struct {
	Info struct {
		ID  string `json:"id"`
		CWD string `json:"cwd"`
	} `json:"info"`
	CreatedAt   time.Time      `json:"created_at,omitempty"`
	UpdatedAt   time.Time      `json:"updated_at,omitempty"`
	HistoryMode flexibleString `json:"chat_format_version,omitempty"`
}

// flexibleString accepts the string and numeric encodings used by different
// Grok session versions for chat_format_version.
type flexibleString string

func (s *flexibleString) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*s = flexibleString(text)
		return nil
	}
	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("expected string or number, got %s: %w", data, err)
	}
	*s = flexibleString(number.String())
	return nil
}

type ImportStats struct {
	SourceRecords  int            `json:"source_records"`
	ConvertedItems int            `json:"converted_items"`
	SkippedRecords int            `json:"skipped_records"`
	SkippedTypes   map[string]int `json:"skipped_types"`
}

type chatRecord struct {
	Type            string          `json:"type"`
	ID              string          `json:"id,omitempty"`
	Timestamp       time.Time       `json:"timestamp,omitempty"`
	Content         json.RawMessage `json:"content"`
	ToolCallID      string          `json:"tool_call_id,omitempty"`
	IsError         bool            `json:"is_error,omitempty"`
	SyntheticReason string          `json:"synthetic_reason,omitempty"`
	Kind            json.RawMessage `json:"kind,omitempty"`
	Summary         []summaryPart   `json:"summary,omitempty"`
	ToolCalls       []toolCall      `json:"tool_calls,omitempty"`
}

type summaryPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type toolCall struct {
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// LoadSession reads the Grok session metadata and chat history without
// modifying Grok's private session directory.
func LoadSession(sessionDir string) (Summary, []json.RawMessage, error) {
	var summary Summary
	summaryData, err := os.ReadFile(filepath.Join(sessionDir, "summary.json"))
	if err != nil {
		return Summary{}, nil, fmt.Errorf("read Grok summary: %w", err)
	}
	if err := json.Unmarshal(summaryData, &summary); err != nil {
		return Summary{}, nil, fmt.Errorf("decode Grok summary: %w", err)
	}

	historyData, err := os.ReadFile(filepath.Join(sessionDir, "chat_history.jsonl"))
	if err != nil {
		return Summary{}, nil, fmt.Errorf("read Grok chat history: %w", err)
	}
	lines := strings.Split(string(historyData), "\n")
	history := make([]json.RawMessage, 0, len(lines))
	for lineNumber, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !json.Valid([]byte(line)) {
			return Summary{}, nil, fmt.Errorf("invalid Grok chat history JSON at line %d", lineNumber+1)
		}
		history = append(history, json.RawMessage(append([]byte(nil), line...)))
	}
	return summary, history, nil
}

// LoadSourceSession loads a Grok session and describes it using the common
// handoff model. The original JSONL records remain raw until normalization.
func LoadSourceSession(sessionDir string) (model.SourceSession, []json.RawMessage, error) {
	summary, history, err := LoadSession(sessionDir)
	if err != nil {
		return model.SourceSession{}, nil, err
	}
	absolutePath, err := filepath.Abs(sessionDir)
	if err != nil {
		return model.SourceSession{}, nil, fmt.Errorf("resolve Grok session path: %w", err)
	}
	return model.SourceSession{
		SchemaVersion: "1",
		ID:            summary.Info.ID,
		Harness:       model.AgentHarnessGrokBuild,
		SessionPath:   absolutePath,
		CWD:           summary.Info.CWD,
		// The importer runs on the target machine. Grok's summary does not
		// contain a trustworthy source-host identity, so leave it unknown.
		Machine:     model.MachineSnapshot{},
		HistoryMode: string(summary.HistoryMode),
		StartedAt:   summary.CreatedAt,
		UpdatedAt:   summary.UpdatedAt,
		RecordCount: len(history),
	}, history, nil
}

// NormalizeChatHistory converts source-specific Grok records into the common
// semantic model. Unsupported records remain counted and can be recovered from
// the source session referenced by the manifest.
func NormalizeChatHistory(history []json.RawMessage) ([]model.NormalizedItem, ImportStats, error) {
	stats := ImportStats{SourceRecords: len(history), SkippedTypes: make(map[string]int)}
	items := make([]model.NormalizedItem, 0, len(history))
	for index, raw := range history {
		var record chatRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, stats, fmt.Errorf("decode Grok chat record %d: %w", index+1, err)
		}
		kind, role, text, ok := normalizeRecord(record)
		if !ok {
			stats.SkippedRecords++
			stats.SkippedTypes[record.Type]++
			continue
		}
		item := model.NormalizedItem{
			ID:        fmt.Sprintf("grok-record-%d", index+1),
			Sequence:  len(items) + 1,
			Kind:      kind,
			Role:      role,
			Content:   []model.ContentPart{{Kind: model.ContentKindText, Text: text}},
			Timestamp: record.Timestamp,
			Source:    model.SourceRecordRef{Index: index + 1, Line: index + 1, RecordID: record.ID, RecordType: record.Type, Type: record.Type, ID: record.ID},
		}
		switch kind {
		case model.ItemKindToolCall:
			if len(record.ToolCalls) > 0 {
				call := record.ToolCalls[0]
				item.ToolCall = &model.ToolCall{
					ID:        call.ID,
					Name:      call.Name,
					Arguments: append(json.RawMessage(nil), call.Arguments...),
				}
				item.ToolCallID = call.ID
				item.ToolName = call.Name
			}
		case model.ItemKindToolResult:
			item.ToolResult = &model.ToolResult{
				ToolCallID: record.ToolCallID,
				IsError:    record.IsError,
				Content:    []model.ContentPart{{Kind: model.ContentKindText, Text: text}},
			}
			item.ToolCallID = record.ToolCallID
		case model.ItemKindReasoning:
			item.Reasoning = &model.Reasoning{Summary: text}
		}
		items = append(items, item)
	}
	stats.ConvertedItems = len(items)
	return items, stats, nil
}

// RenderCodexItems is kept as a compatibility wrapper for callers of the
// original Grok-specific API. New code should use codex.RenderItems.
func RenderCodexItems(items []model.NormalizedItem) ([]json.RawMessage, error) {
	return codex.RenderItems(items)
}

// ConvertChatHistory maps Grok chat records to Codex Responses message items.
// It preserves conversational text and makes incompatible tool records
// explicit text so the imported history remains understandable.
func ConvertChatHistory(history []json.RawMessage) ([]json.RawMessage, ImportStats, error) {
	items, stats, err := NormalizeChatHistory(history)
	if err != nil {
		return nil, stats, err
	}
	rendered, err := codex.RenderItems(items)
	if err != nil {
		return nil, stats, err
	}
	return rendered, stats, nil
}

func normalizeRecord(record chatRecord) (model.ItemKind, model.Role, string, bool) {
	switch record.Type {
	case "system":
		text, ok := textContent(record.Content)
		return model.ItemKindMessage, model.RoleSystem, text, ok
	case "user":
		text, ok := textContent(record.Content)
		return model.ItemKindMessage, model.RoleUser, text, ok
	case "assistant":
		text, ok := textContent(record.Content)
		if !ok && len(record.ToolCalls) > 0 {
			text, ok = toolCallsText(record.ToolCalls)
			return model.ItemKindToolCall, model.RoleAssistant, text, ok
		}
		return model.ItemKindMessage, model.RoleAssistant, text, ok
	case "tool_result":
		text, ok := textContent(record.Content)
		return model.ItemKindToolResult, model.RoleTool, text, ok
	case "reasoning":
		text, ok := summaryText(record.Summary)
		return model.ItemKindReasoning, model.RoleAssistant, text, ok
	default:
		return model.ItemKindUnknown, "", "", false
	}
}

func summaryText(parts []summaryPart) (string, bool) {
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if part.Text != "" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n"), len(texts) > 0
}

func toolCallsText(calls []toolCall) (string, bool) {
	parts := make([]string, 0, len(calls))
	for _, call := range calls {
		name := call.Name
		if name == "" {
			name = "unknown"
		}
		arguments := strings.TrimSpace(string(call.Arguments))
		if arguments == "" {
			arguments = "{}"
		}
		parts = append(parts, fmt.Sprintf("%s(%s)", name, arguments))
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

func textContent(raw json.RawMessage) (string, bool) {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text, text != ""
	}

	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", false
	}
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" && block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// Adapter reads Grok Build sessions into the common handoff model.
type Adapter struct{}

var _ adapter.SourceAdapter = Adapter{}

func (Adapter) AgentHarness() model.AgentHarness {
	return model.AgentHarnessGrokBuild
}

func (Adapter) Load(_ context.Context, sessionDir string) (model.SourceSession, []model.NormalizedItem, error) {
	source, history, err := LoadSourceSession(sessionDir)
	if err != nil {
		return model.SourceSession{}, nil, err
	}
	items, _, err := NormalizeChatHistory(history)
	if err != nil {
		return model.SourceSession{}, nil, err
	}
	return source, items, nil
}
