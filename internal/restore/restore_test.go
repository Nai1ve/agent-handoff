package restore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-handoff/internal/adapter"
	"agent-handoff/internal/capture"
	"agent-handoff/internal/model"
	"agent-handoff/internal/promptfile"
)

type fakeTarget struct {
	calls      int
	capability model.AdapterCapabilities
	restoreErr error
	failedNil  bool
	started    chan struct{}
	release    <-chan struct{}
}

var _ adapter.TargetAdapter = (*fakeTarget)(nil)

func (f *fakeTarget) AgentHarness() model.AgentHarness { return model.AgentHarnessOpenCodeCLI }

func (f *fakeTarget) Capabilities() model.AdapterCapabilities { return f.capability }

func (f *fakeTarget) Prepare(_ context.Context, target model.TargetSession, items []model.NormalizedItem, options model.RestoreOptions) (model.PreparedHandoff, error) {
	target.Status = model.StatusPlanned
	return model.PreparedHandoff{
		Mode:   options.Mode,
		DryRun: options.DryRun,
		Target: target,
		Items:  items,
		Artifacts: []model.Artifact{{
			Kind: "test",
			Path: filepath.Join(target.ProjectPath, ".handoff", "local", "context", "test.md"),
		}},
	}, nil
}

func (f *fakeTarget) Restore(_ context.Context, prepared model.PreparedHandoff) (model.TargetSession, error) {
	f.calls++
	if f.restoreErr != nil {
		return prepared.Target, f.restoreErr
	}
	if f.started != nil {
		close(f.started)
		<-f.release
	}
	if f.failedNil {
		prepared.Target.Status = model.StatusFailed
		prepared.Target.Verification.Errors = []string{"adapter failure"}
		return prepared.Target, nil
	}
	prepared.Target.Status = model.StatusInjected
	prepared.Target.InjectedItems = len(prepared.Items)
	prepared.Target.Verification.Passed = true
	return prepared.Target, nil
}

func testBundle(t *testing.T, root string) capture.PortableBundle {
	t.Helper()
	return capture.PortableBundle{
		Root: root,
		Manifest: capture.PortableBundleManifest{
			SchemaVersion: capture.PortableBundleSchema,
			Kind:          capture.PortableBundleKind,
			BundleID:      "bundle-1",
			Source: model.SourceSession{
				ID:      "source-1",
				Harness: model.AgentHarnessCodexDesktop,
			},
			Stats: model.HandoffStats{SourceRecords: 1, NormalizedItems: 1},
		},
		Items: []model.NormalizedItem{{
			ID:       "item-1",
			Sequence: 1,
			Kind:     model.ItemKindMessage,
			Role:     model.RoleUser,
			Content:  []model.ContentPart{{Kind: model.ContentKindText, Text: "hello"}},
		}},
	}
}

func testOptions(project string) Options {
	return Options{TargetHarness: model.AgentHarnessOpenCodeCLI, ProjectPath: project, Mode: model.RestoreModePromptFile}
}

func TestExecuteDryRunDoesNotWriteState(t *testing.T) {
	project := t.TempDir()
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}
	options := testOptions(project)
	options.DryRun = true
	result, err := Execute(context.Background(), testBundle(t, t.TempDir()), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if target.calls != 0 || result.Manifest.Status != model.StatusPlanned || !result.Manifest.Target.Verification.Passed {
		t.Fatalf("unexpected dry-run result: calls=%d manifest=%+v", target.calls, result.Manifest)
	}
	if _, err := os.Stat(filepath.Join(project, ".handoff")); !os.IsNotExist(err) {
		t.Fatalf("dry-run created local state: %v", err)
	}
}

func TestExecuteReusesSuccessfulJournal(t *testing.T) {
	project := t.TempDir()
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}
	bundle := testBundle(t, t.TempDir())
	options := testOptions(project)
	first, err := Execute(context.Background(), bundle, target, options)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Execute(context.Background(), bundle, target, options)
	if err != nil {
		t.Fatal(err)
	}
	if target.calls != 1 || second.Reused != true || second.Manifest.Target.Status != first.Manifest.Target.Status {
		t.Fatalf("expected successful reuse: calls=%d first=%+v second=%+v", target.calls, first.Manifest, second.Manifest)
	}
	key := idempotencyKey(bundle.Manifest.BundleID, options.TargetHarness, project, options.Mode)
	if _, err := os.Stat(filepath.Join(project, ".handoff", "local", "restores", key+".json")); err != nil {
		t.Fatalf("restore journal missing: %v", err)
	}
}

