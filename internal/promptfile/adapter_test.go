package promptfile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-handoff/internal/model"
)

func TestAdapterPrepareAndRestore(t *testing.T) {
	outputDir := t.TempDir()
	items := []model.NormalizedItem{
		{Kind: model.ItemKindMessage, Role: model.RoleUser, Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}}},
		{Kind: model.ItemKindToolCall, Role: model.RoleAssistant, ToolCall: &model.ToolCall{ID: "call-1", Name: "read_file", Arguments: []byte(`{"path":"README.md"}`)}},
	}
	adapter := Adapter{Harness: model.AgentHarnessClaudeCodeCLI}
	prepared, err := adapter.Prepare(context.Background(), model.TargetSession{ProjectPath: outputDir}, items, model.RestoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Mode != model.RestoreModePromptFile || len(prepared.Artifacts) != 1 {
		t.Fatalf("unexpected prepared handoff: %+v", prepared)
	}
	if !strings.Contains(prepared.Prompt, "read_file") || !strings.Contains(prepared.Prompt, "hello") {
		t.Fatalf("prompt did not contain complete context: %s", prepared.Prompt)
	}
	target, err := adapter.Restore(context.Background(), prepared)
	if err != nil {
		t.Fatal(err)
	}
	if target.Status != model.StatusInjected || target.InjectedItems != 2 || !target.Verification.Passed {
		t.Fatalf("unexpected restored target: %+v", target)
	}
	data, err := os.ReadFile(prepared.Artifacts[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Agent Handoff Context") {
		t.Fatalf("unexpected prompt file: %s", data)
	}
}

func TestAdapterRejectsPathTraversalFileName(t *testing.T) {
	_, err := (Adapter{Harness: model.AgentHarnessOpenCodeCLI, FileName: filepath.Join("..", "context.md")}).Prepare(
		context.Background(),
		model.TargetSession{ProjectPath: t.TempDir()},
		[]model.NormalizedItem{{Kind: model.ItemKindMessage, Role: model.RoleUser, Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}}}},
		model.RestoreOptions{},
	)
	if err == nil || !strings.Contains(err.Error(), "plain file name") {
		t.Fatalf("expected file name validation error, got %v", err)
	}
}

func TestAdapterRejectsUnknownHarness(t *testing.T) {
	_, err := (Adapter{Harness: "unknown"}).Prepare(context.Background(), model.TargetSession{ProjectPath: t.TempDir()}, []model.NormalizedItem{{Kind: model.ItemKindMessage, Role: model.RoleUser, Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}}}}, model.RestoreOptions{})
	if err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("expected unknown harness error, got %v", err)
	}
}

func TestAdapterRestoreDryRunDoesNotWrite(t *testing.T) {
	outputDir := t.TempDir()
	adapter := Adapter{Harness: model.AgentHarnessOpenCodeCLI}
	prepared, err := adapter.Prepare(context.Background(), model.TargetSession{ProjectPath: outputDir}, []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, model.RestoreOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	target, err := adapter.Restore(context.Background(), prepared)
	if err != nil || target.Status != model.StatusPlanned {
		t.Fatalf("unexpected dry-run result: target=%+v err=%v", target, err)
	}
	if _, err := os.Stat(prepared.Artifacts[0].Path); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote prompt file or returned unexpected stat error: %v", err)
	}
}

func TestAdapterUsesRequestedOutputFileName(t *testing.T) {
	outputDir := t.TempDir()
	adapter := Adapter{Harness: model.AgentHarnessGrokBuild}
	prepared, err := adapter.Prepare(context.Background(), model.TargetSession{ProjectPath: outputDir}, []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, model.RestoreOptions{OutputFileName: "bundle-123.md"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(prepared.Artifacts[0].Path) != "bundle-123.md" {
		t.Fatalf("unexpected output path: %s", prepared.Artifacts[0].Path)
	}
}

func TestAdapterRejectsOutputFilePathTraversal(t *testing.T) {
	_, err := (Adapter{Harness: model.AgentHarnessOpenCodeCLI}).Prepare(context.Background(), model.TargetSession{ProjectPath: t.TempDir()}, []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, model.RestoreOptions{OutputFileName: filepath.Join("..", "escape.md")})
	if err == nil || !strings.Contains(err.Error(), "plain file name") {
		t.Fatalf("expected output file name validation error, got %v", err)
	}
}
