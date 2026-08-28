package capture

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent-handoff/internal/model"
)

const (
	PortableBundleSchema = "2"
	PortableBundleKind   = "agent-handoff-portable-bundle"
)

type PortableBundleManifest struct {
	SchemaVersion string              `json:"schema_version"`
	Kind          string              `json:"kind"`
	BundleID      string              `json:"bundle_id"`
	Source        model.SourceSession `json:"source"`
	Stats         model.HandoffStats  `json:"stats"`
	Artifacts     []model.Artifact    `json:"artifacts"`
	CreatedAt     time.Time           `json:"created_at"`
}

type PortableBundle struct {
	Root     string
	Manifest PortableBundleManifest
	Items    []model.NormalizedItem
}

// WritePortableBundle writes a harness-neutral v2 bundle. The source is
// represented by normalized items; raw source files are optional evidence.
func WritePortableBundle(output string, source model.SourceSession, items []model.NormalizedItem, rawSource string, includeRaw bool) (PortableBundleManifest, error) {
	if strings.TrimSpace(output) == "" {
		return PortableBundleManifest{}, fmt.Errorf("bundle output is empty")
	}
	if len(items) == 0 {
		return PortableBundleManifest{}, fmt.Errorf("normalized items are empty")
	}
	if !source.Harness.Valid() {
		return PortableBundleManifest{}, fmt.Errorf("unsupported source harness %q", source.Harness)
	}
	if strings.TrimSpace(source.ID) == "" {
		return PortableBundleManifest{}, fmt.Errorf("source session id is empty")
	}
	// SessionPath identifies a machine-local private file. It is useful while
	// capturing, but must not be carried into a portable bundle manifest.
	source.SessionPath = ""
	sourceRecords := source.RecordCount
	if sourceRecords == 0 {
		sourceRecords = len(items)
	}
	skippedRecords := sourceRecords - len(items)
	// A single source record can expand into several normalized items (for
	// example a Claude message containing text, thinking and tool blocks).
	if skippedRecords < 0 {
		skippedRecords = 0
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return PortableBundleManifest{}, fmt.Errorf("create bundle directory: %w", err)
	}
	output, err := filepath.Abs(output)
	if err != nil {
		return PortableBundleManifest{}, fmt.Errorf("resolve bundle output: %w", err)
	}
	itemsPath := filepath.Join(output, "normalized-items.jsonl")
	if err := writeNormalizedItems(itemsPath, items); err != nil {
		return PortableBundleManifest{}, err
	}
	itemsArtifact, err := portableFileArtifact(itemsPath, "normalized-items.jsonl", "normalized-items")
	if err != nil {
		return PortableBundleManifest{}, err
	}
	artifacts := []model.Artifact{itemsArtifact}
	if includeRaw {
		rawArtifacts, err := copyRawSource(rawSource, filepath.Join(output, "raw"))
		if err != nil {
			return PortableBundleManifest{}, err
		}
		artifacts = append(artifacts, rawArtifacts...)
	}
	bundleID := bundleID(source, itemsArtifact.SHA256)
	manifest := PortableBundleManifest{
		SchemaVersion: PortableBundleSchema,
		Kind:          PortableBundleKind,
		BundleID:      bundleID,
		Source:        source,
		Stats: model.HandoffStats{
			SourceRecords:   sourceRecords,
			NormalizedItems: len(items),
			SkippedRecords:  skippedRecords,
		},
		Artifacts: artifacts,
		CreatedAt: time.Now().UTC(),
	}
	manifestPath := filepath.Join(output, "manifest.json")
	if err := writeJSONFile(manifestPath, manifest); err != nil {
		return PortableBundleManifest{}, fmt.Errorf("write bundle manifest: %w", err)
	}
	checksums, err := checksumsForBundle(output, manifest)
	if err != nil {
		return PortableBundleManifest{}, err
	}
	if err := os.WriteFile(filepath.Join(output, "checksums.txt"), []byte(checksums), 0o644); err != nil {
		return PortableBundleManifest{}, fmt.Errorf("write bundle checksums: %w", err)
	}
	return manifest, nil
}

