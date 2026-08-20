package codex

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	runtimepkg "runtime"
)

// ResolvePath finds a Codex executable available to the current machine.
// Codex Desktop ships the same CLI binary, but does not always add it to PATH.
func ResolvePath() (string, error) {
	if configured := os.Getenv("CODEX_PATH"); configured != "" {
		if isExecutable(configured) {
			return configured, nil
		}
	}
	if path, err := exec.LookPath("codex"); err == nil {
		return path, nil
	}
	for _, candidate := range bundledCandidates() {
		if isExecutable(candidate) {
			return candidate, nil
		}
	}
	return "", errors.New("codex executable not found in PATH or bundled Desktop locations")
}

func bundledCandidates() []string {
	candidates := make([]string, 0, 4)
	if home, err := os.UserHomeDir(); err == nil {
		if codexHome := os.Getenv("CODEX_HOME"); codexHome != "" {
			candidates = append(candidates, filepath.Join(codexHome, "plugins", ".plugin-appserver", "codex"))
		} else {
			candidates = append(candidates, filepath.Join(home, ".codex", "plugins", ".plugin-appserver", "codex"))
		}
		candidates = append(candidates, filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources", "codex"))
	}
	if runtimepkg.GOOS == "darwin" {
		candidates = append(candidates, "/Applications/ChatGPT.app/Contents/Resources/codex")
	}
	return candidates
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0111 != 0
}
