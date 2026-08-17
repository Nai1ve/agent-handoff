# agent-handoff

Cross-machine context handoff for coding agents.

The first vertical slice is an environment check:

```bash
go run ./cmd/agent-handoff doctor
```

It reports the current working directory, Git repository, Go runtime, and
Codex executable. The project intentionally uses only the Go standard library
until a real integration requires another dependency.

## Development

```bash
gofmt -w cmd internal
go test ./...
go vet ./...
```
