package capture

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadItems(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.jsonl")
	content := "{\"type\":\"message\"}\n\n{\"type\":\"reasoning\"}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	items, err := LoadItems(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if string(items[0]) != `{"type":"message"}` {
		t.Fatalf("unexpected first item: %s", items[0])
	}
}

func TestLoadItemsRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"message\"}\nnot-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadItems(path); err == nil {
		t.Fatal("expected invalid JSON error")
	}
}
