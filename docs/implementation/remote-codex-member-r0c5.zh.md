# R0c.5 · 组合路径的恢复、权限与 WorkerLink 对照

**组合路径值得继续验证，R1 暂缓。** 跨机追问从提交到正式发布的中位数由 16.83 秒降至 8.68 秒，降低 48.4%。已证明设备在保存回执后退出能补交结果。保存之前崩溃和真实账号撤销仍是未决项。

2026-12-22，基于本地 main `922035cc` 和当日工作树，沿用 [R0c.4](remote-codex-member-r0c4.zh.md) 的真实模型任务。隔离实验只改 e2e 夹具和测量驱动。未接入正式成员、默认后端或日常服务。

两种拓扑各测三组，共 36 轮全部答对，没有漏发或重发。每个任务格为三组中位数，单位秒，按**正式发布 / 结清**排列。

| Server | 路径 | 首问 | 追问 | 命令 | 三组追问发布时长 |
| --- | --- | ---: | ---: | ---: | --- |
| 跨机 | 原路径 | 17.59 / 19.23 | 16.83 / 18.71 | 19.79 / 21.95 | 16.27、16.83、16.94 |
| 跨机 | 组合 | 14.04 / 15.41 | 8.68 / 10.28 | 11.74 / 13.96 | 9.27、8.62、8.68 |
| 回环 | 原路径 | 17.49 / 19.62 | 16.56 / 18.72 | 22.56 / 24.22 | 17.83、16.56、16.06 |
| 回环 | 组合 | 14.46 / 16.81 | 9.55 / 11.45 | 12.76 / 14.72 | 9.55、12.10、9.36 |

组合路径在 18 个同组比较中均更快。两种拓扑合计，每条路径各完成 6 次实际命令，工具步骤均匹配。每页两次账号读取，App Server 从三个减为一个。样本少，不据此承诺稳定时延。

## 何时能继续原操作

[恢复实测](../../internal/room/remote_codex_baseline_test.go)使用同一条带随机代号的 Room 消息。每次中断后关闭 Codex 进程组，释放会话锁，重开 Room 存储、输入会话和原生线程。按原代际、调用与已保存页核对正文，使用原输入模块确认。Server 存储重读不再把页面注入模型。以下计数为同一操作的累计值。

| 中断点 | 向模型交付页数 | Server 已完成确认次数 | 已读游标 | 正式发言 |
| --- | ---: | ---: | ---: | ---: |
| 确认前取消 | 1 | 0 | 0 | 0 |
| Server 确认，设备丢失响应 | 1 | 1 | 1 | 0 |
| 收到确认后取消 | 1 | 2 | 1 | 0 |
| 原线程工作，发布成功后立即取消 | 1 | 3 | 1 | 1 |
| 再次请求执行，拒绝重放 | 1 | 3 | 1 | 1 |

三次确认都是对同一调用的幂等操作。最后两次重开均核对原发言身份、代号、序号和消息标识。发布后取消发生在模型私有收尾之前。此时即使用量或工具完成计数为零，也必须查 Room 的实际发布结果。

- [当时的实验适配器](../../builtin/agents/codex/page.go)（已于 [R0c.6](remote-codex-member-r0c6.zh.md) 并入正式实现）在注入前保存原调用和摘要。恢复限原末页，要求原线程、调用标识、单条 user 文本和完整正文一致，独立核对后仍需 Server 确认。无接收 Turn，不构造替代值。
- 放行工作前保存检查点。工作已放行时只允许只读核对，允许看到原消息后追加的工作记录，禁止由此再次发起工作。模拟断网时，第二次账号读取和线程恢复成功，随后连接受阻，取消后零发言。原生输入仍可核对，无法据此推断工作没有执行。
- 本次保留了原操作身份，在每次恢复前核对进程组退出。重开 Room 存储和重新启动 App Server 均已实测。未模拟整台设备掉电，未实现 WorkerLink 对未结清操作的自动续办。若设备仍有活动标记或缺少退出回执，保留原操作等待核对。

## 原生文件与权限

