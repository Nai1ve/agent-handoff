# Agent Handoff Context

## Current Objective

Build a cross-machine, cross-agent context handoff tool. The first implementation targets Codex Desktop and uses Go.

## Work Completed

- Initialized a Go module with a standard-library-only CLI.
- Added `doctor` to report Go, Git, Codex, and repository availability.
- Added a read-only `discover` command using Codex App Server `thread/list`.
- Added a consumer-owned `session.Discoverer` interface and a Codex implementation.
- Added tests for doctor, JSON protocol mapping, and interface substitution.
- Verified with `go test ./...`, `go test -race ./...`, and `go vet ./...`.
- Code commit: `31219f5`.

## Learning Mode

The maintainer is learning Go through the project. Explain one concept at a time and let the maintainer write the core logic. Do not implement the next feature without explicit approval.

## Next Work

Implement `capture --dry-run` as the next vertical slice. First define the capture summary model, then read the rollout JSONL incrementally, count record types, detect an incomplete final line, and report Git state. Do not write a bundle or push automatically until the dry-run behavior is understood.

## Restore Direction

Same-machine native resume uses Codex App Server. Cross-machine restore should create a new Thread and inject normalized Responses API items. Do not modify Codex internal SQLite files.
