# A8a · Claude Code 在工作前接收 Room 文本

2026-12-24 · 本地 main `06f22a7d` 加当时工作区，macOS arm64，Go 1.27.1，Claude Code 2.1.132，OpenCSG Anthropic Messages，`deepseek-v4.1-flash-1017`。见[主方案](../AGENT-BACKEND-MEMBER-INTERACTION-PLAN.zh.md)的 Claude Code 接入验证部分。

**在这个组合下，受控的两进程方案通过 A8a 隔离验证。** 每页先启动无工作能力的接收进程。原生正文与 Room 记录核对无误、末页确认且当前授权有效后，才允许新进程恢复原会话并请求模型。可以按此边界设计 A8b。正式成员入口仍关闭，未改生产代码、设备协议、普通预检或日常服务。

## 哪些事实可以独立核对

1. [CLI 夹具](../../internal/room/claude_probe_cli_test.go)使用独立 HOME、配置、临时目录、空工作目录与显式环境。每次都用 `-p --bare`，关闭日常设置、内置工具、斜杠命令和默认 MCP。只有工作用例按需提供一个[合成 stdio 工具](../../internal/room/testdata/claude_probe.py)。真实凭据只由测试宿主用于指定网关，CLI 使用本地占位值。未使用 Anthropic 订阅。
2. [Room 夹具](../../internal/room/claude_probe_real_test.go)走 [workerPage](../../internal/room/codex_worker.go)、[remoteTurn.handle](../../internal/room/collaboration_remote_backend.go) 和 [receiveGroupBodies](../../internal/room/input_stream_receipt.go)。发送前保存原操作、Session ID、页 Call 和本页原生消息 UUID 的对应关系。接收进程只有本地 Messages 端点，无工具、真实模型或转发路径。端点用固定合成回复结束这一轮，原生历史会多出这条回复。它不提供接收证明。
3. 宿主从独立配置目录重读 JSONL，检查会话、CLI 版本、目录、主链父子关系、原生用户消息 UUID、页序和逐字正文。队列、`last-prompt`、CLI 输出和私有回答均不计作证明。原页经 Room 校验后才推进游标。工作前再检查原绑定、当前执行、授权、取消、末页与完整记录。恢复请求中的原页也须按序完整出现。单次工作放行标记防止同页重新启动。
4. 发布只在独立故障用例中进行。仅允许一次 `send`，在 MCP 调用等待期间从原生记录读到唯一匹配的 `tool_use`、参数及 ID 后，再核对授权，按原操作与调用生成消息 ID。使用[现有发布与恢复判断](../../internal/room/remote_member.go)。停止时等待 CLI，核对进程组消失、调用工具的 MCP PID 消失及本机处理函数退出。业务是否生效另查原 Room。

## 同后端三组交替对照

每组两条路径使用同一随机代号及工具标识。原生直接交付问题，Room 交付正式文本页后用固定工作指令恢复。每题都是新进程，后两题使用原 Session ID。两路工作进程的客户端、模型、系统指令、网关转发和权限相同。只有第三题开放 `read_marker`。以真实模型完成的首轮完整三组为准，按执行顺序列出。每格依次为端到端秒数、CLI 报告的输入和输出 token，缓存读取均为 0。

| 组与路径 | 首问 | 重启追问 | 工具 | 接收进程耗时，毫秒 |
| --- | --- | --- | --- | --- |
| 1 原生 | 2.735 / 197 / 52 | 1.550 / 212 / 44 | 2.183 / 1214 / 57 | — |
| 1 Room | 2.015 / 256 / 64 | 3.218 / 341 / 285 | 2.487 / 2113 / 62 | 227 / 254 / 254 |
| 2 Room | 1.947 / 255 / 58 | 2.674 / 338 / 218 | 3.034 / 1955 / 52 | 236 / 228 / 243 |
| 2 原生 | 1.280 / 193 / 49 | 1.391 / 210 / 35 | 2.121 / 1184 / 56 | — |
| 3 原生 | 1.525 / 194 / 49 | 1.648 / 210 / 72 | 2.328 / 1259 / 56 | — |
| 3 Room | 2.320 / 254 / 42 | 2.435 / 338 / 136 | 2.879 / 1766 / 59 | 379 / 263 / 275 |

18 题回答均匹配，6 次工具各调用一次，原生请求和结果 ID 相符。每条路径三题的工作回合数和实际模型请求数均为 1、1、2，合计 24 次网关请求。Room 每题另有一次本地接收回合，游标依次为 1、2、3。无额外工具、任务重试或公开发布。全部正常退出。Room 耗时含建夹具或追加消息、确认和结清，追问三次都更慢。样本不足以估计稳定延迟。

| 样本 | 原生 Session ID | `read_marker` 调用与结果共用 ID |
| --- | --- | --- |
| 1 原生 | `712e60ce-ac4c-4d88-96f0-d29dfb495ad5` | `call_00_yrap8b0qcv6btmjwtagciooh` |
| 1 Room | `bfcf0e2f-ada4-495f-b906-9b8dd5544eaa` | `call_00_ztnhiudaeyqp3w76qtlc9lvw` |
| 2 Room | `f66fe436-139a-470c-a699-4f7830e8b125` | `call_00_8cz8tptqrqp8c5d9c2jmog8p` |
| 2 原生 | `eb5e1fec-d90f-45e0-8c9d-3c20918150a3` | `call_00_ywoi5vc0kf6ualpov3xkecc0` |
| 3 原生 | `68c4909b-e6ed-4300-90d5-c5f77e945491` | `call_00_z5st3yidkjodhyqoxm9hh1jj` |
| 3 Room | `4270b95d-9f55-4ef4-ac7d-f284f40aee8c` | `call_00_gdrdq7n9nn9ybkl353gtr4h4` |

