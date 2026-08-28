---
name: agent-handoff
description: 在不同代码 Agent、机器和项目之间恢复开发上下文，创建可继续的目标会话、验证结果并命名。用户要求切换 Agent、机器或项目继续开发时使用；不要用于普通的提示词复制或仅查看会话。
---

# Agent Handoff

将源 Agent Harness 的会话或 handoff bundle 转换为目标 Agent Harness 可接受的上下文，并恢复到目标项目。当前 MVP 采用完整注入，不做摘要、裁剪或去重；源和目标可以是同一 harness 的不同机器，也可以是不同 harness。

统一模型位于 `internal/model`：`SourceSession` 描述源、`NormalizedItem` 描述跨 harness 语义、`TargetSession` 描述目标恢复、`HandoffManifest` 描述整次交接。当前枚举值是 `codex-desktop`、`codex-cli`、`grok-build`、`claude-code-cli`、`opencode-cli`。

## 执行前

- 明确四个对象：源 Agent、源会话、目标 Agent、目标项目目录。不要把源项目目录自动当成目标目录。
- 根据源和目标 Agent Harness 选择适配器。新流程使用 `capture` 生成 Portable Bundle v2，再用 `restore` 统一恢复；Codex Desktop 走 native，Grok/Claude/OpenCode 走 prompt-file。旧的 `import-*`、`capture-codex` 和 `inject` 仍是 legacy Codex 命令。
- Grok session 目录通常是 `~/.grok/sessions/<URL 编码 cwd>/<session-id>`。先确认目录存在；不要修改源 Agent 的原始会话文件。
- 确认目标项目目录存在，优先使用 `codex_app.list_projects` 查到的项目路径。目标项目必须是用户明确指定的目录。
- 这是有副作用的操作：会创建目标会话、写入上下文，并可能触发一次模型 turn。只有用户明确要求迁移/恢复时才执行。

## 恢复流程

### Grok → Codex

在 `agent-handoff` 仓库根目录运行：

```bash
go run ./cmd/agent-handoff import-grok \
  --cwd "$TARGET_PROJECT" \
  --continue-prompt '已恢复外部 Agent 会话上下文。请确认已读取上下文，并简要总结当前状态。不要修改文件。' \
  "$GROK_SESSION_DIR"
```

### Codex bundle → Codex

```bash
go run ./cmd/agent-handoff inject \
  --cwd "$TARGET_PROJECT" \
  "$HANDOFF_BUNDLE"
```

Codex rollout JSONL 也可以通过统一 source adapter 导入：

```bash
go run ./cmd/agent-handoff import-codex \
  --cwd "$TARGET_PROJECT" \
  "$CODEX_ROLLOUT_OR_BUNDLE"
```

需要先生成可提交或跨机器传输的 bundle 时：

```bash
go run ./cmd/agent-handoff capture-codex \
  --output .handoff/sessions/<session-id>/<capture-id> \
  "$CODEX_ROLLOUT_JSONL"
```

capture 会写入 `response-items.jsonl`、`manifest.json` 和 `checksums.txt`。提交前必须检查源会话是否包含密钥、密码或其他敏感信息；必要时先对源副本脱敏。不要把 rollout 原文、Desktop 私有数据库或 Keychain 内容放入 Git。

### Portable Bundle v2

```bash
go run ./cmd/agent-handoff capture --source codex --output .handoff/bundles/session-1 "$CODEX_ROLLOUT_JSONL"
go run ./cmd/agent-handoff restore --bundle .handoff/bundles/session-1 --target claude --cwd "$TARGET_PROJECT"
```

`capture` 默认只写 `manifest.json`、`normalized-items.jsonl` 和 `checksums.txt`；`--include-raw` 才复制原始会话。`restore` 在解析 normalized items 前完成 v2 校验。prompt-file 目标默认输出到 `.handoff/local/context/<bundle-id>.md`，journal 在 `.handoff/local/restores/`；这些路径通过 `.git/info/exclude` 保持本地。用 `--dry-run` 做无副作用规划，`--force` 创建新的 attempt 但不会绕过活动锁。

