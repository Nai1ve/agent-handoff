package adapter

import (
	"context"

	"agent-handoff/internal/model"
)

type SourceAdapter interface {
	AgentHarness() model.AgentHarness
	Load(context.Context, string) (model.SourceSession, []model.NormalizedItem, error)
}

type TargetAdapter interface {
	AgentHarness() model.AgentHarness
	Capabilities() model.AdapterCapabilities
	Prepare(context.Context, model.TargetSession, []model.NormalizedItem, model.RestoreOptions) (model.PreparedHandoff, error)
	Restore(context.Context, model.PreparedHandoff) (model.TargetSession, error)
}
