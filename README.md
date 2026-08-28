# agent-handoff

跨机器、跨代码 Agent、跨项目的开发上下文交接工具。

Git 能保存代码、分支和提交，但不能完整保存“这个 Agent 为什么这样做、已经尝试过什么、下一步准备做什么”。`agent-handoff` 的目标是把代码状态和 Agent 上下文连接起来，让开发者可以在不同机器和不同 harness 之间继续工作。

## 当前状态

### 第一阶段：暴力迁移 MVP（已完成）

第一阶段已经完成了“读取源会话 -> 规范化 -> 创建目标会话 -> 完整注入 -> 验证”的核心链路。当前支持范围如下：

| 来源 | 目标 | 状态 | 方式 |
| --- | --- | --- | --- |
| Codex Desktop/CLI | Codex Desktop | 已完成 | Codex App Server 原生注入 |
| Grok Build | Codex Desktop | 已完成 | 规范化后通过 Codex App Server 注入 |
| Claude Code | Codex Desktop | 已完成 | 读取 Claude JSONL 后通过 Codex App Server 注入 |
| Codex/Grok/Claude | Grok Build、Claude Code、OpenCode | 已完成 | 生成完整 Markdown prompt-file |

这里的“已完成”指完整注入 MVP 可用，不代表已经完成摘要、裁剪、去重或所有附件类型。OpenCode 不实现私有 session 格式，只提供通用 prompt-file 目标；接入边界保留在 [`docs/opencode-adapter.md`](docs/opencode-adapter.md)。

当前版本是 CLI-first 的 MVP，优先验证完整链路：

```text
源 Agent 会话
    -> 读取和转换
    -> 创建目标 Agent 会话
    -> 完整注入上下文
    -> 创建一个真实 turn
    -> 验证目标会话
    -> 绑定目标项目并命名
```

当前已验证：

- Grok -> Codex：读取 Grok session，转换为 Codex items，并恢复到指定项目。
- `grok-build` -> `codex-desktop`：当前用于验证 harness 间迁移的第一条真实适配器链路。
- 统一适配器链路：`SourceAdapter` 负责读取和归一化，`TargetAdapter` 通过 `Prepare` 生成可审计的目标输入，再由 `Restore` 执行恢复。
- `codex-desktop` -> `codex-desktop`：读取 rollout JSONL 或 bundle，转换为统一 item，创建新 Codex thread 并注入。
- Claude Code -> normalized items：读取 Claude Code 项目 session JSONL，保留 text、thinking、tool_use 和 tool_result 的结构化信息。
- Codex App Server：`thread/start`、`thread/inject_items`、`turn/start` 和 `turn/completed`。
- Codex Desktop 项目登记：将恢复线程绑定到本机已有项目。
- Go 标准库实现：当前不依赖第三方 Go 包。

已提供的迁移命令：

- `import-grok`：Grok Build -> Codex Desktop。
- `import-codex`：Codex rollout/bundle -> Codex Desktop。
- `import-claude`：Claude Code session JSONL -> Codex Desktop。
- `capture-codex`：生成可跨机器传输的 Codex bundle。
- `capture`：将 Codex、Grok 或 Claude 会话打包为 Portable Bundle v2。
- `redact`：读取并校验 v2 bundle，结构化脱敏后生成新的 bundle。
- `restore`：校验 v2 bundle，按能力选择 Codex native 或 prompt-file 恢复，并提供幂等、冲突保护和 dry-run。
- `capabilities`：输出已注册方向的 JSON 或 Markdown 能力矩阵。
- `export`：从 Codex Desktop 的 thread/session ID 自动发现 rollout，并导出 Portable Bundle v2。
- `inject`：向新的 Codex Desktop thread 注入 bundle 或 items。

当前 MVP 的上下文策略是“完整注入”。它优先保证信息不丢失，不做摘要、裁剪、去重和 token 优化。

### Portable Bundle v2

统一跨机器流程是：

```text
Source Adapter -> Portable Bundle v2 -> Verify -> Target Registry -> Restore
```

生成 bundle（默认不包含源机器上的原始会话文件）：

```bash
go run ./cmd/agent-handoff capture \
  --source codex \
  --output .handoff/bundles/session-1 \
  /path/to/rollout.jsonl
```

