package registry

import (
	"context"
	"fmt"
	"strings"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/claude"
	"agent-handoff/internal/codex"
	"agent-handoff/internal/grok"
	"agent-handoff/internal/model"
	"agent-handoff/internal/promptfile"
)

func ParseHarness(value string) (model.AgentHarness, error) {
	harness, err := ParseHarnessOptional(value)
	if err != nil {
		return "", err
	}
	if harness == "" {
		return "", fmt.Errorf("harness is empty")
	}
	return harness, nil
}

func ParseHarnessOptional(value string) (model.AgentHarness, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "":
		return "", nil
	case "codex", "codex-desktop":
		return model.AgentHarnessCodexDesktop, nil
	case "codex-cli":
		return model.AgentHarnessCodexCLI, nil
	case "grok", "grok-build":
		return model.AgentHarnessGrokBuild, nil
	case "claude", "claude-code", "claude-code-cli":
		return model.AgentHarnessClaudeCodeCLI, nil
	case "opencode", "opencode-cli":
		return model.AgentHarnessOpenCodeCLI, nil
	default:
		return "", fmt.Errorf("unsupported harness %q", value)
	}
}

func Source(harness model.AgentHarness) (adapter.SourceAdapter, error) {
	switch harness {
	case model.AgentHarnessCodexDesktop, model.AgentHarnessCodexCLI:
		return codex.Adapter{}, nil
	case model.AgentHarnessGrokBuild:
		return grok.Adapter{}, nil
	case model.AgentHarnessClaudeCodeCLI:
		return claude.Adapter{}, nil
	default:
		return nil, fmt.Errorf("no source adapter registered for %q", harness)
	}
}

func Target(ctx context.Context, harness model.AgentHarness) (adapter.TargetAdapter, error) {
	switch harness {
	case model.AgentHarnessCodexDesktop:
		client, err := codex.NewClient()
		if err != nil {
			return nil, err
		}
		return codex.Adapter{Client: client}, nil
	case model.AgentHarnessGrokBuild, model.AgentHarnessClaudeCodeCLI, model.AgentHarnessOpenCodeCLI:
		return promptfile.Adapter{Harness: harness}, nil
	default:
		return nil, fmt.Errorf("no target adapter registered for %q", harness)
	}
}
