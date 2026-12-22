# R0c · 远程 Codex 成员的接入成本与候选验证

**[R0c.4 本机复测](remote-codex-member-r0c4.zh.md)已跑通两项优化。** 原生会话文件补足了 Turn 视图遗漏的证据。恢复和权限边界仍需验证。[R0c.3](#r0c3) 保留的 R0a 路径继续作为基线。

## R0c.1 · 同后端基线

2026-12-22，基于本地 main `922035cc` 及当日未提交工作树，含 [R0a](remote-codex-member-r0a.zh.md)、[R0b](remote-codex-member-r0b.zh.md) 和同期私信任务改动。对应[远程成员方案第 4.1 节](../REMOTE-CODEX-MEMBER-PLAN.zh.md#41-每个后端的性能对照)。本阶段只测现状。

**主要额外等待集中在接收回合与重复账号检查。** 相同代号追问，原生本地回显收到发言的中位数为 2.30 秒，直接接入 Room 后发布为 23.26 秒，同机 WorkerLink 为 21.42 秒，跨机为 22.62 秒。慢的部分在本机接入时已经出现。三组尚不足以承诺稳定延迟。

45 个样本均答对。9 次原生文本、9 次本地回显、27 次正式发布，均无额外工具调用、失败步骤、漏发或重发。15 道命令题均有一次匹配的成功命令。27 次正式页均通过原生证据、游标与线程检查。下文只使用本次新采样，未混入 R0a、R0b 的历史时间或两条原生路径的预跑。

## 额外时间花在哪里

先以 A 回显为参照，它也要完成真实的动态工具调用和私有收尾。A 两条路径冷启动都有一次账号检查（3.27–10.02 秒）和一次新建线程（0.04–4.25 秒），续聊均为零次。B、C 每轮均有两个账号检查和两个原生回合。下表将 B、C 的共同步骤按任务合并，每行 9 个样本，各列独立取中位数，单位秒。

| 任务 | 账号合计 | 其中工作前 | 线程合计 | 只读接收 | 工作含发言 | 发布后至结清 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 首问 | 7.40 | 3.76 | 3.54 | 6.16 | 10.00 | 2.27 |
| 追问 | 8.48 | 4.08 | 0.10 | 5.59 | 8.57 | 2.15 |
| 命令 | 8.39 | 4.42 | 0.11 | 7.03 | 13.06 | 2.21 |

1. **续聊首先受重复初始化影响。** 原生常驻进程直接接下一问，B、C 每轮重起三个 App Server。两次账号 RPC 合计 5.76–14.73 秒，全程没触发适配器的路由超时重试。首问相对 A 只多一次，工作前那次中位 3.76 秒。续聊两次都是新增调用。单算三次进程创建至初始化，中位共 115 ms。单纯减少进程启动时间收益有限，复用的主要潜在收益在于能否安全减少附带检查。
2. **独立接收回合是每轮固定增加的步骤。** 27 次接收耗时 4.48–9.57 秒，中位 6.14 秒。另起进程独立读取历史的 RPC 仅 3.3–24.6 ms，中位 5.5 ms。首问按每次接收加工作前账号检查再取中位为 10.01 秒，追问按接收加两次账号检查为 14.88 秒。这些是已观察的等待，不能直接当作优化后可节省的时间。先验证能否在模型工作前独立读回已持久写入的输入，不能删除证明。
3. **工作阶段也有差异。** A 回显追问从原生 turn/start 至结束中位 4.06 秒，B、C 工作回合为 8.57 秒。后者多了正式页、成员指令和接收历史，又在新进程恢复。缓存、连接状态及服务端等待未控制，差异无法继续拆分。B、C 扣除CSV 说明中列出的各阶段后，还剩 0.89–1.50 秒未细分。
4. **WorkerLink 业务往返小于秒级的原生波动。** 每轮 claim、page、proof、send、finish 的设备往返合计中位数，回环 191 ms，跨机 277 ms。B 本地 page、proof、send 处理本身合计中位 168 ms。C 还包括设备回执和 Server 状态持久化。按组和任务对齐，C 回环收到 send 比 B 早 9.57 秒至晚 9.66 秒，不能用总时差推算通信成本。暂不优先改传输或活动机制。

### 步骤与上下文

下表按任务分别汇总输入、其中缓存、输出 token 的中位数。A 每格有 3 个样本，B、C 合并每格 9 个。缓存计入输入，计数不能直接换算成费用。

| 路径 | 首问 | 追问 | 命令 |
| --- | ---: | ---: | ---: |
| A 文本 | 8674 / 7808 / 5 | 8700 / 8671 / 9 | 17534 / 17431 / 39 |
| A 回显 | 17511 / 8728 / 25 | 17664 / 17580 / 31 | 26866 / 26704 / 59 |
| B、C | 28180 / 18565 / 35 | 31725 / 30532 / 36 | 47409 / 46103 / 80 |

短答和追问中，A 文本没有工具步骤，A 回显和 B、C 均有一次 send。命令题各多一次 shell。对应的用量更新，A 文本为 1、1、2，A 回显为 2、2、通常 3，B、C 为 3、3、4。第三组 A 回显命令题有两步成功工具，只观察到 2 次用量更新、17819 个输入 token，保留原值。未观测到实际模型请求数。

## 一次短答和一次续聊经过哪些步骤

下表中的次数为**首问 / 原线程追问**，假设每次一条新消息、单页、一次发言、无恢复。DSH 列按当前代码梳理常见成功路径，模型选择的工具次数可能变化。Codex 列描述现有隔离成员夹具。协作 Worker 的 Assignment、源码和交付不参与本次对照。

| 发起方与动作 | DSH 私信 | Codex 私信 B / C | 保护的约束与取舍 |
| --- | --- | --- | --- |
| Room 准入及准备 | [MemberAgent](../../internal/room/member.go) 每轮记预算、保存运行中 Turn。[Host](../../internal/room/dsh_host.go) 每轮校验身份、准备目录与策略、签发输入绑定 | [夹具](../../internal/room/remote_codex_member_test.go) 每轮构造运行中 Turn、创建真实输入会话和 1 个页调用。C 由设备领取 1 / 1 个 Job，B 直接装配 | 必须绑定成员、代际、当轮和原操作。夹具控制调度，未测真实排队、预算和创建授权。正式构建的 `nativePage` 仍要求协作准入 |
| 后端打开与账号 | [DSH](../../internal/agent/dsh/session.go) 启动 ACP 主进程 1 / 0 次，检查运行时、握手、模型与推理配置，按需另查版本。ACP 要求无额外认证方法，模型凭据随配置装配 | [适配器](../../builtin/agents/codex/factory.go) 每轮 Open 1 次，接收、查历史、工作共 3 / 3 个 App Server。Open 和每次 runServer 均核验安装和本地登录，接收与工作各有一次 `account/read` | 原账号、安装和权限必须有效。能否少做一次原生检查取决于失效检测与隔离证据。设备上线预检另计 |
| 原生会话 | ACP `session/new` 1 / 0，常驻时无 resume。每轮一次 `session/prompt`，内部可多次请求模型 | 接收时 `thread/start` 1 / 0，含工作在内 `thread/resume` 1 / 2。每次 attach 检查工作目录、权限、模型、MCP 和特性 | 同一线程承载连续上下文。重开要检查原绑定、配置和代际。原线程续聊与重启恢复分开判断 |
| 读取与证明 | 模型通常调用一次 inbox read。[输入桥](../../internal/agent/dsh/input_bridge.mjs) 在最终结果进入历史后、下次模型请求前 flush 并回传原调用的正文摘要。CLI 还需验证完整前台输出 | [RunPage](../../builtin/agents/codex/factory.go) 每轮在 receive 权限下读页，发起 1 次只读接收回合。进程退出后另起进程 `thread/read` 1 次，[逐项核对](../../builtin/agents/codex/server.go)原线程、最后一轮、调用和完整正文，发起 1 次 Confirm | [输入模块](../../internal/room/input_stream_receipt.go) 对照已存结果才推进游标。证明不可省。DSH 没有单独要求模型回复 OK，Codex 省去接收回合的实验见 R0c.2 |
| 开始工作和发言 | 同一个 ACP prompt 内继续，按需使用 CLI，经 [HTTP send](../../internal/room/service.go) 发布 1 / 1 次 | 末页确认后，工作进程复核原生记录和摘要，开始 1 / 1 次工作回合。模型调用一次 Dynamic Tools `send`，C 经 WorkerLink 转发，B 直接回调。Server 按操作与调用生成消息 ID | 必须在证明后开放工作。两条路径均由 [Room](../../internal/room/task_plan_request.go) 持久发布，私有末答不能充当发布凭证。工具后的模型收尾可能晚于用户可见回复 |
| 结清与复用 | 每轮等待 ACP 终态、权限回调与输入结清，取消时等待工具停止。正常空闲可保留主进程，关闭时再清理 | 每个进程退出都检查进程组，每轮关闭组件并核对已结清检查点。C 的[设备](../../cmd/teamx-worker/execute.go)另存原请求回执，经 [finish](../../internal/collaboration/workerlink/work.go) 结清 1 / 1 次 | 保留交付屏障、进程退出证据和幂等回执。确认发布后仍不能提前释放未结清操作 |

## 对照设计

同一台 macOS 15.7.4 arm64 设备，Go 1.27.1，Codex CLI 0.179.0，受管 [gpt-6.1-sol / low](../../builtin/agents/codex/config.toml)，同一登录来源、模型路由和工作沙箱。每条路径新建私有 HOME、CODEX_HOME、空工作目录和独立线程。模型进程沿用原代理环境，工具禁网。未代理、改写或抓取模型请求。没有读取日常线程。

| 路径 | 对照条件与差异 |
| --- | --- |
| A 文本 | [原生探针](../../builtin/agents/codex/send_probe_darwin.go) 直接发同一问题，取完整原生回复，无动态工具 |
| A 回显 | 同样的单进程连续三轮，额外提供与 B、C 相同的 send 定义及简短发言指引。本机返回相同格式的 seq，检查回显正文，不产生 Room 消息 |
| B 本机 | [直接装配](../../internal/room/remote_codex_baseline_test.go) CheckedRuntime 和 PageComponent。复用 C 的正式页、成员身份校验、回执和发布处理。无设备传输、设备日志或远程占用 |
| C 回环 | 同机 Room 与 [Worker](../../cmd/teamx-worker/member_e2e_test.go) 两个测试进程，经回环 HTTPS、专属授权和真实 WorkerLink，关闭可选活动 |
| C 跨机 | Linux amd64 的独立 Room 测试进程和同一 Mac 设备，通过 SSH 隧道内的 HTTPS。Server 使用临时非特权 UID、私有目录和回环端口。未覆盖公网网关 |

每组新生成 7 位代号，各路径组内用同一代号。第一轮记住代号只答“收到”，第二轮不提供代号，要求复述。第三轮要求单独执行一次 `printf 71` 并仅回答输出，核对原生命令、成功退出、工具次数和最终答案。B、C 另外核对作者、MembershipID、消息 ID、seq、消费游标和线程，第二轮重查原回执并拒绝异文重放。B、C 的用户文字包在正式页内，另有成员指令、接收确认与工作提示。A 直接接收问题。上下文、缓存与工具存在这些差异，不能把总时差全部归给某一项。

## 三组逐轮结果

两列逐组时间按第 1、2、3 组排列，单位秒。A 文本取完整回答，A 回显取调用到达，B、C 取 Room 持久发布。完成一列取同轮 A 原生回合结束或 B、C 执行结清。表中中位数只描述这三组。

| 任务 | 路径 | 三组回答 | 回答中位数 | 三组完成 |
| --- | --- | ---: | ---: | ---: |
| 首问 | A 文本 | 13.66 / 15.30 / 18.16 | 15.30 | 13.66 / 15.30 / 18.16 |
| 首问 | A 回显 | 10.73 / 15.57 / 17.72 | 15.57 | 14.52 / 17.71 / 19.73 |
| 首问 | B 本机 | 24.48 / 29.06 / 34.17 | 29.06 | 27.15 / 31.69 / 37.57 |
| 首问 | C 回环 | 24.65 / 25.68 / 24.60 | 24.65 | 26.79 / 27.52 / 26.88 |
| 首问 | C 跨机 | 26.96 / 29.66 / 36.09 | 29.66 | 29.06 / 32.45 / 38.25 |
| 追问 | A 文本 | 2.09 / 2.06 / 1.59 | 2.06 | 2.09 / 2.06 / 1.59 |
| 追问 | A 回显 | 1.75 / 2.31 / 2.30 | 2.30 | 3.86 / 4.06 / 4.19 |
| 追问 | B 本机 | 27.46 / 23.26 / 20.46 | 23.26 | 30.98 / 24.72 / 22.33 |
| 追问 | C 回环 | 21.42 / 22.79 / 20.22 | 21.42 | 23.16 / 25.77 / 21.72 |
| 追问 | C 跨机 | 26.69 / 22.62 / 21.04 | 22.62 | 28.84 / 25.04 / 23.65 |
| 命令 | A 文本 | 6.90 / 4.15 / 4.54 | 4.54 | 6.90 / 4.15 / 4.54 |
| 命令 | A 回显 | 4.30 / 6.42 / 3.78 | 4.30 | 6.26 / 8.62 / 8.36 |
| 命令 | B 本机 | 24.98 / 29.12 / 27.43 | 27.43 | 27.02 / 31.30 / 31.15 |
| 命令 | C 回环 | 34.65 / 25.57 / 27.84 | 27.84 | 37.22 / 28.62 / 29.97 |
| 命令 | C 跨机 | 30.63 / 25.38 / 33.84 | 30.63 | 32.46 / 27.59 / 39.32 |

完整的 [45 行逐轮数据](remote-codex-member-r0c.csv) 按执行顺序保留。第一组顺序依次为文本、回显、本机、回环、跨机，第二组从本机开始，第三组从跨机开始，均循环执行。每条路径连续做完三轮再切换。

- `_ms` 为毫秒，`_us` 为微秒，`_B` 为字节，空字段表示不适用或未观测。turn 1、2、3 分别为首问、追问和命令。answer 是原生回答或调用到达，reply 是正式发布，completed 是原生回合结束，settled 是接入路径结清，closed 从第三轮开始计至 A 进程退出。
- account 与 thread 为整轮累计，带 2 的字段为其中第二次耗时。residual 用完成耗时扣除启动、账号、线程、接收、历史、读页、证明和工作，含剩余调度、运行时检查与收尾。毫秒取整会产生不足 1 ms 的负差。
- steps 含 send 和命令，timed 是可匹配开始与结束的步骤数，tool 为这些区间之和。B 的 page、proof、cli 是本地处理时间，C 为请求往返，cli 对应 send。C 的上下行只计 claim 至 finish 的业务载荷。

### WorkerLink 应用载荷

每格依次为成功次数、设备上行 B、下行 B、累计往返 ms。计 JSON 请求和响应体，排除 HTTP 头、TLS、SSH 和驱动。wait 长轮询和执行重叠。

| 类别 | C 回环 | C 跨机 |
| --- | ---: | ---: |
| connect | 3 / 1227 / 177 / 49.7 | 3 / 1227 / 177 / 384.9 |
| report | 3 / 486 / 228 / 49.9 | 3 / 486 / 228 / 128.7 |
| wait | 53 / 4240 / 6756 / 247900.4 | 56 / 4480 / 7170 / 274992.3 |
| sync | 56 / 22904 / 6933 / 44.2 | 58 / 23722 / 7271 / 2286.4 |
| claim | 9 / 2322 / 9075 / 131.3 | 9 / 2322 / 9075 / 643.4 |
| page | 9 / 2547 / 3152 / 1083.3 | 9 / 2547 / 3179 / 722.1 |
| proof | 9 / 4961 / 459 / 263.7 | 9 / 4988 / 459 / 469.1 |
| send | 9 / 2754 / 630 / 318.1 | 9 / 2754 / 630 / 463.7 |
| finish | 9 / 2403 / 459 / 113.6 | 9 / 2403 / 459 / 395.3 |

两种 C 路径的业务事件均各 9 次，没有重试。简要活动关闭，activity 为 0 次。成功 sync 的应用往返中位数为回环 0.42 ms、跨机 39.56 ms，排队中位数为 14 ms、83 ms。关停期间另有回环 3 次 wait、跨机各 1 次 wait 和 sync 未取得响应，未计入表内。跨机的读页并不必然更慢，Server 机器与磁盘也变了。

## 计量口径

- 时钟从 A 提交问题或 B、C 提交用户消息开始。A 首轮包含安装检查和 App Server 启动，后两轮在同一进程直接发起。B、C 在首次提交前完成独立预检，含权限检查和空线程初始化，无模型回合。C 还在计时前完成连接、认证与预检上报。冷指本次会话尚无进程和线程，未清理系统及服务端缓存。
- A 文本计至原生回合完整结束。A 回显计至探针收到调用，B、C 计至 Server 收到可处理的 send，另记发布返回时刻。A 回合完成后仍可续聊，第三轮后才关闭进程。B 计至关闭与检查点复核，C 计至 Server 收到 finish。随后的设备确认、夹具断言和测试 Turn 落盘未计入。
- 队列从派发到收到 claim。启动计至 initialize 完成，账号和线程分别计原生 RPC。历史只计独立读取。接收、工作均从 turn/start 计至 turn/completed，工作包含工具往返及后续模型等待。收尾为发布至结清，和工作重叠。进程校验、沙箱探测、磁盘写入、进程退出及未拆出的等待仍在总时间内。
- 原生用量通知按线程和回合过滤，用变化的 `tokenUsage.total` 去重，累加 `last`。输入含缓存命中。用量更新次数只能辅助判断模型工作量。实际模型请求数、内部重试、连接、首字节、生成时间和网络字节均不可独立观测，留空。账号、线程和模型回合耗时均包含原生处理，不能解释成纯网络 RTT。

## 单独的边界复验与限制

同机双进程运行 `boundary`，与上表的正常样本分开。这组使用真实 Codex、正式输入和 Room，复用 R0a 断言。断开的是单次 HTTP 响应，设备仍可重连，未模拟持续离线。

| 场景 | 验收结果 |
| --- | --- |
| 返回页和发言回执时断开 HTTP | 两次均在 Proxy 处理后中断。读页时游标仍为 0，发言时游标为 3、回复已在 seq 4。第二次派发被阻止。原事件各重传一次，核对请求及回执一致。两轮分别在 27.13、21.12 秒发布 |
| 重启后追问 | 停止设备，关闭测试监听，重开 Room Actor、Store 和授权日志，再启动设备。原线程代号和前缀正确，发布 21.09 秒，结清 23.19 秒。Server 测试驱动进程保留 |
| 21 条消息两页 | 第一页在 9.91 秒结清，没有工作或发言。末页确认后取回第一页标识，累计 36.42 秒发布，40.63 秒结清 |
| 交付正文前取消 | 在原线程请求下一页时取消已领取的操作。没有交付正文、确认或发言，用户消息仍未读。设备核对进程已结清、原操作和原请求的失败回执，Server 等待同一操作 finish。未覆盖工作中途取消或取消后的再续聊 |

Codex、WorkerLink、teamx-worker 和架构包测试通过，Room 定向测试覆盖 Codex、Remote、Worker、正式页、错误证明、重开和分页。定向 race 覆盖用量去重、进程组退出、工具准入、设备回执、断连与取消、R0b 的本地回显和中断结清。补验时直接在仓库根运行 Room 测试二进制，两个 R0b 用例找不到相对路径 `testdata/r0b`，从 `internal/room` 重跑同一二进制通过。

- 正常样本用同一批编译产物串行执行。第一组首问开始时原生预跑仍在收尾，另有本地编译和测试负载，未控制模型服务拥塞、缓存和系统负载。B、C 测量的是相同输入流程，正式页中含各自的身份、时间等元数据。
- 采样启动后合并了测试计量输出代码、补了边界用例和驱动的步骤检查，未改变接收、会话或发布逻辑。最终版重新编译 Mac、Linux 测试程序，用最终检查回放 15 组路径日志，另验证 75 份被更改的计数或轮次均遭拒绝。边界复验使用更新后的同机二进制，未重跑完整 45 个模型样本。
- DSH 仅做源码机制对照。未运行全仓回归、浏览器、真实公网网关或正式部署。Linux 临时目录已清理，验收前后日常服务均活跃且主进程号一致。无新用户入口，未变更日常服务、模型路由、后端默认值和既有会话。

## R0c.1 复验

在 macOS 仓库根目录编译。以下命令仅在显式启动驱动时使用本机 Codex 登录和真实模型。日志只保留类别、数量、运行时版本和时间。指定安装或登录文件时沿用 `TEAMX_CODEX_BINARY` 和 `TEAMX_CODEX_AUTH`。

```sh
out=$(mktemp -d)
go test -tags=e2e -c -o "$out/room.test" ./internal/room
go test -tags=e2e -c -o "$out/worker.test" ./cmd/teamx-worker
python3 scripts/remote-codex-member.py --suite baseline \
  --server "$out/room.test" --worker "$out/worker.test" > "$out/local.log"
```

要在三组轮换中加入跨机路径，直接使用下面的驱动命令。SSH 账号使用隔离的普通用户和专属目录，可转发回环端口。只传 Linux Room 测试二进制。若使用外层降权脚本，需保留标准输入输出、测试参数和两个合成测试变量 `TEAMX_R0A_SUITE`、`TEAMX_R0C_CODE`。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -tags=e2e -c -ldflags='-s -w' \
  -o "$out/linux.test" ./internal/room
scp "$out/linux.test" "$SSH_HOST:$REMOTE_DIR/linux.test"
python3 scripts/remote-codex-member.py --suite baseline \
  --server "$out/room.test" --worker "$out/worker.test" \
  --ssh "$SSH_HOST" --remote-server "$REMOTE_DIR/linux.test" > "$out/baseline.log"
```

单独验证断开响应、重启、分页、取消，以及不调用模型的组件与定向 race 检查。

```sh
python3 scripts/remote-codex-member.py --suite boundary \
  --server "$out/room.test" --worker "$out/worker.test"
go test ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture
go test ./internal/room -run 'Codex|Remote|Worker|UnifiedRoomTimelineNativeLogAndPagination|RoomConfirmationReopensSamePageProof|InputReceiptRequiresFinalBodyProof'
go test -tags=e2e ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -race -tags=e2e ./builtin/agents/codex ./internal/collaboration/workerlink/server ./cmd/teamx-worker ./internal/room \
  -run '^Test(MemberTurnUsage|CancellationJoinsGroup|MemberToolAdmission|ReceiptRequiresExactNativeRecord|RemoteCodexMemberGrant|ExecuteCancellation|ExecuteLostResponse|PendingAfterReplacementAndRestart|ParallelCancellationAndRecovery|RecoverOnlyJoinedTurn|CodexFormalPage|RemoteCodexProxyEcho|RemoteCodexProxySettlement)$' -count=1
```

<a id="r0c2"></a>

## R0c.2 · 单项验证

2026-12-22，同一台 Mac、同一登录来源和 Codex CLI 0.179.0，沿用受管 `gpt-6.1-sol`、low、私有 HOME、空工作目录和原权限配置。每例独立建代际。使用[原生能力夹具](../../builtin/agents/codex/member_candidates_e2e_test.go)和[代理中断夹具](../../builtin/agents/codex/member_disconnect_darwin_test.go)。实验只提交合成文本，禁止业务调用。

**两项候选均止于原生能力验证。** 免回合方案缺少可独立核对的接收记录，复用进程缺少等价的当前账号检查证据。继续保留 R0a 的只读接收、退出后另进程核验、Server 确认和新进程恢复。原路径的账号检查局限见 R0c.3。本阶段没有合并候选、接入 Room、发布消息或重跑 A/B/C。下列时间不能从基线延迟中直接扣除。

### 工作前能否省去接收回合

按本机 App Server 导出的实验协议选择两个入口。新建只读线程后提交，收到响应就取消订阅并按原适配器方式退出进程组。另起进程核对原线程 ID，先用 `thread/read(includeTurns=true)`、`thread/turns/list(itemsView=full)` 独立读取，再用只读权限恢复。

| 路径 | 三组观察 | 判断 |
| --- | --- | --- |
| `thread/inject_items` | 注入 user 消息，带随机 ID、多行中文和尾换行。RPC 均成功，两次独立查询和恢复均为 0 个 Turn | 无从验证原生 Turn、调用和完整正文。不能由此断言模型永远看不到注入内容 |
| `thread/queue/add` 后立即退出 | 返回的排队 ID 非空，调用与正文匹配。独立查询和队列列表均为空，恢复时均出现 1 个 Turn | 首版夹具预期恢复也为空，三次均报错。补验改为核对恢复记录，即使使用它自身的 Turn ID 也必须拒绝缺失的原调用或正文 |
| 入队后保持连接 | 没有发送 `queue/start` 或 `turn/start`，分别在 12.10、25.66、8.68 ms 收到原生回合启动事件，6.81、6.63、4.72 秒结束 | 每次各有 1 次用量更新、5 个输出 token、0 个工具步骤。回合完成后另起进程能核对原线程、Turn、调用与正文。接收模型回合仍然存在 |

中断补验三次。前两次恢复出的 Turn 均有 0 个 item，原生证明被拒绝。第三次独立 `thread/read` 返回 RPC `-32603`，测试失败并停止，未重试、未恢复。另一次开发期复核也未匹配正文，未计入三组。立即退出与自动启动存在竞争，不能把任何一次排队回执视为已经持久接收。未直接解析或改写 Codex 私有存储。

### 同一操作内复用 App Server

两条路径均先做一次只读接收。原路径退出后另起进程核验，再用第三个进程恢复。复用路径取消订阅，保留接收进程，独立启动第二个进程读取同一私有目录中的历史，再由原进程执行第二次 `account/read` 和 `thread/resume`。六例独立读取与恢复均匹配原线程、Turn、调用和完整正文，通过受管权限检查后退出，未运行工作回合。没有跨操作留存进程或改变容量语义。

| 单项耗时 | 新进程 | 同进程复用 |
| --- | ---: | ---: |
| 各轮启动合计中位，ms | 166.39 | 90.65 |
| 首次账号读取中位，s | 3.95 | 3.11 |
| 第二次账号读取，三组原值，ms | 2975.40 / 3712.01 / 8890.18 | 1.226 / 1.421 / 1.061 |
| 建线程中位，s | 4.55 | 3.91 |
| 独立读取中位，ms | 4.16 | 4.01 |
| 恢复线程中位，ms | 44.21 | 43.00 |

**第二次读取从中位 3.71 秒降至 1.23 毫秒，两边都调用了两次。** 首次读取、建线程和接收本身也有波动。实验测到复用进程内的 RPC 等待减少，尚未证明可以安全省去工作前的新进程检查。三组采样时复用路径只探测原生接口，未执行日常新进程启动前的整套安装与登录复核。最终夹具在独立读取前和恢复前都补查本地凭据变化与两个可执行文件的摘要。补查后单独跑了一次真实进程 race，通过，第二次账号读取为 1.616 ms，未混入三组统计。

### 断开测试代理后，账号读取仍可成功

单独对测试子进程设置回环 TCP 转发，沿用系统手动 HTTPS 代理。首次成功后关闭已有转发并拒绝新连接，重读账号，再让新进程读取。只统计连接，不解密流量。每次只调用一次 `account/read(refreshToken=false)`，不发送模型回合。

| 代理阻断后 | 第 1 组 | 第 2 组 | 第 3 组 |
| --- | ---: | ---: | ---: |
| 原进程读账号，ms | 1.040 | 1.104 | 1.066 |
| 新进程读账号，ms | 3058.86 | 6636.24 | 3943.45 |
| 原进程 / 新进程被拒连接数 | 0 / 6 | 0 / 6 | 0 / 6 |

六次读取都返回 ChatGPT 登录状态。连接数含后台发现，无法逐次归属到 RPC。预跑曾假定新进程必然报错，实测也返回成功，随后增加拒绝计数并复验。**单独的登录状态不足以证明此刻远端仍接受凭据。** 此实验仅阻断测试代理，未撤销真实账号或设备，未证明原路径会越权工作。新进程仍保留重新读取登录文件、过期判断、冻结账号和运行时比对，以及原生明确返回 401 时拒绝续接的机会。

[本地检查点测试](../../builtin/agents/codex/process_unix_test.go)用合成登录与安装验证原路径。已确认、尚待工作时，切换账号、同账号凭据过期或替换二进制均在创建工作进程前拒绝，原检查点完整保留。组件和定向 race 覆盖原生证明、待办、分页、明确 401、设备授权、撤权、取消和进程组结清。代理中断另做了一次真实进程 race，结果同上。仍需在选型时区分 TeamX 的当轮授权、原生登录和模型实际准入，核对失效时的拒绝与续办。未做真实账号撤权、正式部署或全仓回归。

### 逐轮数据与复验

[21 条主要观测](remote-codex-member-r0c2.csv)按实验归类。前 12 条按轮换执行顺序记录，另列自动启动、代理阻断和中断补验各三次。保留首版的三条 `unexpected-resume` 和一条 `read-rpc-32603`。其余 `pass` 仅代表观测符合夹具断言。后段采样与部分补验、编译并行，服务负载和缓存未控制。未观测实际模型请求数。

- `_us` 均为微秒。启动为各进程累计，账号与线程分列，自动启动和结束均从入队前计时。离线组的第二次读取属于原进程，`fresh_offline_us` 属于新进程。
- `read/list/resume` 为 Turn 数，`items` 为恢复后末轮条目数，`restored_queue` 为重开时队列条目数。空值表示不适用或未观测。复用对照核对具体证明，未另输出 Turn 数。

在 macOS 仓库根目录运行。真实探测需显式开启，会使用本机登录并产生模型调用。代理实验另需已启用的手动回环 HTTPS 代理，不修改系统代理。中断探测可能再次报错，应保留失败及已完成的阶段。重跑时使用当前夹具对恢复出的 Turn 逐项核验。

```sh
out=$(mktemp -d)
go test -tags=e2e -c -o "$out/codex.test" ./builtin/agents/codex
for group in 1 2 3; do
  cases='Reuse/fresh Reuse/reuse Input/thread/inject_items Input/thread/queue/add'
  if [ "$group" = 2 ]; then
    cases='Reuse/reuse Reuse/fresh Input/thread/queue/add Input/thread/inject_items'
  fi
  printf '%s\n' "$cases" | tr ' ' '\n' | while read -r probe; do
    TEAMX_R0C2_PROBE=1 "$out/codex.test" -test.v -test.run="^TestMemberCandidate${probe}$" \
      > "$out/$group-${probe%%/*}-${probe##*/}.log" 2>&1 || echo "failed $group $probe"
  done
done
TEAMX_R0C2_PROBE=1 go test -tags=e2e ./builtin/agents/codex -count=3 -v \
  -run '^TestMemberCandidate(Queue|Offline)$'
TEAMX_R0C2_PROBE=1 go test -tags=e2e ./builtin/agents/codex -count=3 -v \
  -run '^TestMemberCandidateInput$/^thread$/^queue$/^add$'
TEAMX_R0C2_PROBE=1 go test -race -tags=e2e ./builtin/agents/codex -count=1 -v \
  -run '^TestMemberCandidateOffline$'
TEAMX_R0C2_PROBE=1 go test -race -tags=e2e ./builtin/agents/codex -count=1 -v \
  -run '^TestMemberCandidateReuse$/^reuse$'
go test ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture -count=1
go test -race -tags=e2e ./builtin/agents/codex ./internal/collaboration/workerlink/server ./cmd/teamx-worker ./internal/room \
  -run '^Test(PendingWorkRechecksIdentity|MemberTurnUsage|CancellationJoinsGroup|ExitedParentDoesNotSettleTools|ClosedSessionChecks|PauseAfterPageConfirmation|MemberToolAdmission|ReceiptRequiresExactNativeRecord|AttachAccountRead|AccessExpiry|RemoteCodexMemberGrant|RevokedWhileUploading|ExecuteCancellation|ExecuteLostResponse|PendingAfterReplacementAndRestart|ParallelCancellationAndRecovery|RecoverOnlyJoinedTurn|CodexFormalPage|InputReceiptRequiresFinalBodyProof|RoomConfirmationReopensSamePageProof)$' -count=1
```

<a id="r0c3"></a>

## R0c.3 · 路径选择与故障复验

2026-12-22，基于本地 main `922035cc` 和当日工作树。设备仍为 macOS arm64、Codex CLI 0.179.0、受管 `gpt-6.1-sol` / low。核对 [R0a](remote-codex-member-r0a.zh.md) 与 R0c.1 的版本和路径后，本次只复验授权、接收、续办、发布和结清。没有更换模型或日常服务。

**R0c.3 选择 R0a 两阶段执行和 Dynamic Tools 作为基线。** 单页时仍启动三个 App Server。只读接收后退出，独立读取原生历史，Server 确认后才以工作权限恢复原线程。新进程重查安装、登录和权限。保留两次原生账号读取以发现明确的登录与路由错误。现场可用性还取决于实际模型请求，每次业务操作仍由 TeamX 授权。R0c.2 未证明能安全省去接收回合或用同进程快速读取代替原路径。R0b 的 CLI 代理没有显示值得增加第二套入口的收益。

**R2 先限个人隔离部署中可以等待的文本任务。** 例如整理对话中给出的材料、拟稿和多轮修订。R0c.1 三组跨机首问发布中位 29.66 秒，范围 26.96–36.09 秒。追问中位 22.62 秒，范围 21.04–26.69 秒。原生工具回显追问中位 2.30 秒。账号检查与接收回合仍需等待，跨机业务往返合计中位仅 0.28 秒。现有样本不支持延迟承诺，暂缓日常短问答。R1 用正式装配复测，R2 再测网页提交到回复及结清。

### 授权变更发生在回调内

[WorkerLink 回归测试](../../internal/collaboration/workerlink/server/member_e2e_test.go)用真实临时授权日志、已领取操作和受控业务回调，在回调返回前同步撤权。修复前读页返回 HTTP 200、90 B，证明返回 HTTP 200、51 B。请求进入时校验通过，但返回时旧设备仍可收到正文或允许工作的确认。

[Proxy](../../internal/collaboration/workerlink/server/work.go) 现在在成员回复发出前重新检查设备、会话、授权有效期、存储状态和同步时效。复核后释放锁再写网络。撤权后两种请求、原事件重试及后续发言均返回 401 和空响应体，业务回调只执行一次。重新打开日志后仍是原操作待核对，容量为零。仅取消当轮时，已取消的输入确认不能放行工作，已经提交的发言回执仍可返回。四种场景各通过三次 race 检查。

改动只对成员 Job 生效，当前只有 e2e 构建允许该授权。没有改动协作 Worker 的响应逻辑。复核阻止的是回调期间已经失效的授权，不能收回已发出的内容。撤权后禁止原设备凭旧授权提交普通请求，缺少退出证据时保留未结清状态。

### 已确认输入后的失效、断网与显式续办

[适配器实测](../../builtin/agents/codex/member_disconnect_darwin_test.go)使用真实 Codex、私有线程和本地读页、确认、发言回调。每轮只在首次读页给出随机代号，续办提示不含答案。三轮均在 race 下完成。下表单位为秒，连接数为测试代理拒绝的 TCP 连接，包含后台连接。

| 轮次 | 只读接收 | 断网时账号读取 | 断网工作至取消返回 | 拒绝连接总数 / 恢复线程后 | 恢复网络后工作 | 读页 / 确认 / 本地发言 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1 | 5.635 | 3.152 | 0.582 | 11 / 4 | 7.270 | 1 / 1 / 1 |
| 2 | 5.589 | 5.572 | 0.663 | 11 / 4 | 8.536 | 1 / 1 / 1 |
| 3 | 4.983 | 3.092 | 0.600 | 11 / 4 | 8.821 | 1 / 1 / 1 |

1. **确认后切换至合成过期凭据。** 启动工作进程前返回 `ErrLogin`。结清并重开检查点，原线程、接收 Turn、调用和正文摘要仍在，`PendingWork=true`，没有发言。账号切换和替换运行时另由组件测试覆盖。
2. **恢复原登录，阻断测试子进程的代理。** 账号读取和原线程恢复都能成功。工作回合出现连接受阻后的错误事件，夹具发出取消，进程组退出。三轮均无用量更新、工具步骤或发言。此时 `Ready=true`、`PendingWork=false`，表示已经放行工作，不能据此判断工作成功、未执行或可安全重放。
3. **显式续办。** 夹具确认唯一发言入口未被调用，恢复代理后另起进程，从原生历史中按已保存的接收 Turn 核对原线程、调用与完整正文。用新的续办请求在原线程取得正确代号并调用一次本地 `send`。没有重新读页、重新确认或自动重放失败请求。

首次预跑让原生重试直到夹具整体 120 秒超时，工作阶段 101.81 秒，拒绝连接 40 次，未走到续办。最终夹具保留整体上限，单独限制断网操作为 30 秒，出现错误事件且恢复线程后已有连接被拒就主动取消。三轮均由取消结束。未测得原生重试自然结束的时间。未撤销真实模型账号，明确 401 由受控 RPC 验证。不能用代理中断推断真实远端撤权的返回方式。

### 真实 Room 与同机双进程复验

沿用 R0c.1 的 `boundary` 驱动。故障时刻按事件控制，时间从该轮提交起累计。4 次正式发布均核对正文、身份、游标、唯一性和原操作退出回执。

| 场景 | 正式发布，秒 | 结清，秒 | 结果 |
| --- | ---: | ---: | --- |
| 读页响应中断 | 21.856 | 23.536 | 首次读页游标未推进，原事件重传一次 |
| 关闭活动，发言响应中断 | 19.500 | 23.869 | 已落库消息只发布一次，重传取回原回执，活动事件为零 |
| 重启设备、重开 Room 和授权日志 | 17.361 | 19.202 | 原线程和代号均匹配 |
| 21 条消息的第一页 | — | 10.920 | 仅确认，无工作或发言 |
| 末页 | 32.253 | 34.373 | 取回第一页标识，发布一次 |
| 下轮交付前取消 | — | 已核对 | 无正文、证明和发言，保持未读，原操作收到失败退出回执 |

本轮双进程运行使用已加回复授权复核的构建。随后将取消时覆盖回执的范围收窄到页与证明，已提交发言保留原回执。该分支由最终版组件 race 覆盖，没有重跑双进程。设备侧恢复测试与正式发布分开统计，未用本地回显代替 Room 验收。

### 进入 R1 时仍需解决

- [成员 Job](../../internal/collaboration/workerlink/work.go) 当前要求有效页调用。正式协议须支持已确认输入的无新页续办，不能伪造页或重复消费。Server 已确认而设备未获回应时，先对账。已放行工作后应先核对实际副作用。
- [设备退出回执](../../cmd/teamx-worker/execute.go)与 [Server 待核对操作](../../internal/collaboration/workerlink/server/work.go)分属两端。撤权后只允许按原身份核对原操作的结清证据。新旧版本、设备重启、断网时取消传播、并发名额和关房仍需 R1 验收。
- 本次没有重跑跨机、全部性能样本、DSH 真实链路、浏览器或全仓回归。现有结果只支持进入隔离集成。普通成员入口尚未开放。

### R0c.3 复验命令

组件和定向 race 不调用真实模型。设备侧实测在 macOS 使用本机登录和已启用的手动回环 HTTPS 代理，只改变测试子进程的环境。真实 Room 复验按上文 R0c.1 的编译命令准备 `out`。

```sh
go test ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./internal/architecture -count=1
go test -tags=e2e ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker -count=1
go test -race -tags=e2e ./internal/collaboration/workerlink/server -run '^TestMemberReplyAuthorization$' -count=3
go test -race -tags=e2e ./builtin/agents/codex ./internal/collaboration/workerlink/server ./cmd/teamx-worker ./internal/room \
  -run '^Test(PendingWorkRechecksIdentity|MemberTurnUsage|CancellationJoinsGroup|ExitedParentDoesNotSettleTools|ClosedSessionChecks|PauseAfterPageConfirmation|MemberToolAdmission|ReceiptRequiresExactNativeRecord|AttachAccountRead|AccessExpiry|RemoteCodexMemberGrant|RevokedWhileUploading|ExecuteCancellation|ExecuteLostResponse|PendingAfterReplacementAndRestart|ParallelCancellationAndRecovery|RecoverOnlyJoinedTurn|CodexFormalPage|InputReceiptRequiresFinalBodyProof|RoomConfirmationReopensSamePageProof)$' -count=1
TEAMX_R0C3_PROBE=1 go test -race -tags=e2e ./builtin/agents/codex -run '^TestMemberConfirmedRecovery$' -count=3 -v
python3 scripts/remote-codex-member.py --suite boundary --server "$out/room.test" --worker "$out/worker.test"
```
