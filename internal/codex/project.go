package codex

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ProjectRegistration describes the local Desktop project registration made
// for a restored thread. The registration is machine-local metadata; it is
// not part of the handoff bundle.
type ProjectRegistration struct {
	ID         string `json:"project_id"`
	Path       string `json:"path"`
	Name       string `json:"name"`
	Registered bool   `json:"registered"`
	BackupPath string `json:"backup_path"`
}

// RegisterProjectForThread makes a local project visible to Codex Desktop and
// assigns the restored thread to it. The state file is an undocumented Desktop
// detail, so callers should treat registration as best-effort.
func RegisterProjectForThread(projectPath, threadID string) (ProjectRegistration, error) {
	statePath, err := codexGlobalStatePath()
	if err != nil {
		return ProjectRegistration{}, err
	}
	return registerProjectAt(statePath, projectPath, threadID)
}

func codexGlobalStatePath() (string, error) {
	if override := os.Getenv("AGENT_HANDOFF_CODEX_STATE_PATH"); override != "" {
		return filepath.Abs(override)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home: %w", err)
	}
	return filepath.Join(home, ".codex", ".codex-global-state.json"), nil
}

func registerProjectAt(statePath, projectPath, threadID string) (ProjectRegistration, error) {
	absolutePath, err := filepath.Abs(projectPath)
	if err != nil {
		return ProjectRegistration{}, fmt.Errorf("resolve project path: %w", err)
	}
	projectName := filepath.Base(absolutePath)
	if projectName == "." || projectName == string(filepath.Separator) || strings.TrimSpace(projectName) == "" {
		return ProjectRegistration{}, fmt.Errorf("project path has no name: %s", absolutePath)
	}

	fileInfo, err := os.Stat(statePath)
	if err != nil {
		return ProjectRegistration{}, fmt.Errorf("stat Codex global state: %w", err)
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		return ProjectRegistration{}, fmt.Errorf("read Codex global state: %w", err)
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		return ProjectRegistration{}, fmt.Errorf("decode Codex global state: %w", err)
	}

	projects := objectValue(state, "local-projects")
	projectID := ""
	for id, value := range projects {
		project, ok := value.(map[string]any)
		if !ok {
			continue
		}
		if containsString(arrayValue(project["rootPaths"]), absolutePath) {
			projectID = id
			break
		}
	}
	if projectID == "" {
		projectID, err = newProjectID()
		if err != nil {
			return ProjectRegistration{}, err
		}
		now := time.Now().UnixMilli()
		projects[projectID] = map[string]any{
			"id":        projectID,
			"name":      projectName,
			"rootPaths": []string{absolutePath},
			"createdAt": now,
			"updatedAt": now,
		}
	}

	state["project-order"] = prependUnique(arrayValue(state["project-order"]), projectID)
	state["electron-saved-workspace-roots"] = prependUnique(arrayValue(state["electron-saved-workspace-roots"]), absolutePath)
	if threadID != "" {
		assignments := objectValue(state, "thread-project-assignments")
		assignments[threadID] = map[string]any{
			"projectKind": "local",
			"projectId":   projectID,
		}
		hints := objectValue(state, "thread-workspace-root-hints")
		hints[threadID] = absolutePath
	}

	updated, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return ProjectRegistration{}, fmt.Errorf("encode Codex global state: %w", err)
	}
	backupPath := statePath + ".agent-handoff.bak"
	if err := os.WriteFile(backupPath, data, fileInfo.Mode().Perm()); err != nil {
		return ProjectRegistration{}, fmt.Errorf("backup Codex global state: %w", err)
	}
	tempFile, err := os.CreateTemp(filepath.Dir(statePath), ".agent-handoff-state-*.json")
	if err != nil {
		return ProjectRegistration{}, fmt.Errorf("create temporary global state: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)
	if err := tempFile.Chmod(fileInfo.Mode().Perm()); err != nil {
		_ = tempFile.Close()
		return ProjectRegistration{}, fmt.Errorf("set temporary global state permissions: %w", err)
	}
	_, err = tempFile.Write(updated)
	closeErr := tempFile.Close()
	if err != nil {
		return ProjectRegistration{}, fmt.Errorf("write temporary global state: %w", err)
	}
	if closeErr != nil {
		return ProjectRegistration{}, fmt.Errorf("close temporary global state: %w", closeErr)
	}
	if err := os.Rename(tempPath, statePath); err != nil {
		return ProjectRegistration{}, fmt.Errorf("replace Codex global state: %w", err)
	}

	return ProjectRegistration{
		ID:         projectID,
		Path:       absolutePath,
		Name:       projectName,
		Registered: true,
		BackupPath: backupPath,
	}, nil
}

func objectValue(parent map[string]any, key string) map[string]any {
	if value, ok := parent[key].(map[string]any); ok {
		return value
	}
	value := make(map[string]any)
	parent[key] = value
	return value
}

func arrayValue(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func prependUnique(items []string, value string) []string {
	result := []string{value}
	for _, item := range items {
		if item != value {
			result = append(result, item)
		}
	}
	return result
}

func newProjectID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", fmt.Errorf("generate project id: %w", err)
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:16]), nil
}