// LoadAndVerifyBundle verifies every declared artifact before parsing items.
func LoadAndVerifyBundle(root string) (PortableBundle, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return PortableBundle{}, fmt.Errorf("resolve bundle root: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return PortableBundle{}, fmt.Errorf("stat bundle root: %w", err)
	}
	if !info.IsDir() {
		return PortableBundle{}, fmt.Errorf("bundle root is not a directory")
	}
	manifestData, err := readRegularFile(root, "manifest.json")
	if err != nil {
		return PortableBundle{}, fmt.Errorf("read bundle manifest: %w", err)
	}
	var manifest PortableBundleManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return PortableBundle{}, fmt.Errorf("decode bundle manifest: %w", err)
	}
	if manifest.SchemaVersion != PortableBundleSchema || manifest.Kind != PortableBundleKind {
		return PortableBundle{}, fmt.Errorf("unsupported bundle schema/kind: %q/%q", manifest.SchemaVersion, manifest.Kind)
	}
	if manifest.BundleID == "" || len(manifest.Artifacts) == 0 {
		return PortableBundle{}, fmt.Errorf("bundle manifest is incomplete")
	}
	if !manifest.Source.Harness.Valid() || strings.TrimSpace(manifest.Source.ID) == "" {
		return PortableBundle{}, fmt.Errorf("bundle source session is incomplete")
	}
	if manifest.Source.SessionPath != "" {
		return PortableBundle{}, fmt.Errorf("portable manifest contains machine-local source session path")
	}
	checksums, err := readChecksums(filepath.Join(root, "checksums.txt"))
	if err != nil {
		return PortableBundle{}, err
	}
	if err := verifyFile(root, "manifest.json", manifestData, checksums); err != nil {
		return PortableBundle{}, err
	}
	itemsPath := ""
	normalizedArtifactCount := 0
	seenArtifacts := make(map[string]struct{}, len(manifest.Artifacts))
	for _, artifact := range manifest.Artifacts {
		if err := validateArtifactPath(artifact.Path); err != nil {
			return PortableBundle{}, err
		}
		if artifact.Path == "manifest.json" || artifact.Path == "checksums.txt" {
			return PortableBundle{}, fmt.Errorf("artifact path collides with bundle metadata: %q", artifact.Path)
		}
		if _, exists := seenArtifacts[artifact.Path]; exists {
			return PortableBundle{}, fmt.Errorf("duplicate artifact path %q", artifact.Path)
		}
		seenArtifacts[artifact.Path] = struct{}{}
		if len(artifact.SHA256) != sha256.Size*2 {
			return PortableBundle{}, fmt.Errorf("artifact %q has invalid SHA-256", artifact.Path)
		}
		if _, err := hex.DecodeString(artifact.SHA256); err != nil {
			return PortableBundle{}, fmt.Errorf("artifact %q has invalid SHA-256: %w", artifact.Path, err)
		}
		if artifact.Size < 0 {
			return PortableBundle{}, fmt.Errorf("artifact %q has negative size", artifact.Path)
		}
		data, err := readRegularFile(root, artifact.Path)
		if err != nil {
			return PortableBundle{}, fmt.Errorf("read artifact %q: %w", artifact.Path, err)
		}
		if int64(len(data)) != artifact.Size {
			return PortableBundle{}, fmt.Errorf("artifact %q size mismatch", artifact.Path)
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != artifact.SHA256 {
			return PortableBundle{}, fmt.Errorf("artifact %q SHA-256 mismatch", artifact.Path)
		}
		if err := verifyFile(root, artifact.Path, data, checksums); err != nil {
			return PortableBundle{}, err
		}
		if artifact.Kind == "normalized-items" {
			normalizedArtifactCount++
			itemsPath = artifact.Path
		}
	}
	if normalizedArtifactCount == 0 {
		return PortableBundle{}, fmt.Errorf("bundle has no normalized-items artifact")
	}
	if normalizedArtifactCount > 1 {
		return PortableBundle{}, fmt.Errorf("bundle has multiple normalized-items artifacts")
	}
	if expected := bundleID(manifest.Source, manifestArtifactSHA(manifest, itemsPath)); expected != manifest.BundleID {
		return PortableBundle{}, fmt.Errorf("bundle_id mismatch: manifest=%q expected=%q", manifest.BundleID, expected)
	}
	if manifest.Stats.SourceRecords < 0 || manifest.Stats.NormalizedItems < 0 || manifest.Stats.SkippedRecords < 0 {
		return PortableBundle{}, fmt.Errorf("manifest statistics are inconsistent")
	}
	expectedChecksums := make(map[string]struct{}, len(manifest.Artifacts)+1)
	expectedChecksums["manifest.json"] = struct{}{}
	for _, artifact := range manifest.Artifacts {
		expectedChecksums[filepath.ToSlash(artifact.Path)] = struct{}{}
	}
	if len(checksums) != len(expectedChecksums) {
		return PortableBundle{}, fmt.Errorf("checksums contain unexpected or missing entries")
	}
	for path := range checksums {
		if _, ok := expectedChecksums[path]; !ok {
			return PortableBundle{}, fmt.Errorf("checksums contain unexpected path %q", path)
		}
	}
	items, err := loadNormalizedItems(filepath.Join(root, itemsPath))
	if err != nil {
		return PortableBundle{}, err
	}
	if len(items) == 0 {
		return PortableBundle{}, fmt.Errorf("normalized-items artifact is empty")
	}
	if manifest.Stats.NormalizedItems != len(items) {
		return PortableBundle{}, fmt.Errorf("manifest normalized item count %d does not match artifact count %d", manifest.Stats.NormalizedItems, len(items))
	}
	return PortableBundle{Root: root, Manifest: manifest, Items: items}, nil
}

