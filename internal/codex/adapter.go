package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/model"
	"agent-handoff/internal/repository"
)

// Adapter restores normalized items into a Codex Desktop thread.
type Adapter struct {
	Client Client
}

var _ adapter.TargetAdapter = Adapter{}

func (Adapter) AgentHarness() model.AgentHarness {
	return model.AgentHarnessCodexDesktop
}

func (Adapter) Capabilities() model.AdapterCapabilities {
	return model.AdapterCapabilities{
		NativeRestore:       true,
		PromptFileRestore:   false,
		ToolCalls:           true,
		Attachments:         false,
		TurnVerification:    true,
		ProjectRegistration: true,
	}
}

func (Adapter) Render(items []model.NormalizedItem) ([]json.RawMessage, error) {
	return RenderItems(items)
}

// Prepare validates and renders a handoff without contacting Codex. The
// rendered native items are kept in PreparedHandoff so the execution step is
// deterministic and can be inspected or persisted before restore.
func (a Adapter) Prepare(_ context.Context, target model.TargetSession, items []model.NormalizedItem, options model.RestoreOptions) (model.PreparedHandoff, error) {
	if target.ProjectPath == "" {
		return model.PreparedHandoff{}, fmt.Errorf("target project path is empty")
	}
	if target.Harness != "" && target.Harness != a.AgentHarness() {
		return model.PreparedHandoff{}, fmt.Errorf("target harness %q does not match Codex adapter", target.Harness)
	}
	if target.Harness == "" {
		target.Harness = a.AgentHarness()
	}
	if target.Adapter == "" {
		target.Adapter = "codex-desktop-target"
	}
	if options.Title != "" && target.Title == "" {
		target.Title = options.Title
	}
	mode := options.Mode
	if mode == "" {
		mode = model.RestoreModeNative
	}
	if mode != model.RestoreModeNative {
		return model.PreparedHandoff{}, fmt.Errorf("Codex does not support restore mode %q", mode)
	}

	rendered, err := a.Render(items)
	if err != nil {
		return model.PreparedHandoff{}, err
	}
	if len(rendered) == 0 {
		return model.PreparedHandoff{}, fmt.Errorf("normalized items are empty")
	}
	target.Status = model.StatusPlanned
	return model.PreparedHandoff{
		Mode:        mode,
		DryRun:      options.DryRun,
		Target:      target,
		Items:       append([]model.NormalizedItem(nil), items...),
		NativeItems: rendered,
		Prompt:      options.Prompt,
	}, nil
}

// Restore creates a new Codex thread, injects the complete normalized
// history, optionally creates a normal user-visible turn, and records local
// project registration and repository facts in the target session.
func (a Adapter) Restore(ctx context.Context, prepared model.PreparedHandoff) (model.TargetSession, error) {
	target := prepared.Target
	if prepared.Mode != model.RestoreModeNative {
		return failedTarget(target, fmt.Errorf("Codex does not support restore mode %q", prepared.Mode))
	}
	if target.ProjectPath == "" {
		return failedTarget(target, fmt.Errorf("target project path is empty"))
	}
	if len(prepared.NativeItems) == 0 {
		return failedTarget(target, fmt.Errorf("prepared native items are empty"))
	}
	if prepared.DryRun {
		target.Status = model.StatusPlanned
		target.Verification.Checks = append(target.Verification.Checks, "dry_run")
		target.Verification.Passed = true
		return target, nil
	}
	target.CreatedAt = time.Now().UTC()
	target.UpdatedAt = target.CreatedAt

	var thread Thread
	var err error
	if prepared.Prompt == "" {
		thread, err = a.Client.StartAndInject(ctx, target.ProjectPath, prepared.NativeItems)
	} else {
		thread, err = a.Client.StartAndInjectAndTurn(ctx, target.ProjectPath, prepared.NativeItems, prepared.Prompt)
	}
	if err != nil {
		return failedTarget(target, err)
	}

	target.ThreadID = thread.ID
	target.SessionID = thread.SessionID
	if thread.CWD != "" {
		target.ProjectPath = thread.CWD
	}
	target.InjectedItems = len(prepared.NativeItems)
	target.Verification.Checks = append(target.Verification.Checks, "thread_created", "items_injected")
	if prepared.Prompt != "" {
		target.CreatedTurns = 1
		target.Verification.Checks = append(target.Verification.Checks, "turn_completed")
		target.Status = model.StatusVerified
	} else {
		target.Status = model.StatusInjected
	}

	if snapshot, snapshotErr := repository.Snapshot(ctx, target.ProjectPath); snapshotErr == nil {
		target.Repository = snapshot
	} else {
		// A target may intentionally be outside Git. Repository metadata is
		// useful evidence, but its absence does not invalidate a session restore.
		target.Verification.Checks = append(target.Verification.Checks, "repository_snapshot_unavailable")
	}

	registration, registrationErr := RegisterProjectForThread(target.ProjectPath, thread.ID)
	if registrationErr == nil && registration.Registered {
		target.ProjectID = registration.ID
		target.Verification.Checks = append(target.Verification.Checks, "project_registered")
	} else if registrationErr != nil {
		target.Status = model.StatusFailed
		target.Verification.Errors = append(target.Verification.Errors, registrationErr.Error())
	}
	target.Verification.Passed = target.Status != model.StatusFailed
	target.UpdatedAt = time.Now().UTC()
	return target, nil
}

func failedTarget(target model.TargetSession, err error) (model.TargetSession, error) {
	target.Status = model.StatusFailed
	target.Verification.Passed = false
	target.Verification.Errors = append(target.Verification.Errors, err.Error())
	return target, err
}

// RestoreItems is a compatibility helper for callers that still have the
// pre-Prepare API shape. New code should use Prepare followed by Restore.
func (a Adapter) RestoreItems(ctx context.Context, target model.TargetSession, items []model.NormalizedItem, prompt string) (model.TargetSession, error) {
	prepared, err := a.Prepare(ctx, target, items, model.RestoreOptions{Mode: model.RestoreModeNative, Prompt: prompt})
	if err != nil {
		return failedTarget(target, err)
	}
	return a.Restore(ctx, prepared)
}
