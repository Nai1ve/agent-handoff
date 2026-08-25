package capture

import (
	"time"

	"agent-handoff/internal/model"
)

type CaptureSummary struct {
	FilePath       string         `json:"file_path"`
	FileSize       int64          `json:"file_size"`
	SummaryCount   int            `json:"summary_count"`
	TypesCount     map[string]int `json:"types_count"`
	Unfinished     bool           `json:"unfinished"`
	LastRecordTime time.Time      `json:"last_record_time"`
	IsSubmittedGit bool           `json:"is_submitted_git"`
	SubmittedId    string         `json:"submitted_id"`
}

// CapturePlan describes the inputs and expected result of a capture.
type CapturePlan struct {
	SessionID string
	Source    string
	Output    string
	Records   int
}

// BuildCapturePlan creates a capture plan for one session.
func BuildCapturePlan(sessionID string, source string, output string) CapturePlan {
	return CapturePlan{
		SessionID: sessionID,
		Source:    source,
		Output:    output,
	}
}

type BundleManifest struct {
	SchemaVersion string              `json:"schema_version"`
	Kind          string              `json:"kind"`
	CaptureID     string              `json:"capture_id"`
	Source        model.SourceSession `json:"source"`
	Stats         model.HandoffStats  `json:"stats"`
	Artifacts     []model.Artifact    `json:"artifacts"`
	CreatedAt     time.Time           `json:"created_at"`
}
