# OpenCode Adapter Plan

当前不实现 OpenCode Source Adapter，也不实现其私有 native restore 格式。目标端已经注册为通用 prompt-file，因而 Codex/Grok/Claude bundle 可以恢复到 OpenCode 工作目录；拿到实际导出文件、稳定的 JSON/JSONL 格式或官方 API 后，再按本文补充 source 或 native target 即可。

## Existing Contract

核心接口已经定义在 `internal/adapter/interfaces.go`：

```go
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
```

OpenCode 的标识已经存在：

```go
model.AgentHarnessOpenCodeCLI // "opencode-cli"
```

不需要为 OpenCode 增加一套不同的模型或两两转换逻辑。

## Current P0 Target

`registry.Target(opencode-cli)` 返回 `promptfile.Adapter`，`restore --target opencode` 的默认模式是 `prompt-file`。文件名固定为 `<bundle-id>.md`，默认目录是 `<project>/.handoff/local/context/`。Restore journal、幂等键、Git remote 冲突检查和 `--dry-run` 与其他目标共用，不依赖 OpenCode 私有状态。

## Source Adapter

建议新增 `internal/opencode/source.go`，并先只实现只读解析：

1. 接受一个会话文件或官方导出目录。
2. 解析会话元数据，填充 `SourceSession.ID`、`CWD`、`SessionPath`、时间范围和 `RecordCount`。
3. 将消息映射为 `NormalizedItem`：

| OpenCode 语义 | NormalizedItem |
| --- | --- |
| user message | `Kind=message`, `Role=user` |
| assistant text | `Kind=message`, `Role=assistant` |
| reasoning/thinking | `Kind=reasoning`, `Reasoning` |
| tool invocation | `Kind=tool_call`, `ToolCall` |
| tool output | `Kind=tool_result`, `ToolResult` |
| image/file | `ContentPart`，按 `image`/`file` 保存 URI、媒体类型和原始数据 |

4. 每条记录都填 `SourceRecordRef` 的 `RecordID`、`RecordType`、`Line`；无法转换的记录不能静默丢弃，应保留 `ItemKindUnknown` 或在统计中计数。
5. 原始记录只读加载，不修改 OpenCode 的数据库、索引或缓存。

如果 OpenCode 使用 JSONL，沿用 `internal/capture.LoadItems` 的大行缓冲和 JSON 校验行为；需要明确处理中间坏行和不完整尾行的策略，并在 fixture 中测试。

## Target Adapter

先判断 OpenCode 是否有稳定的原生恢复接口：

- 有稳定 API：实现 `NativeRestore=true`，在 `Prepare` 中生成 API 请求数据，在 `Restore` 中执行并验证目标 session/thread。
- 只有 CLI 入口：实现 `PromptFileRestore=true` 或 `Manual`，优先复用 `internal/promptfile.Adapter`，不伪造 OpenCode 私有状态。
- 两者都没有：只实现 Source Adapter，并明确报告“可导出、不可自动恢复”。

目标端必须遵循两阶段边界：

- `Prepare` 不产生外部写入，只负责能力检查、规范化内容渲染和 artifact 规划。
- `Restore` 才执行文件写入或公开 API 调用，并将路径、session ID、注入条数和验证结果写入 `TargetSession`。
- `RestoreOptions.DryRun` 必须只准备和校验，不能创建会话或覆盖文件。

## Required Tests

至少补充以下 fixture 测试：

- user/assistant 多轮顺序和 `Sequence`。
- reasoning、tool call、tool result 的结构化字段。
- 附件或图片的 provenance。
- 未知记录和错误记录不会被静默吞掉。
- 大于 64 KiB 的工具输出。
- 中间坏行和不完整尾行。
- Target `Prepare` 的能力拒绝和 `Restore` 的 dry-run。

完成后运行：

```bash
gofmt -w internal/opencode
go test ./...
go test -race ./...
go vet ./...
git diff --check
```

## Reuse Path

OpenCode -> Codex：

```text
opencode.Adapter.Load
    -> []model.NormalizedItem
    -> codex.Adapter.Prepare(..., RestoreModeNative)
    -> codex.Adapter.Restore
```

OpenCode -> Prompt-file：

```text
opencode.Adapter.Load
    -> []model.NormalizedItem
    -> promptfile.Adapter{Harness: model.AgentHarnessOpenCodeCLI}.Prepare(...)
    -> promptfile.Adapter.Restore
```

后续若确认 OpenCode 的原生恢复协议，只替换目标端 Adapter；`SourceSession`、`NormalizedItem`、`TargetSession` 和 `HandoffManifest` 不变。