[原生探针](../../builtin/agents/codex/member_recovery_e2e_test.go)和[凭据探针](../../builtin/agents/codex/member_storage_e2e_test.go)使用临时会话，文件损坏由[普通测试](../../builtin/agents/codex/injection_test.go)覆盖。未读取日常对话正文。

| 实测 | 结果及限制 |
| --- | --- |
| 两版原生文件 | 0.178.0 和 0.179.0 都存下了调用和正文，文件头均含 `cli_version`。候选只接纳运行时与文件均为 0.179.0 的会话。0.178.0 用于负例，未验证版本间迁移 |
| 实际压缩 | 在 0.179.0 触发 `thread/compact/start`，原消息仍在，另有 `compacted`。接收和事后核对均拒绝，不能证明压缩后仍有完整上下文 |
| 合成损坏 | 版本不符、末行缺换行、损坏、重复调用、回滚、压缩和未知顶层记录均拒绝。整行被删除且剩余文件仍合法时，仅靠 JSONL 无法发现所有截断 |
| 同进程权限切换 | 依次绑定 receive、worker、receive，检查线程返回的权限、模型、工作目录和沙箱。显式选择相应权限执行写入，实测拒绝、成功、拒绝，三次均不能读取隔离登录文件。初次使用空线程得到 `thread/resume -32600`，按实际接收路径注入合成消息后通过 |
| 账号变化 | 确认后移除登录副本、换为另一账号的合成凭据、第二次绑定途中换为已过期样本，均阻止工作并保留原输入。401 和无登录由 RPC 夹具验证，未撤销真实模型服务账号 |
| TeamX 授权 | [Proxy 组件测试](../../internal/collaboration/workerlink/server/member_e2e_test.go)在交付或确认期间撤权、在确认或发布期间取消。撤权后拒绝原请求和重试，缺退出证明时保留未结清状态。已有发布回执在取消后保留 |

## WorkerLink 对照

macOS arm64 设备，Codex 0.179.0，`gpt-6.1-sol` / low。Server 分别运行在同机独立进程和 Linux amd64 独立临时目录。跨机只传入 Room 测试程序，经 SSH 转发回环 TLS，降权运行。模型调用和设备密钥留在 Mac。每组用同一随机代号，两个新会话分别完成记住代号、追问、执行一次 `printf 71` 并发布输出。每种拓扑均按原路径先、组合先、原路径先交替。先测跨机，再测回环。部分时段另有隔离故障探针、编译和 race 测试。两台 Server 的磁盘、网络和测试时段不同，结果只用于同一拓扑内的比较。

计时使用本轮首批 e2e 二进制。随后收紧了交付前取消时对上一页工作状态的保护，分开了事后核对和工作准入，增加了重开存储及强制退出测试。未对最后的工作树重新采集整组性能数据。

[逐轮数据](remote-codex-member-r0c5.csv)中 `answer_ms` 计至发言到达，`reply_ms` 计至 Room 正式发布，`settled_ms` 计至代理返回。另核对原操作 finish 和设备回执。预检不计时。各阶段用微秒，工作回合包含发言和收尾，阶段时长有重叠。上下行只统计 claim、page、proof、cli、finish 应用正文。用量按原生线程累计值变化计数，无法推算模型 HTTP 请求数。

每种拓扑的两条路径分别有 9 组完整的 claim、page、proof、cli、finish，无业务重试。定时样本关闭简要活动。成功 sync 应用往返中位数分别为跨机 40.12 毫秒、回环 0.46 毫秒，未计入关停时未获响应的等待请求。

跨机每条路径 9 轮，按全部轮次统计第二次账号读取中位数从 3.24 秒降至 1.63 毫秒。原接收回合中位 4.27 秒，注入中位 4.15 毫秒，首问注入中位仍需 1.71 秒。工作回合中位分别为 6.62、6.65 秒。追问输入用量中位从 31,662 降至 20,335 tokens，包括缓存部分。变化主要发生在工作开始之前。

另用每行约 2 KiB 的合成历史做三组内存扫描，每组跑三次。1、16、64 MiB 单次扫描中位数分别为 1.97、30.43、130.54 毫秒。64 MiB 每次累计分配约 75 MB，未测峰值和冷盘。正常路径要扫描两次，随历史增长需重新评估成本。这个测试没有让模型实际使用长历史。