使用 `go run ./cmd/agent-handoff capabilities --format markdown` 查看方向能力矩阵。OpenCode 当前只作为 prompt-file 目标注册，source/native 私有格式仍未实现。

### Codex Desktop session export

当只有 Codex Desktop 的 thread/session ID 时，先用 `export` 自动发现 rollout，再生成 v2 bundle：

```bash
go run ./cmd/agent-handoff export \
  --source codex \
  --session-id "$CODEX_SESSION_ID" \
  --cwd "$SOURCE_PROJECT" \
  --output "$BUNDLE_DIR"
```

`--session-id` 可以是 `thread/list` 返回的 `id` 或 `sessionId`。当前自动发现只覆盖 Codex Desktop；Grok/Claude 没有稳定的公开会话列表 API 时，继续把已知会话路径交给 `capture`。

也可以先输出名称与 thread ID 映射：

```bash
go run ./cmd/agent-handoff discover --cwd "$SOURCE_PROJECT" --format table
go run ./cmd/agent-handoff export --session-name '产品系统开发' --cwd "$SOURCE_PROJECT" --output "$BUNDLE_DIR"
```

名称采用精确匹配且必须唯一；发现重名时不要猜测，改用 `--session-id`。

提交 bundle 前先生成脱敏副本：

```bash
go run ./cmd/agent-handoff redact \
  --bundle "$BUNDLE_DIR" \
  --output "${BUNDLE_DIR}-redacted"
```

脱敏命令只输出新的 v2 bundle，不覆盖源 bundle，不复制 raw rollout；输出的替换数量只能作为辅助证据，提交前仍需人工检查。

对于尚未实现的方向，先保留源 bundle，并报告缺少的适配器；不要直接复制目标 Agent 的内部数据库或私有会话文件。

Codex 目标的命令会依次完成：

1. 使用源适配器转换或读取完整上下文。
2. 通过 Codex App Server `thread/start` 创建目标目录下的新 thread。
3. 调用 `thread/inject_items` 注入全部可转换历史。
4. 调用 `turn/start` 并读取到 `turn/completed`，让 Desktop 获得正常 turn 记录。
5. 将项目路径登记到本机 Codex Desktop 状态，并把新 thread 分配给该项目。

不要把 `~/.codex/.codex-global-state.json`、`state_5.sqlite` 或 rollout 文件放入 Git。项目登记是本机 UI 元数据，不是可跨机器传输的上下文。

## 完成后验证

- 从命令 JSON 读取 `thread_id`、`project_id`、`project_registered`、`turn_created` 和转换统计。
- 使用 `codex_app.read_thread` 检查该 thread 的 `cwd` 等于目标项目、至少有一个 `completed` turn，且没有错误。
- 使用 `codex_app.set_thread_title` 将目标会话命名为用户指定的名称；没有指定时使用 `<源 Agent> → <目标 Agent>：<项目目录名>`。
- 设置标题后，再执行一次 `register-project`。Desktop 写标题时可能把较早写入的 thread assignment 覆盖；项目登记必须是最后一次状态文件写入。
- 使用 `codex_app.navigate_to_codex_page` 打开该 thread。
- 如果 Desktop 仍显示旧项目列表，提示用户完全退出并重新打开 Codex；不要重复导入同一个源会话。

## 失败处理

- 转换失败、目标 Agent 不支持该格式或 App Server 失败时，报告错误并保留源会话，不自行重试创建多个目标会话。
- `project_registered=false` 时，报告 `project_error`；可单独运行：

  ```bash
  go run ./cmd/agent-handoff register-project \
    --cwd "$TARGET_PROJECT" \
    --thread-id "$THREAD_ID"
  ```

- 需要再次验证时优先读取已有 thread；只有用户明确要求重新导入才创建新 thread。
