package restore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/capture"
	"agent-handoff/internal/model"
	"agent-handoff/internal/repository"
)

type Options struct {
	TargetHarness           model.AgentHarness
	ProjectPath             string
	Mode                    model.RestoreMode
	Prompt                  string
	Title                   string
	OutputDir               string
	DryRun                  bool
	Force                   bool
	AllowRepositoryMismatch bool
}

type Result struct {
	Manifest model.HandoffManifest
	Prepared model.PreparedHandoff
	Reused   bool
}

type journal struct {
	SchemaVersion string             `json:"schema_version"`
	Key           string             `json:"key"`
	BundleID      string             `json:"bundle_id"`
	TargetHarness model.AgentHarness `json:"target_harness"`
	ProjectPath   string             `json:"project_path"`
	Attempts      []journalAttempt   `json:"attempts"`
}

type journalAttempt struct {
	ID        string               `json:"id"`
	Status    HandoffJournalStatus `json:"status"`
	Target    model.TargetSession  `json:"target"`
	Error     string               `json:"error,omitempty"`
	StartedAt time.Time            `json:"started_at"`
	UpdatedAt time.Time            `json:"updated_at"`
}

type HandoffJournalStatus string

const (
	JournalRunning   HandoffJournalStatus = "running"
	JournalSucceeded HandoffJournalStatus = "succeeded"
	JournalFailed    HandoffJournalStatus = "failed"
)

const journalSchema = "1"

// A lock older than this is considered abandoned and can be taken over. A
// normal restore should finish well within this window; the journal remains
// the durable record if a process is interrupted.
const staleLockAfter = time.Hour