## 断线、重启与结清

- [回环与跨机故障组](../../internal/room/remote_codex_member_test.go)各自运行一次组合路径。读页、确认、正式发布各断开一次成功响应。三次重试逐一比对原请求和回执，期间原操作独占名额，第二次派发被拒。两轮后重开 Room 与代理，重启设备，核对原线程继续回答。另发 21 条消息，第一页只确认，末页只发布一次。最后在交付前取消，游标未推进，原操作收到退出回执。
- [设备进程强制退出](../../cmd/teamx-worker/member_e2e_test.go)在同机真实 WorkerLink 上单测。原生进程组已退出，设备已保存本次成功回执，尚未发送 finish。[驱动](../../scripts/remote-codex-member.py)此时强制终止设备测试进程。服务端结束等待后原操作仍待核对，名额为零。重开代理、以原设备身份重连后，设备根据持久回执只补交 finish。日志中仅一个 claim、一次注入、一次正式发布，原操作结清后可用名额恢复为一。
- 这两组故障单列。强制退出发生在本地回执保存**之后**。若设备在保存之前消失，现有路径不会凭已读游标、原生文件或一条发言证明所有工具已经退出。仍需验证这种情况下如何安全结清。服务端撤销真实模型账号、版本迁移及压缩后的继续工作也未通过验收。

## 复验

以下命令会调用真实模型。断网测试要求 macOS 配有手动回环 HTTPS 代理。跨机按 [R0c.1](remote-codex-member-r0c.zh.md) 准备独立 Linux 低权限目录和 Room 测试程序，`REMOTE_ROOM` 指向该程序或降权入口。只在设备端使用登录副本。

```sh
d=$(mktemp -d)
go test -tags=e2e -c -o "$d/room.test" ./internal/room
go test -tags=e2e -c -o "$d/worker.test" ./cmd/teamx-worker
python3 scripts/remote-codex-member.py --suite paired --worker "$d/worker.test" \
  --ssh "$SSH_HOST" --server "$REMOTE_ROOM"
python3 scripts/remote-codex-member.py --suite paired --worker "$d/worker.test" \
  --server "$d/room.test"
TEAMX_R0C4_MODE=combined python3 scripts/remote-codex-member.py --suite boundary \
  --worker "$d/worker.test" --server "$d/room.test"
TEAMX_R0C4_MODE=combined python3 scripts/remote-codex-member.py --suite boundary \
  --worker "$d/worker.test" --ssh "$SSH_HOST" --server "$REMOTE_ROOM"
python3 scripts/remote-codex-member.py --suite crash --worker "$d/worker.test" \
  --server "$d/room.test"
TEAMX_R0C5_PROBE=1 go test -race -tags=e2e ./internal/room \
  -run '^TestRemoteCodexTrialRecovery$' -count=1 -v
TEAMX_R0C4_PROBE=1 TEAMX_R0C5_PROBE=1 go test -race -tags=e2e ./builtin/agents/codex \
  -run '^Test(InjectedRecord|MemberTrialOffline|MemberTrialPermissions|MemberTrialLoginChange|MemberTrialFormat|MemberTrialCompaction)$' -count=1 -v
TEAMX_CODEX_BINARY="$CODEX_0178" TEAMX_R0C5_PROBE=1 go test -race -tags=e2e \
  ./builtin/agents/codex -run '^TestMemberTrialFormat$' -count=1 -v
go test -tags=e2e ./builtin/agents/codex -run '^TestInjectedRecord$' \
  -bench '^BenchmarkInjectedHistory$' -benchtime=3x -count=3
```

Codex、WorkerLink、teamx-worker 的普通和 e2e 组件测试、架构测试及 Room、Codex、WorkerLink Server、设备端定向 race 通过。未跑全仓回归、浏览器或正式部署验收。强制退出和原生恢复另在 race 构建上复验。Linux 日常服务测试前后均为 active，主进程 PID 一致，临时目录已移除。
