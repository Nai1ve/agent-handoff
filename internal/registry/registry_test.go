package registry

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"agent-handoff/internal/model"
)

func TestSourceRegistry(t *testing.T) {
	for _, harness := range []model.AgentHarness{model.AgentHarnessCodexDesktop, model.AgentHarnessCodexCLI, model.AgentHarnessGrokBuild, model.AgentHarnessClaudeCodeCLI} {
		adapter, err := Source(harness)
		if err != nil || adapter.AgentHarness() == "" {
			t.Fatalf("source %q was not registered: adapter=%T err=%v", harness, adapter, err)
		}
	}
	if _, err := Source(model.AgentHarnessOpenCodeCLI); err == nil {
		t.Fatal("OpenCode source should remain unimplemented")
	}
}

func TestTargetRegistry(t *testing.T) {
	adapter, err := Target(context.Background(), model.AgentHarnessOpenCodeCLI)
	if err != nil || adapter.AgentHarness() != model.AgentHarnessOpenCodeCLI {
		t.Fatalf("OpenCode prompt target was not registered: adapter=%T err=%v", adapter, err)
	}
	if _, err := Target(context.Background(), model.AgentHarnessCodexCLI); err == nil {
		t.Fatal("Codex CLI should not be treated as a native target")
	}
}

func TestCapabilityMatrix(t *testing.T) {
	all := Matrix()
	if len(all) != 16 {
		t.Fatalf("expected core directions, got %d", len(all))
	}
	if len(Filter(model.AgentHarnessCodexDesktop, model.AgentHarnessOpenCodeCLI)) != 1 {
		t.Fatal("expected Codex -> OpenCode direction")
	}
	if got := Markdown(model.AgentHarnessCodexDesktop, model.AgentHarnessOpenCodeCLI); got == "" || len(got) < 100 {
		t.Fatalf("unexpected markdown matrix: %q", got)
	}
	if _, err := JSON("", ""); err != nil {
		t.Fatal(err)
	}
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCapabilityMatrixDocumentationMatchesRegistry(t *testing.T) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve registry test location")
	}
	docPath := filepath.Join(filepath.Dir(sourceFile), "..", "..", "docs", "capability-matrix.md")
	doc, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(Markdown("", ""), "\n") {
		if strings.HasPrefix(line, "| `") && !strings.Contains(string(doc), line) {
			t.Fatalf("capability documentation is missing generated row: %s", line)
		}
	}
}
