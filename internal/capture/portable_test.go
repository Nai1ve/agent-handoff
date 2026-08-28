package capture

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-handoff/internal/model"
)

func TestPortableBundleRoundTrip(t *testing.T) {
	rawPath := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(rawPath, []byte(`{"type":"message","text":"raw"}`), 0644); err != nil {
		t.Fatal(err)
	}
	source := model.SourceSession{
		SchemaVersion: "1",
		ID:            "session-1",
		Harness:       model.AgentHarnessCodexDesktop,
		SessionPath:   "/private/source/rollout.jsonl",
		CWD:           "/tmp/project",
		UpdatedAt:     time.Date(2026, 8, 28, 1, 2, 3, 0, time.UTC),
		RecordCount:   2,
	}
	items := []model.NormalizedItem{{
		ID:       "item-1",
		Sequence: 1,
		Kind:     model.ItemKindMessage,
		Role:     model.RoleUser,
		Content:  []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}
	root := filepath.Join(t.TempDir(), "bundle")
	manifest, err := WritePortableBundle(root, source, items, rawPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != PortableBundleSchema || manifest.Kind != PortableBundleKind || manifest.BundleID == "" {
		t.Fatalf("unexpected portable manifest: %+v", manifest)
	}
	if manifest.Source.SessionPath != "" {
		t.Fatal("portable manifest leaked source session path")
	}
	loaded, err := LoadAndVerifyBundle(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Manifest.BundleID != manifest.BundleID || len(loaded.Items) != 1 || loaded.Items[0].Content[0].Text != "hello" {
		t.Fatalf("unexpected loaded bundle: %+v", loaded)
	}
	if _, err := os.Stat(filepath.Join(root, "raw", filepath.Base(rawPath))); err != nil {
		t.Fatalf("raw artifact was not written: %v", err)
	}
}

func TestPortableBundleOmitsRawByDefault(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	_, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessGrokBuild}, []model.NormalizedItem{{
		Kind: model.ItemKindMessage,
		Role: model.RoleUser,
		Content: []model.ContentPart{{
			Kind: model.ContentKindText,
			Text: "hello",
		}},
	}}, filepath.Join(t.TempDir(), "does-not-exist"), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "raw")); !os.IsNotExist(err) {
		t.Fatalf("raw directory exists without includeRaw: %v", err)
	}
}

func TestPortableBundleAllowsExpandedNormalizedItems(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	items := []model.NormalizedItem{
		{Kind: model.ItemKindMessage, Role: model.RoleAssistant, Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "text"}}},
		{Kind: model.ItemKindReasoning, Role: model.RoleAssistant, Reasoning: &model.Reasoning{Summary: "thinking"}},
	}
	manifest, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessClaudeCodeCLI, RecordCount: 1}, items, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Stats.SourceRecords != 1 || manifest.Stats.NormalizedItems != 2 || manifest.Stats.SkippedRecords != 0 {
		t.Fatalf("unexpected expanded-item stats: %+v", manifest.Stats)
	}
	if _, err := LoadAndVerifyBundle(root); err != nil {
		t.Fatal(err)
	}
}

