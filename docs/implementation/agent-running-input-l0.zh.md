# Agent 执行中输入 L0：关键能力验证

日期：2026-12-09。对应[运行中输入方案](../AGENT-RUNNING-INPUT-PLAN.zh.md)的 L0，验收通过；L1–L3 尚未实施，日常服务未采用本功能。

## 固定验证对象

| 对象 | 本次值 |
| --- | --- |
| DSH 安装包 | npm `@deepseek-ai/dsh@0.2.3-alpha.4`，独立安装，完整依赖由夹具目录的 `package-lock.json` 固定 |
| Node | `26.13.1`；安装包要求 `^24.22.3 \|\| >=26.13.1` |
| SRT | `@anthropic-ai/sandbox-runtime@0.0.83` |
| 平台 | macOS ARM64；native ACP＋SRT 最小文件路径探针 |
| 模型 | 本地 HTTP／SSE 确定性响应，无真实模型凭据，无平台操作 |
| TeamX | 工作区中的实际 `internal/agent/dsh` 适配层；仅测试执行器追加隔离插件 |

生产 `packaging/dsh/package.json` 仍固定 `0.2.2-rc.1`，`packaging/dependencies.lock.json` 的 Node 为 `24.22.2`，后者不满足本次目标 DSH 的最低要求。本次没有更改这些锁、既有 Session、运行配置或服务。L0 的能力结论只适用于上述固定安装包，不代表旧打包版本已支持；L1/L3 选择运行时及交付时须同时处理 Node 要求和既有 Session 兼容门禁。

## 结果与证据

| 检查 | 结果 |
| --- | --- |
| pre-step 补入本步 | 第一份实际模型请求包含 `TEAMX_L0_PRE_STEP`；持久化 Session 记录相同的 `user/message`，来源为 `teamx-input-update` |
| 正常停止时注入 | 第一份模型响应正常 stop 后，停止 hook 注入 `TEAMX_L0_TURN_STOPPING`，进入第二步模型请求；该消息也正常持久化 |
| 原执行继续 | 共两份模型请求、一个 `turn/start` 和一个 `turn/end`；第二份响应被同步屏障阻塞时，原 `Run` 仍在途，第二个 `Run` 被 `ErrBusy` 拒绝 |
| 根身份 | 宿主取得 ACP Session ID 后发布最小元数据，两个 hook 的根 Session ID 均匹配；不读取 `backend.json` |
| 消息依赖 | 从明确的安装包 CLI 入口解析 `@deepseek-ai/dsh-llm` 公开导出，以受保护的模块 URL 交给私有目录中的插件；实际加载成功 |
| 公开清理 API | `agent.inbox.remove` 能移除本探针自己排队的另一条消息，该消息未进入模型请求 |
| SRT 路径 | 控制文件、复制的插件和公开依赖可读；恢复文件不可读，control 和运行时依赖不可写；同一沙箱进程能观察宿主对两个控制文件的原子替换 |
| 元数据清理 | 宿主在 native Session 正常结清后移除根身份文件；SRT 探针退出后移除两个临时控制文件 |

安装包实际 Session 日志位于隔离 `DSH_HOME/sessions/.../session.v4.jsonl.zstd`。验收在正常关闭后用该 Node 的公开 Zstd 解码 API 读取真实磁盘日志，再校验事件；没有把 hook 自写轨迹或内存快照当作持久化证明。

复跑入口为[最小验收夹具](../../scripts/agent_running_input_probe/README.zh.md)，Go 用例为 `TestRunningInputInstalledRuntime`（`e2e`＋显式环境开关）。普通测试默认跳过该进程验收；夹具执行时任何能力失败均返回非零。最终原始报告为本地 `.local/agent-running-input-l0-final/report.json`，模型／Session 材料保留在同一目录，不纳入版本控制。

相关回归 `go test ./internal/agent/dsh ./internal/agent/srt` 通过，包括原桥接交付／持久化、Session 生命周期和 SRT 策略组件；未运行全仓测试或真实模型验收。

## L1 接线结论

可按原方案继续：pre-step waterfall 保留 `next()` 的原决定并追加消息；turn-stopping 通过公开 `inject` 让原循环进入下一步。无需修改 DSH ACP、私有 Agent 字段或单执行保护。

运行时依赖不能通过私有插件目录内的 bare import 假定可得。L1 由适配层从实际采用的受信任安装包确定公开模块入口，配置给现有桥接插件；SRT 复用既有受保护的运行时只读路径。根 Session 元数据由适配层在首个 prompt 前独立原子发布，放在与执行绑定相同的控制目录，保持两个文件各自的 owner。

本阶段未实现更新接口、正式 Inbox 闭环、群聊、真实子 Agent 隔离／取消／限额矩阵或真实模型纠偏；这些仍按 L1/L2 的出口验证。SRT 本次为 macOS 最小探针，未验证 Linux 的目录挂载、受控 endpoint、完整 DSH／SRT 执行或安装交付；L3 仍须用目标 Linux 的隔离实例补齐实际差异，保留现有运行服务。