func Execute(ctx context.Context, bundle capture.PortableBundle, targetAdapter adapter.TargetAdapter, options Options) (Result, error) {
	if targetAdapter == nil {
		return Result{}, errors.New("target adapter is nil")
	}
	if options.ProjectPath == "" {
		return Result{}, errors.New("target project path is empty")
	}
	projectPath, err := canonicalProjectPath(options.ProjectPath)
	if err != nil {
		return Result{}, fmt.Errorf("resolve target project path: %w", err)
	}
	if options.TargetHarness == "" {
		options.TargetHarness = targetAdapter.AgentHarness()
	}
	if options.TargetHarness != targetAdapter.AgentHarness() {
		return Result{}, fmt.Errorf("target adapter %q does not match requested harness %q", targetAdapter.AgentHarness(), options.TargetHarness)
	}
	mode, err := resolveMode(targetAdapter.Capabilities(), options.Mode)
	if err != nil {
		return Result{}, err
	}
	targetRepo, _ := repository.Snapshot(ctx, projectPath)
	warnings, err := compareRepositories(bundle.Manifest.Source.Repository, targetRepo, options.AllowRepositoryMismatch)
	if err != nil {
		return Result{}, err
	}
	target := model.TargetSession{
		SchemaVersion: "1",
		Harness:       options.TargetHarness,
		ProjectPath:   projectPath,
		Machine:       model.CurrentMachineSnapshot(),
		Repository:    targetRepo,
		Title:         options.Title,
		Adapter:       fmt.Sprintf("portable-bundle-to-%s", options.TargetHarness),
	}
	target.Verification.Checks = append(target.Verification.Checks, warnings...)
	outputDir := options.OutputDir
	if outputDir == "" && mode == model.RestoreModePromptFile {
		outputDir = filepath.Join(projectPath, ".handoff", "local", "context")
	}
	prepared, err := targetAdapter.Prepare(ctx, target, bundle.Items, model.RestoreOptions{
		Mode:           mode,
		Prompt:         options.Prompt,
		Title:          options.Title,
		OutputDir:      outputDir,
		OutputFileName: promptFileName(bundle.Manifest.BundleID, mode),
		DryRun:         options.DryRun,
	})
	if err != nil {
		return Result{}, fmt.Errorf("prepare restore: %w", err)
	}
	key := idempotencyKey(bundle.Manifest.BundleID, options.TargetHarness, projectPath, mode)
	manifest := buildManifest(bundle, prepared.Target, prepared, key)
	if options.DryRun {
		manifest.Status = model.StatusPlanned
		manifest.Target.Status = model.StatusPlanned
		manifest.Target.Verification.Passed = true
		manifest.Target.Verification.Checks = append(manifest.Target.Verification.Checks, "dry_run")
		return Result{Manifest: manifest, Prepared: prepared}, nil
	}
	if err := EnsureLocalExclude(targetRepo.Root); err != nil {
		return Result{}, err
	}

	journalDir := filepath.Join(projectPath, ".handoff", "local", "restores")
	if err := os.MkdirAll(journalDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create restore journal directory: %w", err)
	}
	journalPath := filepath.Join(journalDir, key+".json")
	lockPath := journalPath + ".lock"
	if err := acquireLock(lockPath, options.Force); err != nil {
		return Result{}, err
	}
	defer os.Remove(lockPath)
	state, err := loadJournal(journalPath)
	if err != nil {
		return Result{}, err
	}
	if state != nil && !options.Force {
		if latest, ok := state.latest(); ok && latest.Status == JournalSucceeded {
			manifest.Target = latest.Target
			manifest.Status = latest.Target.Status
			manifest.Stats.InjectedItems = latest.Target.InjectedItems
			manifest.UpdatedAt = latest.UpdatedAt
			return Result{Manifest: manifest, Prepared: prepared, Reused: true}, nil
		}
	}
	if state == nil {
		state = &journal{SchemaVersion: journalSchema, Key: key, BundleID: bundle.Manifest.BundleID, TargetHarness: options.TargetHarness, ProjectPath: projectPath}
	}
	attempt := journalAttempt{ID: fmt.Sprintf("%s-%d", key, time.Now().UnixNano()), Status: JournalRunning, Target: prepared.Target, StartedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	state.Attempts = append(state.Attempts, attempt)
	if err := writeJournal(journalPath, *state); err != nil {
		return Result{}, err
	}

	restored, restoreErr := targetAdapter.Restore(ctx, prepared)
	state.Attempts[len(state.Attempts)-1].Target = restored
	state.Attempts[len(state.Attempts)-1].UpdatedAt = time.Now().UTC()
	if restoreErr == nil && restored.Status == model.StatusFailed {
		if len(restored.Verification.Errors) > 0 {
			restoreErr = errors.New(strings.Join(restored.Verification.Errors, "; "))
		} else {
			restoreErr = errors.New("target adapter reported failed restore")
		}
	}
	if restoreErr != nil {
		state.Attempts[len(state.Attempts)-1].Status = JournalFailed
		state.Attempts[len(state.Attempts)-1].Error = restoreErr.Error()
		_ = writeJournal(journalPath, *state)
		return Result{}, restoreErr
	}
	state.Attempts[len(state.Attempts)-1].Status = JournalSucceeded
	if err := writeJournal(journalPath, *state); err != nil {
		return Result{}, err
	}
	manifest.Target = restored
	manifest.Status = restored.Status
	manifest.Stats.InjectedItems = restored.InjectedItems
	manifest.UpdatedAt = time.Now().UTC()
	return Result{Manifest: manifest, Prepared: prepared}, nil
}

func canonicalProjectPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if resolved, resolveErr := filepath.EvalSymlinks(abs); resolveErr == nil {
		return filepath.Clean(resolved), nil
	}
	return abs, nil
}

func promptFileName(bundleID string, mode model.RestoreMode) string {
	if mode != model.RestoreModePromptFile || bundleID == "" {
		return ""
	}
	return bundleID + ".md"
}

func resolveMode(capabilities model.AdapterCapabilities, requested model.RestoreMode) (model.RestoreMode, error) {
	if requested == "" || requested == model.RestoreMode("auto") {
		if capabilities.NativeRestore {
			return model.RestoreModeNative, nil
		}
		if capabilities.PromptFileRestore {
			return model.RestoreModePromptFile, nil
		}
		return "", errors.New("target adapter has no automatic restore mode")
	}
	switch requested {
	case model.RestoreModeNative:
		if !capabilities.NativeRestore {
			return "", errors.New("target adapter does not support native restore")
		}
	case model.RestoreModePromptFile:
		if !capabilities.PromptFileRestore {
			return "", errors.New("target adapter does not support prompt-file restore")
		}
	case model.RestoreModeManual:
		return "", errors.New("manual restore is not automated by this command")
	default:
		return "", fmt.Errorf("unsupported restore mode %q", requested)
	}
	return requested, nil
}