需要保留原始会话作为审计证据时显式添加 `--include-raw`。bundle 固定包含 `manifest.json`、`normalized-items.jsonl` 和 `checksums.txt`；恢复前会校验 schema、路径、符号链接、文件大小、SHA-256、统计和确定性的 `bundle_id`。

如果只有 Codex Desktop 的会话 ID，不知道 rollout 文件路径，可以直接导出：

```bash
go run ./cmd/agent-handoff export \
  --source codex \
  --session-id <thread-or-session-id> \
  --cwd /path/to/project \
  --output .handoff/bundles/session-1
```

`export` 通过 Codex App Server 的 `thread/list` 查找会话，再读取其 rollout path；`--session-id` 同时接受 thread ID 和 session ID。也可以先查看名称映射，再按唯一名称导出：

```bash
go run ./cmd/agent-handoff discover --cwd /path/to/project --format table
go run ./cmd/agent-handoff export --session-name '产品系统开发' --cwd /path/to/project --output .handoff/bundles/product
```

线程名称必须唯一；重名时命令会拒绝选择并提示使用 ID。当前只有 Codex Desktop 支持自动发现，Grok/Claude 仍使用已知目录或文件的 `capture`。

提交会话 bundle 前可以生成脱敏副本（不会覆盖源 bundle，也不会复制 raw rollout）：

```bash
go run ./cmd/agent-handoff redact \
  --bundle .handoff/bundles/session-1 \
  --output .handoff/bundles/session-1-redacted
```

脱敏会递归处理 normalized item、工具参数和附件 JSON，清理私钥、API key、token、password、secret 等凭据模式，并保留非敏感上下文。命令输出实际替换数量；提交前仍应人工抽查。

恢复到 Codex：

```bash
go run ./cmd/agent-handoff restore \
  --bundle .handoff/bundles/session-1 \
  --target codex \
  --cwd /path/to/target-project
```

恢复到 Grok、Claude Code 或 OpenCode 时，默认生成：
`<project>/.handoff/local/context/<bundle-id>.md`。该目录和恢复 journal 位于 `.handoff/local/`，只写入 `.git/info/exclude`，不会进入 Git index。`--dry-run` 只校验和规划，不创建 thread、prompt 文件、journal 或 lock；`--force` 仅跳过成功结果复用，活动 lock 仍会阻止并发恢复。

查看能力矩阵：

```bash
go run ./cmd/agent-handoff capabilities --format markdown
go run ./cmd/agent-handoff capabilities --source codex --target opencode --format json
```

## 核心概念

- **Harness**：承载 Agent 运行时、会话、工具调用和项目上下文的工具，例如 Codex、Claude Code、OpenCode、Grok 等。
- **AgentHarness**：统一标识 Agent 和运行面。当前枚举值为 `codex-desktop`、`codex-cli`、`grok-build`、`claude-code-cli`、`opencode-cli`；Codex 的 Desktop/CLI 通过值的后缀区分。
- **Source**：产生上下文的 Agent、机器和会话。
- **Target**：接收上下文的 Agent、机器、项目和新会话。
- **Adapter**：某个源 harness 到目标 harness 的格式转换和恢复实现。
- **Bundle**：可在机器之间传输的上下文包，应该包含来源、目标、代码提交、上下文记录、校验和和恢复信息。
- **Durable state**：适合长期保存和跨机器同步的任务状态，例如目标、决策、约束、已修改文件、测试结果和待办事项。

统一模型位于 `internal/model`：

- `SourceSession`：源 Agent Harness、会话位置、机器和 Git 快照。
- `NormalizedItem`：与具体 harness 无关的消息、工具结果、附件和 provenance。
- `TargetSession`：目标 Agent Harness、项目、机器、thread 和恢复验证。
- `HandoffManifest`：一次交接的源、目标、产物、统计、状态和时间。

适配器只负责两件事：把源会话转换为 `NormalizedItem`，以及把 `NormalizedItem` 准备并恢复到目标 harness。目标端的 `Prepare` 只做能力校验和渲染，`Restore` 才执行外部写入；机器切换和 harness 切换因此共享同一份 manifest，而不是各做一套流程。

没有稳定原生恢复 API 的 harness 可以先使用通用 `prompt-file` 目标端。它会把完整历史写入 Markdown，并通过 `TargetSession` 记录文件路径、注入条数和校验结果；后续再替换为具体 harness 的原生或 CLI 恢复。

