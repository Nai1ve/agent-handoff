package codex

import (
	"context"
	"strings"
	"testing"

	"agent-handoff/internal/model"
)

func TestAdapterCapabilities(t *testing.T) {
	capabilities := (Adapter{}).Capabilities()
	if !capabilities.NativeRestore || !capabilities.ToolCalls || !capabilities.TurnVerification || !capabilities.ProjectRegistration {
		t.Fatalf("unexpected Codex capabilities: %+v", capabilities)
	}
	if capabilities.PromptFileRestore || capabilities.Attachments {
		t.Fatalf("unexpected unsupported Codex capabilities: %+v", capabilities)
	}
}

func TestAdapterPrepareRendersNativeItems(t *testing.T) {
	target := model.TargetSession{ProjectPath: "/tmp/project"}
	items := []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}

	prepared, err := (Adapter{}).Prepare(context.Background(), target, items, model.RestoreOptions{Prompt: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Mode != model.RestoreModeNative || len(prepared.NativeItems) != 1 {
		t.Fatalf("unexpected prepared handoff: %+v", prepared)
	}
	if prepared.Target.Harness != model.AgentHarnessCodexDesktop || prepared.Target.Status != model.StatusPlanned {
		t.Fatalf("unexpected prepared target: %+v", prepared.Target)
	}
	if prepared.Prompt != "continue" {
		t.Fatalf("unexpected prompt: %q", prepared.Prompt)
	}
}

func TestAdapterPrepareRejectsUnsupportedMode(t *testing.T) {
	_, err := (Adapter{}).Prepare(context.Background(), model.TargetSession{ProjectPath: "/tmp/project"}, []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, model.RestoreOptions{Mode: model.RestoreModePromptFile})
	if err == nil || !strings.Contains(err.Error(), "does not support") {
		t.Fatalf("expected unsupported mode error, got %v", err)
	}
}

func TestAdapterPrepareRejectsEmptyItems(t *testing.T) {
	_, err := (Adapter{}).Prepare(context.Background(), model.TargetSession{ProjectPath: "/tmp/project"}, nil, model.RestoreOptions{})
	if err == nil || !strings.Contains(err.Error(), "items are empty") {
		t.Fatalf("expected empty items error, got %v", err)
	}
}

func TestAdapterRestoreDryRunDoesNotRequireCodex(t *testing.T) {
	prepared, err := (Adapter{}).Prepare(context.Background(), model.TargetSession{ProjectPath: "/tmp/project"}, []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, model.RestoreOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	target, err := (Adapter{}).Restore(context.Background(), prepared)
	if err != nil || target.Status != model.StatusPlanned || !target.Verification.Passed {
		t.Fatalf("unexpected dry-run result: target=%+v err=%v", target, err)
	}
}
