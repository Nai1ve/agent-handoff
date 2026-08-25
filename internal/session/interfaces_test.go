package session

import (
	"context"
	"testing"

	"agent-handoff/internal/model"
)

type fakeDiscoverer struct {
	sessions []Session
}

func (f fakeDiscoverer) Discover(context.Context, string, int) ([]Session, error) {
	return f.sessions, nil
}

func TestDiscovererCanBeImplementedByAnotherAgent(t *testing.T) {
	var discoverer Discoverer = fakeDiscoverer{
		sessions: []Session{{ID: "fake-session", Harness: model.AgentHarnessCodexCLI}},
	}

	sessions, err := discoverer.Discover(context.Background(), "/tmp/project", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Harness != model.AgentHarnessCodexCLI {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}
}