func manifestArtifactSHA(manifest PortableBundleManifest, path string) string {
	for _, artifact := range manifest.Artifacts {
		if artifact.Path == path {
			return artifact.SHA256
		}
	}
	return ""
}

func writeNormalizedItems(path string, items []model.NormalizedItem) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create normalized items: %w", err)
	}
	encoder := json.NewEncoder(file)
	for _, item := range items {
		if err := encoder.Encode(item); err != nil {
			_ = file.Close()
			return fmt.Errorf("write normalized item: %w", err)
		}
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close normalized items: %w", err)
	}
	return nil
}

func loadNormalizedItems(path string) ([]model.NormalizedItem, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open normalized items: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 64*1024*1024)
	items := make([]model.NormalizedItem, 0)
	line := 0
	for scanner.Scan() {
		line++
		if strings.TrimSpace(scanner.Text()) == "" {
			continue
		}
		var item model.NormalizedItem
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return nil, fmt.Errorf("decode normalized item line %d: %w", line, err)
		}
		items = append(items, item)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read normalized items: %w", err)
	}
	return items, nil
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func portableFileArtifact(path, relative, kind string) (model.Artifact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return model.Artifact{}, fmt.Errorf("read artifact: %w", err)
	}
	digest := sha256.Sum256(data)
	return model.Artifact{Kind: kind, Path: relative, SHA256: hex.EncodeToString(digest[:]), Size: int64(len(data))}, nil
}

func bundleID(source model.SourceSession, itemsSHA string) string {
	hash := sha256.New()
	_, _ = io.WriteString(hash, PortableBundleSchema+"\n")
	_, _ = io.WriteString(hash, string(source.Harness)+"\n"+source.ID+"\n"+source.UpdatedAt.UTC().Format(time.RFC3339Nano)+"\n"+itemsSHA)
	return hex.EncodeToString(hash.Sum(nil))
}

