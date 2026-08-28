# Adapter Capability Matrix

This table is generated from `internal/registry/matrix.go`. The executable
source of truth is the registry; run `agent-handoff capabilities --format
markdown` after changing an adapter and update this file.

| Source | Target | Text | Tool calls | Reasoning | Attachments | Native | Prompt-file | Verification |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `codex-desktop` | `codex-desktop` | full | full | full | unsupported | true | false | full |
| `codex-desktop` | `grok-build` | full | text-only | text-only | unsupported | false | true | partial |
| `codex-desktop` | `claude-code-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `codex-desktop` | `opencode-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `codex-cli` | `codex-desktop` | full | full | full | unsupported | true | false | full |
| `codex-cli` | `grok-build` | full | text-only | text-only | unsupported | false | true | partial |
| `codex-cli` | `claude-code-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `codex-cli` | `opencode-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `grok-build` | `codex-desktop` | full | partial | partial | unsupported | true | false | full |
| `grok-build` | `grok-build` | full | text-only | text-only | unsupported | false | true | partial |
| `grok-build` | `claude-code-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `grok-build` | `opencode-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `claude-code-cli` | `codex-desktop` | full | partial | partial | unsupported | true | false | full |
| `claude-code-cli` | `grok-build` | full | text-only | text-only | unsupported | false | true | partial |
| `claude-code-cli` | `claude-code-cli` | full | text-only | text-only | unsupported | false | true | partial |
| `claude-code-cli` | `opencode-cli` | full | text-only | text-only | unsupported | false | true | partial |

## Interpretation

- `full` means the semantic field is preserved directly by the source adapter.
- `partial` means only a subset of source records currently maps to the field.
- `text-only` means tools and reasoning are rendered as readable Markdown, not
  restored as native target events.
- `unsupported` means the P0 path does not promise portable restoration.
- `verification=full` is available for Codex App Server thread/turn checks;
  prompt-file targets verify only the generated artifact.

OpenCode is intentionally registered only as a prompt-file target. Its source
format and native restore API remain unimplemented until a real export fixture
or stable public protocol is available.
