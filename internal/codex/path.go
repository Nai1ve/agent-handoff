package codex

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	runtimepkg "runtime"
	"strings"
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
	return "", errors.New("codex executable not found; open Codex Desktop or set CODEX_PATH=/path/to/codex")
}

func bundledCandidates() []string {
	candidates := make([]string, 0, 8)
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, "Applications", "ChatGPT.app", "Contents", "Resources", "codex"))
	}
	if runtimepkg.GOOS == "darwin" {
		candidates = append(candidates, "/Applications/ChatGPT.app/Contents/Resources/codex")
		candidates = append(candidates, desktopBundleCandidates()...)
	}
	if home, err := os.UserHomeDir(); err == nil {
		codexHome := os.Getenv("CODEX_HOME")
		if codexHome == "" {
			codexHome = filepath.Join(home, ".codex")
		}
		candidates = append(candidates, filepath.Join(codexHome, "plugins", ".plugin-appserver", "codex"))
	}
	return candidates
}

func desktopBundleCandidates() []string {
	queries := []string{
		`kMDItemCFBundleIdentifier == "com.openai.codex"`,
		`kMDItemFSName == "ChatGPT.app"`,
	}
	seen := make(map[string]struct{})
	candidates := make([]string, 0, 2)
	for _, query := range queries {
		output, err := exec.Command("mdfind", query).Output()
		if err != nil {
			continue
		}
		for _, appPath := range strings.Split(string(output), "\n") {
			appPath = strings.TrimSpace(appPath)
			if appPath == "" {
				continue
			}
			codexPath := filepath.Join(appPath, "Contents", "Resources", "codex")
			if _, ok := seen[codexPath]; ok {
				continue
			}
			seen[codexPath] = struct{}{}
			candidates = append(candidates, codexPath)
		}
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
