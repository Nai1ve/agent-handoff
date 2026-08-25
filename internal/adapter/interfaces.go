package adapter

import (
	"context"
	"encoding/json"

	"agent-handoff/internal/model"
)

type SourceAdapter interface {
	AgentHarness() model.AgentHarness
	Load(context.Context, string) (model.SourceSession, []model.NormalizedItem, error)
}

type TargetAdapter interface {
	AgentHarness() model.AgentHarness
	Render([]model.NormalizedItem) ([]json.RawMessage, error)
	Restore(context.Context, model.TargetSession, []model.NormalizedItem, string) (model.TargetSession, error)
}
