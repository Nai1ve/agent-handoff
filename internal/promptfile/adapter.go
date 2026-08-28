// Package promptfile provides a conservative target adapter for harnesses
// that do not yet have a stable native restore API.
package promptfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/model"
)

const defaultFileName = "agent-handoff-context.md"

// Adapter writes a complete, human-readable context file for a target
// harness. The target harness itself is responsible for opening the file.
type Adapter struct {
	Harness  model.AgentHarness
	FileName string
}

var _ adapter.TargetAdapter = Adapter{}

func (a Adapter) AgentHarness() model.AgentHarness {
	return a.Harness
}

func (a Adapter) Capabilities() model.AdapterCapabilities {
	return model.AdapterCapabilities{
		PromptFileRestore:   true,
		ToolCalls:           true,
		Attachments:         false,
		TurnVerification:    false,
		ProjectRegistration: false,
	}
}

func (a Adapter) Prepare(_ context.Context, target model.TargetSession, items []model.NormalizedItem, options model.RestoreOptions) (model.PreparedHandoff, error) {
	if !a.Harness.Valid() {
		return model.PreparedHandoff{}, fmt.Errorf("prompt-file target harness is unsupported: %q", a.Harness)
	}
	if target.ProjectPath == "" {
		return model.PreparedHandoff{}, fmt.Errorf("target project path is empty")
	}
	if target.Harness != "" && target.Harness != a.Harness {
		return model.PreparedHandoff{}, fmt.Errorf("target harness %q does not match prompt-file adapter", target.Harness)
	}
	if len(items) == 0 {
		return model.PreparedHandoff{}, fmt.Errorf("normalized items are empty")
	}
	if options.Mode != "" && options.Mode != model.RestoreModePromptFile {
		return model.PreparedHandoff{}, fmt.Errorf("prompt-file adapter does not support restore mode %q", options.Mode)
	}
	projectPath, err := filepath.Abs(target.ProjectPath)
	if err != nil {
		return model.PreparedHandoff{}, fmt.Errorf("resolve target project path: %w", err)
	}
	target.ProjectPath = projectPath
	target.Harness = a.Harness
	if target.Adapter == "" {
		target.Adapter = "prompt-file-target"
	}
	if options.Title != "" && target.Title == "" {
		target.Title = options.Title
	}
	target.Status = model.StatusPlanned

	fileName := a.FileName
	if options.OutputFileName != "" {
		fileName = options.OutputFileName
	}
	if fileName == "" {
		fileName = defaultFileName
	}
	if filepath.Base(fileName) != fileName || strings.TrimSpace(fileName) == "" {
		return model.PreparedHandoff{}, fmt.Errorf("prompt file name must be a plain file name")
	}
	outputDir := options.OutputDir
	if outputDir == "" {
		outputDir = projectPath
	}
	outputDir, err = filepath.Abs(outputDir)
	if err != nil {
		return model.PreparedHandoff{}, fmt.Errorf("resolve prompt output directory: %w", err)
	}
	path := filepath.Join(outputDir, fileName)
	prompt := Render(items)
	return model.PreparedHandoff{
		Mode:   model.RestoreModePromptFile,
		DryRun: options.DryRun,
		Target: target,
		Items:  append([]model.NormalizedItem(nil), items...),
		Artifacts: []model.Artifact{{
			Kind: "prompt-file",
			Path: path,
		}},
		Prompt: prompt,
	}, nil
}

func (a Adapter) Restore(_ context.Context, prepared model.PreparedHandoff) (model.TargetSession, error) {
	target := prepared.Target
	if prepared.Mode != model.RestoreModePromptFile {
		return failedTarget(target, fmt.Errorf("prompt-file adapter does not support restore mode %q", prepared.Mode))
	}
	if len(prepared.Artifacts) == 0 || prepared.Artifacts[0].Path == "" {
		return failedTarget(target, fmt.Errorf("prepared prompt file artifact is empty"))
	}
	if prepared.DryRun {
		target.Status = model.StatusPlanned
		target.Verification.Checks = append(target.Verification.Checks, "dry_run")
		target.Verification.Passed = true
		return target, nil
	}
	path := prepared.Artifacts[0].Path
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return failedTarget(target, fmt.Errorf("create prompt output directory: %w", err))
	}
	if err := os.WriteFile(path, []byte(prepared.Prompt), 0o644); err != nil {
		return failedTarget(target, fmt.Errorf("write prompt file: %w", err))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return failedTarget(target, fmt.Errorf("verify prompt file: %w", err))
	}
	digest := sha256.Sum256(data)
	target.SessionID = path
	target.InjectedItems = len(prepared.Items)
	target.Status = model.StatusInjected
	target.Verification.Checks = append(target.Verification.Checks, "prompt_file_written", "prompt_file_readable")
	target.Verification.Passed = true
	target.CreatedAt = time.Now().UTC()
	target.UpdatedAt = target.CreatedAt
	target.Verification.Checks = append(target.Verification.Checks, "prompt_file_sha256:"+hex.EncodeToString(digest[:]))
	if len(target.Verification.Errors) > 0 {
		target.Verification.Passed = false
	}
	return target, nil
}

func failedTarget(target model.TargetSession, err error) (model.TargetSession, error) {
	target.Status = model.StatusFailed
	target.Verification.Passed = false
	target.Verification.Errors = append(target.Verification.Errors, err.Error())
	return target, err
}
