package registry

import (
	"encoding/json"
	"fmt"
	"strings"

	"agent-handoff/internal/model"
)

type SupportLevel string

const (
	SupportFull        SupportLevel = "full"
	SupportPartial     SupportLevel = "partial"
	SupportTextOnly    SupportLevel = "text-only"
	SupportUnsupported SupportLevel = "unsupported"
)

type DirectionCapability struct {
	Source        model.AgentHarness `json:"source"`
	Target        model.AgentHarness `json:"target"`
	Text          SupportLevel       `json:"text"`
	ToolCalls     SupportLevel       `json:"tool_calls"`
	Reasoning     SupportLevel       `json:"reasoning"`
	Attachments   SupportLevel       `json:"attachments"`
	NativeRestore bool               `json:"native_restore"`
	PromptFile    bool               `json:"prompt_file"`
	Verification  SupportLevel       `json:"verification"`
	Notes         string             `json:"notes,omitempty"`
}

func Matrix() []DirectionCapability {
	sources := []model.AgentHarness{
		model.AgentHarnessCodexDesktop,
		model.AgentHarnessCodexCLI,
		model.AgentHarnessGrokBuild,
		model.AgentHarnessClaudeCodeCLI,
	}
	targets := []model.AgentHarness{
		model.AgentHarnessGrokBuild,
		model.AgentHarnessClaudeCodeCLI,
		model.AgentHarnessOpenCodeCLI,
	}
	result := make([]DirectionCapability, 0, len(sources)*(len(targets)+1))
	for _, source := range sources {
		toolCalls, reasoning, notes := SupportPartial, SupportPartial, "source records normalized before Codex injection"
		if source == model.AgentHarnessCodexDesktop || source == model.AgentHarnessCodexCLI {
			toolCalls, reasoning, notes = SupportFull, SupportFull, "Codex App Server native injection"
		}
		result = append(result, DirectionCapability{
			Source: source, Target: model.AgentHarnessCodexDesktop,
			Text: SupportFull, ToolCalls: toolCalls, Reasoning: reasoning,
			Attachments: SupportUnsupported, NativeRestore: true, Verification: SupportFull, Notes: notes,
		})
		for _, target := range targets {
			notes := "no verified native history import API; writes prompt file"
			if target == model.AgentHarnessOpenCodeCLI {
				notes = "OpenCode format/API intentionally unimplemented"
			}
			result = append(result, DirectionCapability{
				Source: source, Target: target,
				Text: SupportFull, ToolCalls: SupportTextOnly, Reasoning: SupportTextOnly,
				Attachments: SupportUnsupported, PromptFile: true, Verification: SupportPartial, Notes: notes,
			})
		}
	}
	return result
}

func Filter(source, target model.AgentHarness) []DirectionCapability {
	result := make([]DirectionCapability, 0)
	for _, capability := range Matrix() {
		if source != "" && capability.Source != source {
			continue
		}
		if target != "" && capability.Target != target {
			continue
		}
		result = append(result, capability)
	}
	return result
}

func JSON(source, target model.AgentHarness) ([]byte, error) {
	return json.MarshalIndent(Filter(source, target), "", "  ")
}

// Validate checks the invariants shared by the executable matrix and target
// registry. It intentionally does not instantiate the Codex client.
func Validate() error {
	seen := make(map[string]struct{})
	for _, capability := range Matrix() {
		key := string(capability.Source) + "\n" + string(capability.Target)
		if _, ok := seen[key]; ok {
			return fmt.Errorf("duplicate capability direction %s -> %s", capability.Source, capability.Target)
		}
		seen[key] = struct{}{}
		if !capability.Source.Valid() || !capability.Target.Valid() {
			return fmt.Errorf("invalid capability harness in %s -> %s", capability.Source, capability.Target)
		}
		if capability.NativeRestore == capability.PromptFile {
			return fmt.Errorf("direction %s -> %s must have exactly one automatic restore mode", capability.Source, capability.Target)
		}
		if capability.NativeRestore != (capability.Target == model.AgentHarnessCodexDesktop) {
			return fmt.Errorf("native restore declaration disagrees with target %s", capability.Target)
		}
		if capability.PromptFile != (capability.Target != model.AgentHarnessCodexDesktop) {
			return fmt.Errorf("prompt-file declaration disagrees with target %s", capability.Target)
		}
	}
	return nil
}

func Markdown(source, target model.AgentHarness) string {
	var builder strings.Builder
	builder.WriteString("# Adapter Capability Matrix\n\n")
	builder.WriteString("Generated from the registry matrix.\n\n")
	builder.WriteString("| Source | Target | Text | Tool calls | Reasoning | Attachments | Native | Prompt-file | Verification |\n")
	builder.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, capability := range Filter(source, target) {
		fmt.Fprintf(&builder, "| `%s` | `%s` | %s | %s | %s | %s | %t | %t | %s |\n", capability.Source, capability.Target, capability.Text, capability.ToolCalls, capability.Reasoning, capability.Attachments, capability.NativeRestore, capability.PromptFile, capability.Verification)
	}
	return builder.String()
}
