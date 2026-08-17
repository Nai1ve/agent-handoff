package codex

import (
	"encoding/json"
	"testing"
)

func TestThreadJSON(t *testing.T) {
	data := []byte(`{"id":"thread-1","sessionId":"session-1","path":"/tmp/rollout.jsonl","cwd":"/tmp/project","updatedAt":123,"historyMode":"legacy"}`)

	var thread Thread
	if err := json.Unmarshal(data, &thread); err != nil {
		t.Fatal(err)
	}
	if thread.ID != "thread-1" || thread.SessionID != "session-1" {
		t.Fatalf("unexpected thread identity: %+v", thread)
	}
	if thread.Path != "/tmp/rollout.jsonl" || thread.UpdatedAt != 123 {
		t.Fatalf("unexpected thread metadata: %+v", thread)
	}
}
