package capture

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// LoadItems reads a JSONL file into raw JSON values without changing their
// fields. The returned values can be sent directly to an App Server endpoint.
func LoadItems(source string) ([]json.RawMessage, error) {
	file, err := os.Open(source)
	if err != nil {
		return nil, fmt.Errorf("open items file: %w", err)
	}
	defer file.Close()

	items := make([]json.RawMessage, 0)
	scanner := bufio.NewScanner(file)
	// Tool output can be larger than Scanner's 64 KiB default token limit.
	scanner.Buffer(make([]byte, 64*1024), 64*1024*1024)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if !json.Valid([]byte(line)) {
			return nil, fmt.Errorf("invalid JSON at line %d", lineNumber)
		}
		items = append(items, json.RawMessage(append([]byte(nil), line...)))
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read items file: %w", err)
	}
	return items, nil
}