func TestPortableBundleRejectsTampering(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	_, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessClaudeCodeCLI}, []model.NormalizedItem{{
		Kind:    model.ItemKindMessage,
		Role:    model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	itemsPath := filepath.Join(root, "normalized-items.jsonl")
	if err := os.WriteFile(itemsPath, []byte(`{"id":"item-1","sequence":1,"kind":"message","role":"user","content":[{"kind":"text","text":"tampered"}]}`+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAndVerifyBundle(root); err == nil || !strings.Contains(err.Error(), "size mismatch") && !strings.Contains(err.Error(), "SHA-256 mismatch") && !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected tampering error, got %v", err)
	}
}

func TestPortableBundleRejectsLegacySchema(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(`{"schema_version":"1","kind":"codex-response-items-bundle"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAndVerifyBundle(root); err == nil || !strings.Contains(err.Error(), "unsupported bundle schema") {
		t.Fatalf("expected legacy schema error, got %v", err)
	}
}

func TestPortableBundleRejectsMissingArtifact(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	if _, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessCodexDesktop}, []model.NormalizedItem{{
		Kind: model.ItemKindMessage, Role: model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, "", false); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "normalized-items.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAndVerifyBundle(root); err == nil || !strings.Contains(err.Error(), "read artifact") {
		t.Fatalf("expected missing artifact error, got %v", err)
	}
}

func TestPortableBundleRejectsSymlinkArtifact(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, []byte("outside\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessCodexDesktop}, []model.NormalizedItem{{
		Kind: model.ItemKindMessage, Role: model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, "", false); err != nil {
		t.Fatal(err)
	}
	itemsPath := filepath.Join(root, "normalized-items.jsonl")
	if err := os.Remove(itemsPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, itemsPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := LoadAndVerifyBundle(root); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatalf("expected symlink rejection, got %v", err)
	}
}

func TestPortableBundleRejectsExtraChecksum(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	if _, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessCodexDesktop}, []model.NormalizedItem{{
		Kind: model.ItemKindMessage, Role: model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, "", false); err != nil {
		t.Fatal(err)
	}
	checksumsPath := filepath.Join(root, "checksums.txt")
	data, err := os.ReadFile(checksumsPath)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, []byte(fmt.Sprintf("%s  extra.txt\n", strings.Repeat("0", sha256.Size*2)))...)
	if err := os.WriteFile(checksumsPath, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAndVerifyBundle(root); err == nil || !strings.Contains(err.Error(), "unexpected or missing") {
		t.Fatalf("expected extra checksum error, got %v", err)
	}
}

func TestPortableBundleRejectsBundleIDMismatch(t *testing.T) {
	root := filepath.Join(t.TempDir(), "bundle")
	if _, err := WritePortableBundle(root, model.SourceSession{ID: "session-1", Harness: model.AgentHarnessCodexDesktop}, []model.NormalizedItem{{
		Kind: model.ItemKindMessage, Role: model.RoleUser,
		Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
	}}, "", false); err != nil {
		t.Fatal(err)
	}
	var manifest PortableBundleManifest
	manifestData, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.BundleID = strings.Repeat("f", sha256.Size*2)
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), mustJSON(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := rewriteManifestChecksum(root); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAndVerifyBundle(root); err == nil || !strings.Contains(err.Error(), "bundle_id mismatch") {
		t.Fatalf("expected bundle id mismatch, got %v", err)
	}
}

func TestPortableBundleIDIsDeterministic(t *testing.T) {
	source := model.SourceSession{ID: "session-1", Harness: model.AgentHarnessCodexDesktop, UpdatedAt: time.Unix(10, 0).UTC()}
	items := []model.NormalizedItem{{ID: "item-1", Sequence: 1, Kind: model.ItemKindMessage, Role: model.RoleUser, Content: []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}}}}
	first, err := WritePortableBundle(filepath.Join(t.TempDir(), "one"), source, items, "", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := WritePortableBundle(filepath.Join(t.TempDir(), "two"), source, items, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if first.BundleID != second.BundleID {
		t.Fatalf("bundle ID is not deterministic: %q != %q", first.BundleID, second.BundleID)
	}
}

func mustJSON(value any) []byte {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		panic(err)
	}
	return append(data, '\n')
}

func rewriteManifestChecksum(root string) error {
	manifest, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(manifest)
	checksums, err := os.ReadFile(filepath.Join(root, "checksums.txt"))
	if err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSpace(string(checksums)), "\n")
	for index, line := range lines {
		if strings.HasSuffix(line, "  manifest.json") {
			lines[index] = hex.EncodeToString(digest[:]) + "  manifest.json"
		}
	}
	return os.WriteFile(filepath.Join(root, "checksums.txt"), []byte(strings.Join(lines, "\n")+"\n"), 0644)
}
