package grok

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Summary struct {
	Info struct {
		ID  string `json:"id"`
		CWD string `json:"cwd"`
	} `json:"info"`
}

type ImportStats struct {
	SourceRecords  int            `json:"source_records"`
	ConvertedItems int            `json:"converted_items"`
	SkippedRecords int            `json:"skipped_records"`
	SkippedTypes   map[string]int `json:"skipped_types"`
}

type chatRecord struct {
	Type            string          `json:"type"`
	Content         json.RawMessage `json:"content"`
	SyntheticReason string          `json:"synthetic_reason,omitempty"`
	Kind            json.RawMessage `json:"kind,omitempty"`
}

type codexMessage struct {
	Type    string         `json:"type"`
	Role    string         `json:"role"`
	Content []codexContent `json:"content"`
}

type codexContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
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

// ConvertChatHistory maps Grok chat records to Codex Responses message items.
// It preserves conversational text and makes incompatible tool records
// explicit text so the imported history remains understandable.
func ConvertChatHistory(history []json.RawMessage) ([]json.RawMessage, ImportStats, error) {
	stats := ImportStats{
		SourceRecords: len(history),
		SkippedTypes:  make(map[string]int),
	}
	items := make([]json.RawMessage, 0, len(history))

	for index, raw := range history {
		var record chatRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil, stats, fmt.Errorf("decode Grok chat record %d: %w", index+1, err)
		}

		role, text, ok := convertRecord(record)
		if !ok {
			stats.SkippedRecords++
			stats.SkippedTypes[record.Type]++
			continue
		}
		item, err := json.Marshal(codexMessage{
			Type:    "message",
			Role:    role,
			Content: []codexContent{{Type: contentType(role), Text: text}},
		})
		if err != nil {
			return nil, stats, fmt.Errorf("encode converted Grok record %d: %w", index+1, err)
		}
		items = append(items, item)
	}
	stats.ConvertedItems = len(items)
	return items, stats, nil
}

func convertRecord(record chatRecord) (string, string, bool) {
	switch record.Type {
	case "system":
		text, ok := textContent(record.Content)
		return "developer", text, ok
	case "user":
		text, ok := textContent(record.Content)
		return "user", text, ok
	case "assistant":
		text, ok := textContent(record.Content)
		return "assistant", text, ok
	case "tool_result":
		text, ok := textContent(record.Content)
		if !ok {
			return "", "", false
		}
		return "user", "[Imported Grok tool result]\n" + text, true
	case "backend_tool_call":
		return "", "", false
	default:
		return "", "", false
	}
}

func contentType(role string) string {
	if role == "assistant" {
		return "output_text"
	}
	return "input_text"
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
