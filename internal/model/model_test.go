package model

import (
	"encoding/json"
	"testing"
)

func TestAgentHarnessValues(t *testing.T) {
	values := []AgentHarness{AgentHarnessCodexDesktop, AgentHarnessCodexCLI, AgentHarnessGrokBuild}
	for _, value := range values {
		if !value.Valid() {
			t.Fatalf("expected valid harness %q", value)
		}
	}
	for _, value := range []AgentHarness{AgentHarnessClaudeCodeCLI, AgentHarnessOpenCodeCLI} {
		if _, err := ParseAgentHarness(string(value)); err != nil {
			t.Fatalf("expected planned harness to parse: %q: %v", value, err)
		}
	}
	if _, err := ParseAgentHarness("unknown"); err == nil {
		t.Fatal("expected unsupported harness error")
	}
}

func TestHandoffManifestJSONRoundTrip(t *testing.T) {
	manifest := HandoffManifest{
		SchemaVersion: "1",
		HandoffID:     "handoff-1",
		Status:        StatusVerified,
		Source: SourceSession{
			ID:      "source-1",
			Harness: AgentHarnessGrokBuild,
			Machine: MachineSnapshot{Hostname: "machine-a", OS: "darwin", Arch: "arm64"},
		},
		Target: TargetSession{
			Harness:     AgentHarnessCodexDesktop,
			ProjectPath: "/tmp/project",
			Machine:     MachineSnapshot{Hostname: "machine-b", OS: "darwin", Arch: "arm64"},
			Status:      StatusVerified,
		},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var decoded HandoffManifest
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Source.Harness != AgentHarnessGrokBuild || decoded.Target.Harness != AgentHarnessCodexDesktop {
		t.Fatalf("unexpected harnesses: %+v", decoded)
	}
	if decoded.Source.Machine.Hostname != "machine-a" || decoded.Target.Machine.Hostname != "machine-b" {
		t.Fatalf("machine snapshots were not preserved: %+v", decoded)
	}
}