func TestExecuteForcePreservesAttempts(t *testing.T) {
	project := t.TempDir()
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}
	bundle := testBundle(t, t.TempDir())
	options := testOptions(project)
	if _, err := Execute(context.Background(), bundle, target, options); err != nil {
		t.Fatal(err)
	}
	options.Force = true
	if _, err := Execute(context.Background(), bundle, target, options); err != nil {
		t.Fatal(err)
	}
	if target.calls != 2 {
		t.Fatalf("expected forced second restore, got %d calls", target.calls)
	}
	key := idempotencyKey(bundle.Manifest.BundleID, options.TargetHarness, project, options.Mode)
	data, err := os.ReadFile(filepath.Join(project, ".handoff", "local", "restores", key+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"status": "succeeded"`) != 2 {
		t.Fatalf("expected two preserved attempts: %s", data)
	}
}

func TestExecuteRejectsExistingLock(t *testing.T) {
	project := t.TempDir()
	bundle := testBundle(t, t.TempDir())
	options := testOptions(project)
	key := idempotencyKey(bundle.Manifest.BundleID, options.TargetHarness, project, options.Mode)
	dir := filepath.Join(project, ".handoff", "local", "restores")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, key+".json.lock")
	if err := os.WriteFile(lock, []byte("running"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := Execute(context.Background(), bundle, &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}, options)
	if err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("expected existing lock error, got %v", err)
	}
	options.Force = true
	if _, err := Execute(context.Background(), bundle, &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}, options); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("force must not bypass active lock, got %v", err)
	}
}

func TestExecuteTakesOverStaleLock(t *testing.T) {
	project := t.TempDir()
	bundle := testBundle(t, t.TempDir())
	options := testOptions(project)
	key := idempotencyKey(bundle.Manifest.BundleID, options.TargetHarness, project, options.Mode)
	dir := filepath.Join(project, ".handoff", "local", "restores")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, key+".json.lock")
	if err := os.WriteFile(lock, []byte("abandoned"), 0644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * staleLockAfter)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}
	if _, err := Execute(context.Background(), bundle, target, options); err != nil {
		t.Fatal(err)
	}
	if target.calls != 1 {
		t.Fatalf("stale lock was not taken over, calls=%d", target.calls)
	}
}

func TestExecuteRejectsConcurrentRestore(t *testing.T) {
	project := t.TempDir()
	bundle := testBundle(t, t.TempDir())
	options := testOptions(project)
	started := make(chan struct{})
	release := make(chan struct{})
	firstTarget := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}, started: started, release: release}
	firstResult := make(chan error, 1)
	go func() {
		_, err := Execute(context.Background(), bundle, firstTarget, options)
		firstResult <- err
	}()
	<-started
	if _, err := Execute(context.Background(), bundle, &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}}, options); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("expected concurrent restore lock error, got %v", err)
	}
	close(release)
	if err := <-firstResult; err != nil {
		t.Fatal(err)
	}
}

func TestCompareRepositories(t *testing.T) {
	source := model.RepositorySnapshot{Remote: "git@example.com:a.git", Commit: "aaa"}
	target := model.RepositorySnapshot{Remote: "git@example.com:b.git", Commit: "bbb"}
	if _, err := compareRepositories(source, target, false); err == nil || !strings.Contains(err.Error(), "remote mismatch") {
		t.Fatalf("expected remote mismatch, got %v", err)
	}
	checks, err := compareRepositories(source, target, true)
	if err != nil || len(checks) != 2 {
		t.Fatalf("expected allowed mismatch checks, checks=%v err=%v", checks, err)
	}
}

func TestExecuteRecordsFailedAttempt(t *testing.T) {
	project := t.TempDir()
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}, restoreErr: errors.New("restore failed")}
	_, err := Execute(context.Background(), testBundle(t, t.TempDir()), target, testOptions(project))
	if err == nil || !strings.Contains(err.Error(), "restore failed") {
		t.Fatalf("expected restore error, got %v", err)
	}
}

func TestExecuteRetriesAfterFailedAttempt(t *testing.T) {
	project := t.TempDir()
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}, restoreErr: errors.New("restore failed")}
	bundle := testBundle(t, t.TempDir())
	if _, err := Execute(context.Background(), bundle, target, testOptions(project)); err == nil {
		t.Fatal("expected first restore to fail")
	}
	target.restoreErr = nil
	result, err := Execute(context.Background(), bundle, target, testOptions(project))
	if err != nil || result.Manifest.Status != model.StatusInjected {
		t.Fatalf("expected retry success, result=%+v err=%v", result.Manifest, err)
	}
	if target.calls != 2 {
		t.Fatalf("expected failed attempt plus retry, calls=%d", target.calls)
	}
}

func TestExecuteTreatsFailedTargetAsFailedAttempt(t *testing.T) {
	project := t.TempDir()
	target := &fakeTarget{capability: model.AdapterCapabilities{PromptFileRestore: true}, failedNil: true}
	_, err := Execute(context.Background(), testBundle(t, t.TempDir()), target, testOptions(project))
	if err == nil || !strings.Contains(err.Error(), "adapter failure") {
		t.Fatalf("expected failed target to become error, got %v", err)
	}
}

func TestExecutePromptFileUsesBundleSpecificDefaultPath(t *testing.T) {
	project := t.TempDir()
	bundle := testBundle(t, t.TempDir())
	result, err := Execute(context.Background(), bundle, promptfile.Adapter{Harness: model.AgentHarnessOpenCodeCLI}, Options{
		TargetHarness: model.AgentHarnessOpenCodeCLI,
		ProjectPath:   project,
		Mode:          model.RestoreModePromptFile,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Prepared.Artifacts) != 1 {
		t.Fatalf("expected one prompt artifact: %+v", result.Prepared)
	}
	canonicalProject, err := canonicalProjectPath(project)
	if err != nil {
		t.Fatal(err)
	}
	expected := filepath.Join(canonicalProject, ".handoff", "local", "context", bundle.Manifest.BundleID+".md")
	if result.Prepared.Artifacts[0].Path != expected {
		t.Fatalf("unexpected prompt artifact path: %s", result.Prepared.Artifacts[0].Path)
	}
	if _, err := os.Stat(expected); err != nil {
		t.Fatalf("prompt artifact was not written: %v", err)
	}
}

func TestEnsureLocalExcludeCreatesMissingFile(t *testing.T) {
	repo := t.TempDir()
	if err := EnsureLocalExclude(repo); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), ".handoff/local/") {
		t.Fatalf("missing local exclude entry: %s", data)
	}
	if err := EnsureLocalExclude(repo); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), ".handoff/local/") != 1 {
		t.Fatal("exclude entry was duplicated")
	}
}
