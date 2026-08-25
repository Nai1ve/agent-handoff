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

func (Adapter) Render(items []model.NormalizedItem) ([]json.RawMessage, error) {
	return RenderItems(items)
}

// Restore creates a new Codex thread, injects the complete normalized
// history, optionally creates a normal user-visible turn, and records local
// project registration and repository facts in the target session.
func (a Adapter) Restore(ctx context.Context, target model.TargetSession, items []model.NormalizedItem, prompt string) (model.TargetSession, error) {
	if target.ProjectPath == "" {
		return target, fmt.Errorf("target project path is empty")
	}
	if target.Harness == "" {
		target.Harness = a.AgentHarness()
	}
	if target.Adapter == "" {
		target.Adapter = "codex-desktop-target"
	}
	target.CreatedAt = time.Now().UTC()
	target.UpdatedAt = target.CreatedAt

	rendered, err := a.Render(items)
	if err != nil {
		target.Status = model.StatusFailed
		target.Verification.Errors = append(target.Verification.Errors, err.Error())
		return target, err
	}

	var thread Thread
	if prompt == "" {
		thread, err = a.Client.StartAndInject(ctx, target.ProjectPath, rendered)
	} else {
		thread, err = a.Client.StartAndInjectAndTurn(ctx, target.ProjectPath, rendered, prompt)
	}
	if err != nil {
		target.Status = model.StatusFailed
		target.Verification.Errors = append(target.Verification.Errors, err.Error())
		return target, err
	}

	target.ThreadID = thread.ID
	target.SessionID = thread.SessionID
	if thread.CWD != "" {
		target.ProjectPath = thread.CWD
	}
	target.InjectedItems = len(rendered)
	target.Verification.Checks = append(target.Verification.Checks, "thread_created", "items_injected")
	if prompt != "" {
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
