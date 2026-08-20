# agent-handoff

Cross-machine context handoff for coding agents.

The first vertical slice is an environment check:

```bash
go run ./cmd/agent-handoff doctor
```

It reports the current working directory, Git repository, Go runtime, and
Codex executable. When the `codex` command is not on `PATH`, it searches for
the Codex Desktop app through macOS metadata, then checks the bundled binary
and the standard `~/.codex` plugin app-server location. The project
intentionally uses only the Go standard library until a real integration
requires another dependency.

If automatic discovery cannot find Codex, set the executable explicitly:

```bash
CODEX_PATH=/path/to/codex go run ./cmd/agent-handoff doctor
```

To replay a captured Codex context into a new local thread:

```bash
go run ./cmd/agent-handoff inject \
  .handoff/sessions/<session-id>/<capture-id>
```

The command creates a new thread in the current working directory and injects
every item from `response-items.jsonl`. Use `--cwd DIR` when the checked-out
repository is at a different path:

```bash
go run ./cmd/agent-handoff inject --cwd /path/to/project <capture-directory>
```

This is intentionally a full replay MVP. It does not summarize, filter, or
deduplicate context yet.

## Development

```bash
gofmt -w cmd internal
go test ./...
go vet ./...
```
