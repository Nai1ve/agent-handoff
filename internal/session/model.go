package session

import "agent-handoff/internal/model"

// Session is kept as a package-level alias for callers of the discovery API.
// The canonical cross-harness representation is model.SourceSession.
type Session = model.SourceSession
