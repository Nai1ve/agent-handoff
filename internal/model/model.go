package model

import (
	"fmt"
	"os"
	"runtime"
	"time"
)

// AgentHarness identifies both the agent and the runtime surface that owns a
// session. It is intentionally a closed set until an adapter is implemented.
type AgentHarness string

const (
	AgentHarnessCodexDesktop AgentHarness = "codex-desktop"
	AgentHarnessCodexCLI     AgentHarness = "codex-cli"
	AgentHarnessGrokBuild    AgentHarness = "grok-build"
)

func (h AgentHarness) Valid() bool {
	switch h {
	case AgentHarnessCodexDesktop, AgentHarnessCodexCLI, AgentHarnessGrokBuild:
		return true
	default:
		return false
	}
}

func ParseAgentHarness(value string) (AgentHarness, error) {
	harness := AgentHarness(value)
	if !harness.Valid() {
		return "", fmt.Errorf("unsupported agent harness %q", value)
	}
	return harness, nil
}

func CurrentMachineSnapshot() MachineSnapshot {
	hostname, _ := os.Hostname()
	return MachineSnapshot{Hostname: hostname, OS: runtime.GOOS, Arch: runtime.GOARCH}
}

type ItemKind string

const (
	ItemKindMessage    ItemKind = "message"
	ItemKindToolCall   ItemKind = "tool_call"
	ItemKindToolResult ItemKind = "tool_result"
	ItemKindReasoning  ItemKind = "reasoning"
	ItemKindAttachment ItemKind = "attachment"
	ItemKindEvent      ItemKind = "event"
	ItemKindUnknown    ItemKind = "unknown"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type HandoffStatus string

const (
	StatusPlanned    HandoffStatus = "planned"
	StatusNormalized HandoffStatus = "normalized"
	StatusCreated    HandoffStatus = "created"
	StatusInjected   HandoffStatus = "injected"
	StatusVerified   HandoffStatus = "verified"
	StatusFailed     HandoffStatus = "failed"
)

type MachineSnapshot struct {
	Hostname string `json:"hostname,omitempty"`
	OS       string `json:"os,omitempty"`
	Arch     string `json:"arch,omitempty"`
}

type RepositorySnapshot struct {
	Root   string `json:"root,omitempty"`
	Commit string `json:"commit,omitempty"`
	Branch string `json:"branch,omitempty"`
	Remote string `json:"remote,omitempty"`
	Dirty  bool   `json:"dirty"`
}

type SourceSession struct {
	SchemaVersion string             `json:"schema_version"`
	ID            string             `json:"id"`
	Harness       AgentHarness       `json:"agent_harness"`
	SessionPath   string             `json:"session_path,omitempty"`
	CWD           string             `json:"cwd,omitempty"`
	Machine       MachineSnapshot    `json:"machine,omitempty"`
	Repository    RepositorySnapshot `json:"repository,omitempty"`
	HistoryMode   string             `json:"history_mode,omitempty"`
	StartedAt     time.Time          `json:"started_at,omitempty"`
	UpdatedAt     time.Time          `json:"updated_at,omitempty"`
	RecordCount   int                `json:"record_count,omitempty"`
}

type ContentPart struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	URI  string `json:"uri,omitempty"`
}

type SourceRecordRef struct {
	Index int    `json:"index"`
	Type  string `json:"type,omitempty"`
	ID    string `json:"id,omitempty"`
}

type NormalizedItem struct {
	ID         string          `json:"id"`
	Sequence   int             `json:"sequence"`
	Kind       ItemKind        `json:"kind"`
	Role       Role            `json:"role,omitempty"`
	Content    []ContentPart   `json:"content,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolName   string          `json:"tool_name,omitempty"`
	Timestamp  time.Time       `json:"timestamp,omitempty"`
	Source     SourceRecordRef `json:"source"`
	RawRef     string          `json:"raw_ref,omitempty"`
}

type VerificationResult struct {
	Passed bool     `json:"passed"`
	Checks []string `json:"checks,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

type TargetSession struct {
	SchemaVersion string             `json:"schema_version"`
	Harness       AgentHarness       `json:"agent_harness"`
	ProjectPath   string             `json:"project_path"`
	ProjectID     string             `json:"project_id,omitempty"`
	Machine       MachineSnapshot    `json:"machine,omitempty"`
	Repository    RepositorySnapshot `json:"repository,omitempty"`
	SessionID     string             `json:"session_id,omitempty"`
	ThreadID      string             `json:"thread_id,omitempty"`
	Title         string             `json:"title,omitempty"`
	Adapter       string             `json:"adapter"`
	Status        HandoffStatus      `json:"status"`
	InjectedItems int                `json:"injected_items,omitempty"`
	CreatedTurns  int                `json:"created_turns,omitempty"`
	Verification  VerificationResult `json:"verification"`
	CreatedAt     time.Time          `json:"created_at,omitempty"`
	UpdatedAt     time.Time          `json:"updated_at,omitempty"`
}

type Artifact struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

type HandoffStats struct {
	SourceRecords   int            `json:"source_records"`
	NormalizedItems int            `json:"normalized_items"`
	InjectedItems   int            `json:"injected_items"`
	SkippedRecords  int            `json:"skipped_records"`
	SkippedTypes    map[string]int `json:"skipped_types,omitempty"`
}

type HandoffManifest struct {
	SchemaVersion string        `json:"schema_version"`
	HandoffID     string        `json:"handoff_id"`
	Status        HandoffStatus `json:"status"`
	Source        SourceSession `json:"source"`
	Target        TargetSession `json:"target"`
	Artifacts     []Artifact    `json:"artifacts,omitempty"`
	Stats         HandoffStats  `json:"stats"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}
