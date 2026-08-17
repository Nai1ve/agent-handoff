package session

import "context"

// Discoverer is defined by the capture workflow, not by a specific agent.
type Discoverer interface {
	Discover(ctx context.Context, cwd string, limit int) ([]Session, error)
}