## 中断与重开

每个 Room 有 21 条输入，分为 20 + 1。前两项在同一会话中顺序进行。后两项分别用新会话，要求末页只发布第一页的随机代号。计时从放行后的工作进程启动前算起。

| 中断点 | 重开后依据及结果 |
| --- | --- |
| 读回前 | 会话 `a306e818-a102-404d-9d6d-458ab68df69f` 的原生文件出现非空写入后，在端点答复前杀掉 CLI。游标为 0。重开 Room 和输入存储，按原操作和调用读回原生正文，确认到 20，仍禁止工作 |
| 确认响应丢失 | 丢弃末页确认返回及内存中的确认状态。重开后按原调用核对同一页，游标保持 21，无重投、无发布。错会话、错原生消息、错 Call、截断、颠倒页序、提前发送、用户或 Space 变化、成员或代际变化、撤权与取消均不能放行相应操作 |
| 工作已放行 | 会话 `952ec0cd-6b4f-4bf2-b885-503117897a52`，操作 `MQIBHAX2HMUSMT32GPACOFXCUQ`。工具已到达，提交前中断，1.854 秒退出。游标 21，最新序号 21，未发布 |
| 发布响应丢失 | 会话 `eb8b6822-41a6-4682-9114-f35fd5f7d4a9`，操作 `5EKG2HUAFW3NYVMU3FW6N443ZY`。1.596 秒发布，截断工具响应并停止，1.600 秒退出。游标 21，最新序号 22。重开后按原消息 ID、作者、成员、正文和回复目标核实仅一条发布 |

两次工作中断均拒绝了参数不符的调用匹配与同页再次放行。只核对已有结果，没有重派任务。接收期的故障与撤权由夹具控制。使用真实 CLI、本地 Room 和输入存储，未走真实设备配对、WorkerLink 断网、整机重启或生产账号撤权。设备上的凭据归属、隔离、安装升级、压缩后的历史、多工具并发和跨机退出回执仍需各自验收。正式接入不能让 Server 把模型密钥交给设备。

### 异常样本与证据边界

- 初始网关探测使用 `x-api-key` 返回 401。同一端点使用 Bearer 返回 200，返回模型名与短答匹配。
- 预跑先后将 `last-prompt` 元数据误当对话、把历史正文限定为内容块数组、在前一轮工作未结清时开启下一轮。分别出现恢复或证明失败、模型请求被夹具拦截、Room 状态冲突。改为区分原生记录类型、兼容字符串与内容块并保持完整正文匹配、按现有工作生命周期结清。预跑未并入三组数字。
- 首次中断试跑只重开 Room，分别核到零次和一次发布。加入 `readRemote` 后，操作 `ZTKSGGQEOVRJQOHLLSOCHBFCBP` 在 1.836 秒收到发布成功，1.841 秒退出，但重开时报发布结果未知。测试把会话放在 Room 外，导致恢复代码无法沿正式相对路径读取消息。当时临时目录已随测试清理，该样本只留下操作和日志，未完成独立复核。改用 Room 内的 `agents/<membership>/<generation>` 后，上表为独立新样本，原失败保留。
- 三组对照之后补强了 MCP PID、工具正文、原生接收中断、放行标记和落盘恢复断言。上表工作中断样本来自强化后的夹具。临时目录和 `--bare` 不能证明系统级隔离。固定本地回执影响原生历史，不能把本结果外推到无本地端点、其他 CLI 版本或其他网关。

## 复验

在仓库根目录运行。未设置显式开关时跳过。现在 Room 实验失败时，夹具会将合成 Room 和原生会话记录复制到独立的私有临时目录，路径见测试日志。先确认安装版本与目标匹配。第一条只需本机 Claude CLI，无真实模型调用。

```sh
export TEAMX_A8A_CLAUDE="$HOME/.local/bin/claude"
go test -race -tags=e2e -count=1 ./internal/room -run '^TestClaudeProbeReceipts$' -v
```

以下命令另需 Python 3、已单独获准的测试额度及绝对配置路径。默认模型须对应本次指定模型、原网关和私有凭据引用。每次生成新代号和新会话，执行前确认授权。检查所有子项是否执行。

```sh
TEAMX_A8A_CONFIG="$PWD/.teamx/config.toml" \
  go test -tags=e2e -count=1 ./internal/room -run '^TestClaudeProbe(Pairs|InterruptedSend)$' -v -timeout=12m
```

本次另执行了输入模块和 Room 定向回归。下列命令通过，`internal/membertools` 无独立测试。最终整理 CLI 夹具后，接收用例再次通过 `-race`，并用临时 Go overlay 把工作请求改到本地合成响应，复核一组原生与 Room 流程及两次发送中断。该检查使用真实 CLI 和 MCP，不增加真实模型样本。

```sh
go test -count=1 ./internal/inputstream ./internal/membertools
go test -count=1 ./internal/room -run '^Test(InputReceipt|RoomConfirmation|RemoteMemberProofContinuation)'
```