func copyRawSource(sourcePath, output string) ([]model.Artifact, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return nil, fmt.Errorf("raw source path is empty")
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("stat raw source: %w", err)
	}
	if err := os.MkdirAll(output, 0o755); err != nil {
		return nil, fmt.Errorf("create raw artifact directory: %w", err)
	}
	paths := make([]string, 0)
	if info.IsDir() {
		entries, err := os.ReadDir(sourcePath)
		if err != nil {
			return nil, fmt.Errorf("read raw source directory: %w", err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			paths = append(paths, filepath.Join(sourcePath, entry.Name()))
		}
	} else {
		paths = append(paths, sourcePath)
	}
	sort.Strings(paths)
	artifacts := make([]model.Artifact, 0, len(paths))
	for _, path := range paths {
		name := filepath.Base(path)
		destination := filepath.Join(output, name)
		if err := copyFile(path, destination); err != nil {
			return nil, err
		}
		artifact, err := portableFileArtifact(destination, filepath.ToSlash(filepath.Join("raw", name)), "raw-session")
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, artifact)
	}
	if len(artifacts) == 0 {
		return nil, fmt.Errorf("raw source has no regular files")
	}
	return artifacts, nil
}

func copyFile(source, destination string) error {
	in, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open raw source %q: %w", source, err)
	}
	defer in.Close()
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create raw artifact: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("copy raw source: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close raw artifact: %w", err)
	}
	return nil
}

func checksumsForBundle(root string, manifest PortableBundleManifest) (string, error) {
	paths := make([]string, 0, len(manifest.Artifacts)+1)
	paths = append(paths, "manifest.json")
	for _, artifact := range manifest.Artifacts {
		paths = append(paths, artifact.Path)
	}
	sort.Strings(paths)
	var builder strings.Builder
	for _, relative := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			return "", fmt.Errorf("read checksum target %q: %w", relative, err)
		}
		digest := sha256.Sum256(data)
		fmt.Fprintf(&builder, "%s  %s\n", hex.EncodeToString(digest[:]), relative)
	}
	return builder.String(), nil
}

func readChecksums(path string) (map[string]string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("read bundle checksums: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("read bundle checksums: checksums file is not a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read bundle checksums: %w", err)
	}
	result := make(map[string]string)
	for lineNumber, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 2 || len(parts[0]) != sha256.Size*2 {
			return nil, fmt.Errorf("invalid checksum line %d", lineNumber+1)
		}
		if _, err := hex.DecodeString(parts[0]); err != nil {
			return nil, fmt.Errorf("invalid checksum line %d: %w", lineNumber+1, err)
		}
		if err := validateArtifactPath(parts[1]); err != nil && parts[1] != "manifest.json" {
			return nil, fmt.Errorf("invalid checksum path on line %d: %w", lineNumber+1, err)
		}
		if _, exists := result[parts[1]]; exists {
			return nil, fmt.Errorf("duplicate checksum path %q", parts[1])
		}
		result[parts[1]] = parts[0]
	}
	return result, nil
}

func verifyFile(root, relative string, data []byte, checksums map[string]string) error {
	digest := sha256.Sum256(data)
	expected, ok := checksums[filepath.ToSlash(relative)]
	if !ok || expected != hex.EncodeToString(digest[:]) {
		return fmt.Errorf("checksum mismatch for %q", relative)
	}
	return nil
}

func validateArtifactPath(relative string) error {
	if relative == "" || filepath.IsAbs(relative) || filepath.Base(relative) == "." || filepath.Base(relative) == ".." {
		return fmt.Errorf("invalid artifact path %q", relative)
	}
	clean := filepath.Clean(filepath.FromSlash(relative))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("artifact path escapes bundle: %q", relative)
	}
	if filepath.ToSlash(clean) != filepath.ToSlash(relative) {
		return fmt.Errorf("artifact path is not canonical: %q", relative)
	}
	return nil
}

func readRegularFile(root, relative string) ([]byte, error) {
	if err := validateArtifactPath(relative); err != nil {
		return nil, err
	}
	path := filepath.Join(root, filepath.FromSlash(relative))
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("artifact is not a regular file")
	}
	return os.ReadFile(path)
}