OpenCode 的接入方案暂不实现，接口和实施清单见 [`docs/opencode-adapter.md`](docs/opencode-adapter.md)。拿到实际导出文件或确认官方 API 后，直接实现 `SourceAdapter`/`TargetAdapter` 即可，不需要修改核心模型。

核心边界是：源 Agent 的私有数据库和 Desktop 索引不是可移植格式。跨机器恢复应通过 adapter 和公开接口完成，不把 `state_5.sqlite` 或 Desktop 私有状态当成 handoff 数据。

## 快速开始

### 环境检查

```bash
go run ./cmd/agent-handoff doctor
```

检查当前目录、Git、Go 和 Codex。Codex 不在 `PATH` 时会尝试发现 Codex Desktop 的 bundled executable；也可以显式指定：

```bash
CODEX_PATH=/path/to/codex go run ./cmd/agent-handoff doctor
```

### Grok -> Codex

```bash
go run ./cmd/agent-handoff import-grok \
  --cwd /path/to/target-project \
  --continue-prompt '已恢复外部 Agent 会话上下文。请确认已读取上下文，并简要总结当前状态。不要修改文件。' \
  /Users/naive/.grok/sessions/<encoded-cwd>/<session-id>
```

命令会输出统一的 `HandoffManifest`；线程和项目位于 `manifest.target`，恢复检查位于 `manifest.target.verification`，转换统计位于 `manifest.stats`。它不会修改 Grok 原始会话目录。

### Claude Code -> Codex

```bash
go run ./cmd/agent-handoff import-claude \
  --cwd /path/to/target-project \
  --continue-prompt '已恢复 Claude Code 上下文。请确认已读取并总结当前状态，不要修改文件。' \
  /Users/naive/.claude/projects/<encoded-cwd>/<session-id>.jsonl
```

Claude Code 会话是只读输入；命令将 `text`、`thinking`、`tool_use` 和 `tool_result` 规范化后，通过 Codex App Server 创建新 thread。需要只注入、不启动确认 turn 时添加 `--no-continue`。

### Codex bundle -> Codex

```bash
go run ./cmd/agent-handoff inject \
  --cwd /path/to/target-project \
  .handoff/sessions/<session-id>/<capture-id>
```

目录中需要包含 `response-items.jsonl`。这是完整重放模式，适合先验证链路，不适合长期承载超长会话。

也可以直接读取 Codex rollout JSONL：

```bash
go run ./cmd/agent-handoff import-codex \
  --cwd /path/to/target-project \
  --continue-prompt '已恢复 Codex 上下文。请确认已读取并总结当前状态，不要修改文件。' \
  /Users/naive/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl
```

需要生成可提交或跨机器传输的 Codex bundle 时：

```bash
go run ./cmd/agent-handoff capture-codex \
  --output .handoff/sessions/<session-id>/<capture-id> \
  /Users/naive/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl
```

输出目录包含 `response-items.jsonl`、`manifest.json` 和 `checksums.txt`。源 rollout 不会被修改；提交前应对源会话做敏感信息检查，必要时先使用脱敏副本。

### 修复项目归属

```bash
go run ./cmd/agent-handoff register-project \
  --cwd /path/to/project \
  --thread-id <codex-thread-id>
```

该命令更新本机 Codex Desktop 项目元数据，并在修改前生成：

```text
~/.codex/.codex-global-state.json.agent-handoff.bak
```

这是机器本地状态，不能提交到 handoff bundle 或 Git。Desktop 进程缓存旧项目列表时，需要完全退出并重新打开 Codex。

## Project Skill

项目级 Skill 位于：

```text
skills/agent-handoff/SKILL.md
```

它描述了源 Agent、目标 Agent、源会话、目标项目、适配器、验证和项目归属之间的通用流程。当前适配器只是第一批实现，Skill 本身不绑定 Grok 或 Codex。

## 路线图与 Todo

### P0：主流 Harness 的完整暴力迁移（第一阶段已完成，持续扩展）

目标是先覆盖格式和恢复链路，不追求 token 效率。每个适配器都必须保留原始证据，并提供可重复的转换统计和恢复验证。

