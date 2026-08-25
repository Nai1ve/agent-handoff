package capture

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"agent-handoff/internal/model"
)

// WriteBundle writes a portable Codex response-items bundle. The source path
// is intentionally omitted from the manifest because it is machine-local.
func WriteBundle(output string, source model.SourceSession, items []json.RawMessage) (BundleManifest, error) {
	if output == "" {
		return BundleManifest{}, fmt.Errorf("bundle output is empty")
	}
	if len(items) == 0 {
		return BundleManifest{}, fmt.Errorf("bundle items are empty")
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return BundleManifest{}, fmt.Errorf("create bundle directory: %w", err)
	}

	itemsPath := filepath.Join(output, "response-items.jsonl")
	itemsFile, err := os.OpenFile(itemsPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return BundleManifest{}, fmt.Errorf("create response items: %w", err)
	}
	for _, item := range items {
		if _, err := itemsFile.Write(append(item, '\n')); err != nil {
			_ = itemsFile.Close()
			return BundleManifest{}, fmt.Errorf("write response items: %w", err)
		}
	}
	if err := itemsFile.Close(); err != nil {
		return BundleManifest{}, fmt.Errorf("close response items: %w", err)
	}

	artifact, err := fileArtifact(itemsPath, "response-items.jsonl")
	if err != nil {
		return BundleManifest{}, err
	}
	source.SessionPath = ""
	now := time.Now().UTC()
	manifest := BundleManifest{
		SchemaVersion: "1",
		Kind:          "codex-response-items-bundle",
		CaptureID:     fmt.Sprintf("%s-%d", source.ID, now.UnixNano()),
		Source:        source,
		Stats: model.HandoffStats{
			SourceRecords:   source.RecordCount,
			NormalizedItems: len(items),
			InjectedItems:   len(items),
			SkippedRecords:  source.RecordCount - len(items),
		},
		Artifacts: []model.Artifact{artifact},
		CreatedAt: now,
	}

	manifestPath := filepath.Join(output, "manifest.json")
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BundleManifest{}, fmt.Errorf("encode bundle manifest: %w", err)
	}
	if err := os.WriteFile(manifestPath, append(data, '\n'), 0o644); err != nil {
		return BundleManifest{}, fmt.Errorf("write bundle manifest: %w", err)
	}
	checksums, err := checksumFile(itemsPath, manifestPath)
	if err != nil {
		return BundleManifest{}, err
	}
	if err := os.WriteFile(filepath.Join(output, "checksums.txt"), []byte(checksums), 0o644); err != nil {
		return BundleManifest{}, fmt.Errorf("write bundle checksums: %w", err)
	}
	return manifest, nil
}

func fileArtifact(path string, relative string) (model.Artifact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return model.Artifact{}, fmt.Errorf("read artifact: %w", err)
	}
	digest := sha256.Sum256(data)
	return model.Artifact{
		Kind:   "response-items",
		Path:   relative,
		SHA256: hex.EncodeToString(digest[:]),
		Size:   int64(len(data)),
	}, nil
}

func checksumFile(paths ...string) (string, error) {
	result := ""
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read checksum file: %w", err)
		}
		digest := sha256.Sum256(data)
		result += hex.EncodeToString(digest[:]) + "  " + filepath.Base(path) + "\n"
	}
	return result, nil
}
