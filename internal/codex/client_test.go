package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestThreadJSON(t *testing.T) {
	data := []byte(`{"id":"thread-1","sessionId":"session-1","name":"产品系统开发","path":"/tmp/rollout.jsonl","cwd":"/tmp/project","updatedAt":123,"historyMode":"legacy"}`)

	var thread Thread
	if err := json.Unmarshal(data, &thread); err != nil {
		t.Fatal(err)
	}
	if thread.ID != "thread-1" || thread.SessionID != "session-1" || thread.Name != "产品系统开发" {
		t.Fatalf("unexpected thread identity: %+v", thread)
	}
	if thread.Path != "/tmp/rollout.jsonl" || thread.UpdatedAt != 123 {
		t.Fatalf("unexpected thread metadata: %+v", thread)
	}
}

func TestFindThreadByThreadOrSessionID(t *testing.T) {
	threads := []Thread{{ID: "thread-1", SessionID: "session-1"}, {ID: "thread-2", SessionID: "session-2"}}
	for _, id := range []string{"thread-1", "session-2"} {
		thread, err := FindThread(threads, id)
		if err != nil || thread.ID == "" {
			t.Fatalf("find %q: thread=%+v err=%v", id, thread, err)
		}
	}
	if _, err := FindThread(threads, "missing"); err == nil {
		t.Fatal("expected missing thread error")
	}
}

func TestFindThreadByUniqueName(t *testing.T) {
	threads := []Thread{{ID: "thread-1", Name: "产品系统开发"}, {ID: "thread-2", Name: "另一个任务"}}
	thread, err := FindThreadByName(threads, "产品系统开发")
	if err != nil || thread.ID != "thread-1" {
		t.Fatalf("find named thread: thread=%+v err=%v", thread, err)
	}
	if _, err := FindThreadByName([]Thread{{ID: "a", Name: "same"}, {ID: "b", Name: "same"}}, "same"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected ambiguous name error, got %v", err)
	}
}

func TestThreadStartResultJSON(t *testing.T) {
	data := []byte(`{"thread":{"id":"thread-1","sessionId":"session-1","cwd":"/tmp/project"}}`)

	var result threadStartResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Thread.ID != "thread-1" || result.Thread.CWD != "/tmp/project" {
		t.Fatalf("unexpected start result: %+v", result)
	}
}

func TestStartTurnAndWait(t *testing.T) {
	serverOutput := strings.Join([]string{
		`{"id":4,"result":{"turn":{"id":"turn-1"}}}`,
		`{"method":"item/started","params":{}}`,
		`{"method":"turn/completed","params":{"turn":{"id":"turn-1"}}}`,
		"",
	}, "\n")
	var request bytes.Buffer
	err := startTurnAndWait(context.Background(), &request, bufio.NewReader(strings.NewReader(serverOutput)), 4, "thread-1", "summarize")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(request.String(), `"method":"turn/start"`) || !strings.Contains(request.String(), `"threadId":"thread-1"`) {
		t.Fatalf("unexpected request: %s", request.String())
	}
}

func TestStartTurnAndWaitReturnsRPCError(t *testing.T) {
	serverOutput := `{"id":4,"error":{"code":-1,"message":"turn rejected"}}` + "\n"
	err := startTurnAndWait(context.Background(), &bytes.Buffer{}, bufio.NewReader(strings.NewReader(serverOutput)), 4, "thread-1", "summarize")
	if err == nil || !strings.Contains(err.Error(), "turn rejected") {
		t.Fatalf("expected RPC error, got %v", err)
	}
}

func TestStartTurnAndWaitRequiresPrompt(t *testing.T) {
	err := startTurnAndWait(context.Background(), &bytes.Buffer{}, bufio.NewReader(strings.NewReader("")), 4, "thread-1", " ")
	if err == nil || !strings.Contains(err.Error(), "prompt is empty") {
		t.Fatalf("expected empty prompt error, got %v", err)
	}
}