- [x] 建立统一的 `SourceSession`、`NormalizedItem`、`TargetSession` 和 `HandoffManifest` 模型。
- [x] 完成 Grok -> Codex 的文本、system、reasoning、tool call 和 tool result 暴力迁移；附件、图片和更细的错误记录仍待补齐。
- [x] 增加 Codex -> Codex 的 capture、bundle 和 restore 命令（`capture-codex`、`import-codex` 和 `inject`）。
- [x] 增加 Codex Desktop 会话发现与导出命令（`export --session-id`，按 thread/session ID 定位 rollout）。
- [x] 增加 Claude Code session 的读取、规范化和 Codex 导入命令。
- [ ] 增加 OpenCode session 的发现、读取和 Codex 导入（实现步骤已记录在 `docs/opencode-adapter.md`）。
- [ ] 调研并接入其他主流 harness，例如 Gemini CLI、Cursor/Agent、Cline 等；没有稳定格式时保留原始文件并明确标记实验性。
- [x] 建立反向适配器接口：Codex -> Grok、Codex -> Claude Code、Codex -> OpenCode（统一 prompt-file；不写私有格式）。
- [x] 为已注册方向记录能力矩阵：文本、工具调用、思考记录、附件、恢复和验证能力。
- [x] 支持 Portable Bundle v2 导出、导入、校验和、版本号和确定性 `bundle_id`。
- [x] 增加 `dry-run`、Git remote/commit 冲突检测、journal、原子 lock 和重复导入保护。

### P1：更优雅、更省 Token 的上下文迁移

目标是从“把历史全部塞进去”升级为“保留完整证据，但按任务需要注入最小有效上下文”。原始会话仍可作为审计和重新压缩的依据。

- [ ] 将原始记录、规范化事件、持久状态和目标 Agent items 分层保存。
- [ ] 提取稳定状态：任务目标、当前阶段、关键决策、约束、已修改文件、命令结果、测试结果、已知问题和下一步。
- [ ] 对重复的 tool output、重复 assistant message 和无效中间事件做去重。
- [ ] 按 token budget 选择上下文：先注入任务状态和最近增量，再按相关性补充历史。
- [ ] 支持 checkpoint、增量 bundle 和从上次 checkpoint 继续。
- [ ] 引入“短上下文恢复”和“完整审计恢复”两种模式。
- [ ] 为压缩结果保留来源记录和摘要版本，确保压缩错误时可以回溯。
- [ ] 用真实长会话评估 token 节省、恢复准确率、遗漏率和恢复耗时。

### P2：Git 原生、无感切换

目标是让 Git 仓库成为开发切换的主要载体：用户切换机器、分支或 harness 时，拉取代码后即可自动获得可继续的上下文，而不需要手工搬运 Desktop 私有会话。

- [ ] 设计稳定的 Git-native 目录和文件格式，例如任务状态、决策记录、checkpoint、manifest 和增量上下文。
- [ ] 默认只提交可长期保存的 durable state；原始会话和可能包含敏感信息的内容采用显式选择或本地存储。
- [ ] 将代码 commit、handoff commit、Agent、机器、项目和恢复点关联起来。
- [ ] 提供 `handoff save`、`handoff load`、`handoff status` 和 `handoff diff`。
- [ ] 在 Agent 的 Stop/SessionEnd 等生命周期点自动生成或更新 handoff checkpoint。
- [ ] 在新机器 checkout/pull 后自动识别最近 handoff，并提示或执行恢复。
- [ ] 支持不同分支、不同开发者和不同 Agent 并行写入时的冲突合并。
- [ ] 增加敏感信息扫描、脱敏策略和提交前确认。
- [ ] 让恢复过程与具体 Desktop UI 解耦：Git 状态是事实来源，Desktop 项目登记只是本机显示层。
- [ ] 最终目标：切换 Agent 的操作退化为普通的 `git pull`、选择项目和继续工作。

## 设计原则

1. 先保证上下文可恢复，再做摘要和优化。
2. 原始证据与规范化上下文分离，压缩结果可以重新生成。
3. 代码状态由 Git 管理，Agent 状态由可移植 handoff 数据管理，Desktop 私有索引不进入 Git。
4. 适配器负责格式差异，核心流程负责校验、幂等、项目绑定和恢复验证。
5. 对不支持的方向明确失败，不猜测私有格式，不伪造目标 Agent 内部数据库。
6. 所有恢复操作都应可观测：来源、目标、版本、记录数、跳过数、错误和最终 thread ID 必须可追踪。

## 开发

```bash
gofmt -w cmd internal
go test ./...
go test -race ./...
go vet ./...
```

项目使用 Go 标准库实现核心链路，优先通过真实 harness 会话做端到端验证，再补充协议 fixture 和单元测试。