func compareRepositories(source, target model.RepositorySnapshot, allowMismatch bool) ([]string, error) {
	checks := make([]string, 0)
	if source.Remote != "" && target.Remote != "" && source.Remote != target.Remote {
		if !allowMismatch {
			return nil, fmt.Errorf("repository remote mismatch: source=%q target=%q", source.Remote, target.Remote)
		}
		checks = append(checks, "repository_remote_mismatch_allowed")
	}
	if source.Commit != "" && target.Commit != "" && source.Commit != target.Commit {
		checks = append(checks, "repository_commit_mismatch")
	}
	return checks, nil
}

func idempotencyKey(bundleID string, target model.AgentHarness, project string, mode model.RestoreMode) string {
	if canonical, err := canonicalProjectPath(project); err == nil {
		project = canonical
	}
	hash := sha256.Sum256([]byte(bundleID + "\n" + string(target) + "\n" + project + "\n" + string(mode)))
	return hex.EncodeToString(hash[:])
}

func buildManifest(bundle capture.PortableBundle, target model.TargetSession, prepared model.PreparedHandoff, handoffID string) model.HandoffManifest {
	now := time.Now().UTC()
	artifacts := append([]model.Artifact(nil), bundle.Manifest.Artifacts...)
	artifacts = append(artifacts, prepared.Artifacts...)
	return model.HandoffManifest{
		SchemaVersion: "1",
		HandoffID:     handoffID,
		Status:        model.StatusPlanned,
		Source:        bundle.Manifest.Source,
		Target:        target,
		Artifacts:     artifacts,
		Stats:         bundle.Manifest.Stats,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

func loadJournal(path string) (*journal, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read restore journal: %w", err)
	}
	var state journal
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("decode restore journal: %w", err)
	}
	if state.SchemaVersion != journalSchema {
		return nil, fmt.Errorf("unsupported restore journal schema %q", state.SchemaVersion)
	}
	return &state, nil
}

func (state journal) latest() (journalAttempt, bool) {
	if len(state.Attempts) == 0 {
		return journalAttempt{}, false
	}
	return state.Attempts[len(state.Attempts)-1], true
}

func writeJournal(path string, state journal) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode restore journal: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".restore-journal-*.tmp")
	if err != nil {
		return fmt.Errorf("create restore journal temp file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if _, err := temp.Write(append(data, '\n')); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write restore journal: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close restore journal: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace restore journal: %w", err)
	}
	return nil
}

func acquireLock(path string, force bool) error {
	_ = force // --force controls journal reuse; active locks are never bypassed.
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			if !os.IsExist(err) {
				return fmt.Errorf("acquire restore lock: %w", err)
			}
			info, statErr := os.Stat(path)
			if statErr != nil {
				return fmt.Errorf("inspect existing restore lock: %w", statErr)
			}
			if time.Since(info.ModTime()) <= staleLockAfter {
				return fmt.Errorf("restore is already running for this bundle and target")
			}
			// Rename first so a concurrent process cannot observe a removed lock and
			// create a second active restore in the same window.
			stalePath := fmt.Sprintf("%s.stale-%d", path, time.Now().UnixNano())
			if renameErr := os.Rename(path, stalePath); renameErr != nil {
				if os.IsNotExist(renameErr) {
					continue
				}
				return fmt.Errorf("take over stale restore lock: %w", renameErr)
			}
			_ = os.Remove(stalePath)
			continue
		}
		if _, err := file.WriteString(time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			_ = file.Close()
			_ = os.Remove(path)
			return fmt.Errorf("write restore lock: %w", err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(path)
			return fmt.Errorf("close restore lock: %w", err)
		}
		return nil
	}
}

// EnsureLocalExclude keeps machine-local restore state out of the project
// index without changing the project's tracked .gitignore.
func EnsureLocalExclude(repoRoot string) error {
	if repoRoot == "" {
		return nil
	}
	path := filepath.Join(repoRoot, ".git", "info", "exclude")
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("read git exclude: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("create git exclude directory: %w", err)
		}
		data = nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == ".handoff/local/" {
			return nil
		}
	}
	data = append(data, []byte("\n# agent-handoff machine-local state\n.handoff/local/\n")...)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write git exclude: %w", err)
	}
	return nil
}
