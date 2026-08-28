package model

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"time"
)

// AgentHarness identifies both the agent and the runtime surface that owns a
// session. It is intentionally a closed set until an adapter is implemented.
type AgentHarness string

const (
	AgentHarnessCodexDesktop  AgentHarness = "codex-desktop"
	AgentHarnessCodexCLI      AgentHarness = "codex-cli"
	AgentHarnessGrokBuild     AgentHarness = "grok-build"
	AgentHarnessClaudeCodeCLI AgentHarness = "claude-code-cli"
	AgentHarnessOpenCodeCLI   AgentHarness = "opencode-cli"
)

func (h AgentHarness) Valid() bool {
	switch h {
	case AgentHarnessCodexDesktop, AgentHarnessCodexCLI, AgentHarnessGrokBuild:
		return true
	case AgentHarnessClaudeCodeCLI, AgentHarnessOpenCodeCLI:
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
	RoleDeveloper Role = "developer"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type ContentKind string

const (
	ContentKindText  ContentKind = "text"
	ContentKindImage ContentKind = "image"
	ContentKindFile  ContentKind = "file"
	ContentKindJSON  ContentKind = "json"
)

type RestoreMode string

const (
	RestoreModeNative     RestoreMode = "native"
	RestoreModePromptFile RestoreMode = "prompt-file"
	RestoreModeManual     RestoreMode = "manual"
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
	Name          string             `json:"name,omitempty"`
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
	Kind      ContentKind     `json:"kind"`
	Text      string          `json:"text,omitempty"`
	URI       string          `json:"uri,omitempty"`
	MediaType string          `json:"media_type,omitempty"`
	Name      string          `json:"name,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type SourceRecordRef struct {
	Artifact   string `json:"artifact,omitempty"`
	RecordID   string `json:"record_id,omitempty"`
	RecordType string `json:"record_type,omitempty"`
	Line       int    `json:"line,omitempty"`
	// Deprecated compatibility fields. New adapters should use Artifact,
	// RecordID, RecordType and Line.
	Index int    `json:"index,omitempty"`
	Type  string `json:"type,omitempty"`
	ID    string `json:"id,omitempty"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type ToolResult struct {
	ToolCallID string        `json:"tool_call_id"`
	IsError    bool          `json:"is_error,omitempty"`
	ExitCode   *int          `json:"exit_code,omitempty"`
	Content    []ContentPart `json:"content,omitempty"`
}

type Reasoning struct {
	Summary string `json:"summary,omitempty"`
}

type NormalizedItem struct {
	ID         string          `json:"id"`
	Sequence   int             `json:"sequence"`
	TurnID     string          `json:"turn_id,omitempty"`
	Kind       ItemKind        `json:"kind"`
	Role       Role            `json:"role,omitempty"`
	Content    []ContentPart   `json:"content,omitempty"`
	ToolCall   *ToolCall       `json:"tool_call,omitempty"`
	ToolResult *ToolResult     `json:"tool_result,omitempty"`
	Reasoning  *Reasoning      `json:"reasoning,omitempty"`
	Timestamp  time.Time       `json:"timestamp,omitempty"`
	Source     SourceRecordRef `json:"source"`
	RawRef     string          `json:"raw_ref,omitempty"`
	// Deprecated compatibility fields. New adapters should populate the
	// structured ToolCall or ToolResult fields instead.
	ToolCallID string `json:"tool_call_id,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
}

type AdapterCapabilities struct {
	NativeRestore       bool `json:"native_restore"`
	PromptFileRestore   bool `json:"prompt_file_restore"`
	ToolCalls           bool `json:"tool_calls"`
	Attachments         bool `json:"attachments"`
	TurnVerification    bool `json:"turn_verification"`
	ProjectRegistration bool `json:"project_registration"`
}

type RestoreOptions struct {
	Mode      RestoreMode `json:"mode,omitempty"`
	Prompt    string      `json:"prompt,omitempty"`
	Title     string      `json:"title,omitempty"`
	OutputDir string      `json:"output_dir,omitempty"`
	// OutputFileName lets the orchestrator give generated artifacts a stable,
	// bundle-specific name without coupling the target adapter to bundles.
	OutputFileName string `json:"output_file_name,omitempty"`
	DryRun         bool   `json:"dry_run,omitempty"`
}

type PreparedHandoff struct {
	Mode        RestoreMode       `json:"mode"`
	DryRun      bool              `json:"dry_run,omitempty"`
	Target      TargetSession     `json:"target"`
	Items       []NormalizedItem  `json:"items,omitempty"`
	NativeItems []json.RawMessage `json:"native_items,omitempty"`
	Artifacts   []Artifact        `json:"artifacts,omitempty"`
	Command     []string          `json:"command,omitempty"`
	Prompt      string            `json:"prompt,omitempty"`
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
