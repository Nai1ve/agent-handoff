---
name: agent-handoff
description: 在不同代码 Agent、机器和项目之间恢复开发上下文，创建可继续的目标会话、验证结果并命名。用户要求切换 Agent、机器或项目继续开发时使用；不要用于普通的提示词复制或仅查看会话。
---

# Agent Handoff

将源 Agent 的会话或 handoff bundle 转换为目标 Agent 可接受的上下文，并恢复到目标项目。当前 MVP 采用完整注入，不做摘要、裁剪或去重；源 Agent 和目标 Agent 可以相同，也可以不同。

## 执行前

- 明确四个对象：源 Agent、源会话、目标 Agent、目标项目目录。不要把源项目目录自动当成目标目录。
- 根据源 Agent 选择适配器。当前已实现的是 Grok → Codex（`import-grok`）和 Codex bundle → Codex（`inject`）；其他方向必须先确认有对应适配器或官方导入接口，不要猜测文件格式。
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
