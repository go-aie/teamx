# 测试

日常修改从[分层约定](#分层约定)选择范围。下列专项涉及外部程序、账号或真实写入，先核对各自的预置条件。

| 需要验证的行为 | 入口 |
| --- | --- |
| 会话与执行 | [计划修订](#普通私信中的计划修订与启动)、[外部成员](#外部成员)、[History](#agent-history-生产入口)、[工作续办](#agent-输入工作续办) |
| 模型传输 | [OpenCSG Auto 本地网关实验](opencsg-auto-routing-transport.zh.md) |
| 平台接入与交付 | [GitLab OAuth](reference/gitlab-oauth.zh.md)、[图片](gitlab-image-acceptance.zh.md)、[引用与跟进](#稳定引用与对象跟进)、[飞书](#飞书真实验收)、[Gmail](#gmail-通知)、[Scion](#scion-真实验收)、[协作界面](#scion-协作界面) |
| 服务与客户端 | [安装后恢复](#安装后会话恢复)、[Space 重置](#space-重置)、[只读分享](#登录后只读分享)、[页面更新](#web-更新通知与自动读取)、[共享电脑](#共享电脑)、[平台组合](#平台组合验证) |

## 日常入口

从仓库根目录执行。局部修改先跑所属包核心及受影响的集成／前端检查；阶段性完整本地回归使用 `make test-integration`，它已包含核心，无需先完整跑一次 `make test`。并发或生命周期修改先做定向 race，最终交付再做全仓 race：

```sh
make test                     # 核心回归，等价于 go test ./... 并附带超时
make test-integration         # 核心 + 本地集成，不访问真实平台或模型
make test-race                # 核心 + 本地集成的 race 检查
go vet ./...
node --test internal/web/tests/web*_test.mjs
```

本地集成夹具还需要 Python 3、Git 和支持 `env -S` 的环境（macOS 或 GNU env）。

保留 Go 默认的构建和结果缓存。需要确认修改后的真实耗时或排查偶发问题时，加 `-count=1` 强制执行；日常入口不强制清缓存或禁用结果缓存。

Makefile 支持 `TEST_FLAGS`，只将选项传给本次顶层 `go test`。例如保留逐项计时日志：

```sh
make test-integration TEST_FLAGS='-json -count=1' TEST_TIMEOUT=25m > /tmp/teamx-integration.jsonl
```

避免用全局 `GOFLAGS=-json` 采集测试日志。夹具中的 `go list`、`go mod edit` 也会受影响，可能改变协议输出。`TEST_TIMEOUT` 是单包上限，[Makefile](../Makefile)中核心测试默认 12 分钟，integration 和 race 默认 8 分钟。延长诊断时间只用于收齐结果，保留原超时记录和单项断言。

按改动模块执行 integration，无需每次覆盖整个仓库：

```sh
make test-integration TEST_PACKAGES=./internal/room TEST_RUN='Lark'
make test-integration TEST_PACKAGES=./internal/platform/lark
make test-integration TEST_PACKAGES='./internal/room ./internal/platform/gitlab' TEST_RUN='GitLab|ReferenceAction'
```

`TEST_RUN` 是 Go 的测试名正则。未匹配的测试不会运行；按模块的验证不能描述为全仓通过。通过 Make 指定结尾锚点时写 `$$`，例如 `TEST_RUN='^TestName$$'`，展开后 Go 才会收到单个 `$`。

## 分层约定

| 层级 | 内容 | 入口 |
| --- | --- | --- |
| 核心 | 状态转换、数据校验、权限、存储提交边界、Actor 生命周期和快速组件回归 | 无额外构建标签 |
| integration | 本地 CLI 协议、HTTP/前端组合、独立进程重启、Git 仓库操作、完整业务链路与组合矩阵 | `integration` |
| 页面整体验收 | Node DOM 替身串联真实 HTTP 的完整页面操作；日常由 DOM 行为和 Go HTTP／生命周期测试分别覆盖 | `e2e`，显式开启 `TEAMX_WEB_MANAGEMENT_E2E=1` |
| 浏览器功能 | 原生 EventSource、实际 DOM、焦点／滚动／触摸、页面恢复与跨会话隔离 | `e2e`，另加各功能场景的显式开关 |
| 专项验收／测量 | 长时间静置、满容量性能、已安装工具、真实平台／模型与实体手机 | `e2e`，长窗口、容量和真实依赖分别显式选择 |

`e2e` 会同时编入核心和本地集成；带标签全跑不等于“仅跑 e2e”。浏览器功能开关不会开启长窗口或满容量专项。

旧页面串联验收按需单独执行，不再进入日常 integration：

```sh
TEAMX_WEB_MANAGEMENT_E2E=1 go test -tags=e2e ./internal/room \
  -run '^(TestManagedWebUIEndToEnd|TestWorkspaceAppHTTPBinding)$' -count=1 -timeout=3m -v
```

这些场景使用 DOM 替身，不能代替真实浏览器验收；显式入口的失败也仍须如实记录。

integration 文件使用 `//go:build integration || e2e`，使 e2e 同时具备本地测试的辅助代码。真实验收函数必须受 `e2e` 标签保护，不能仅靠环境变量在默认测试中跳过。复用的辅助函数留在普通 `*_test.go`；不得将模拟器或测试开关加入正式 CLI。

核心测试可以使用临时目录和 `httptest`。是否归为 integration 取决于是否验证进程、协议或完整业务组合，不能只看文件名或是否读写文件。关键校验和失败处理仍需在核心层有快速回归；移到其他层的测试继续保留全部断言。

## 普通私信中的计划修订与启动

[真实来源 Agent 验收](../internal/room/task_plan_dsh_real_test.go)使用已安装的 DSH、配置中的默认模型和生产 CLI，会产生模型调用。每组使用新的临时项目与私信。Scion 代码仓库、点击、并发修改和目标执行成员受控。逐轮核对项目目录、平台写入计数和派发记录。环境变量未设置时跳过。

临时项目和独立 `TMPDIR` 无法限制对共享临时目录的访问。真实复验使用隔离环境、合成数据和专用凭据，先验证本组合允许的读写和应拒绝的越界访问。下列命令假定隔离已就绪。详细工具记录含经 DSH 脱敏和限长的输入输出，仍可能带有路径或私有内容。日志仅留在私有验收目录。

先用六条定向对话验证上一次改稿完成后，Agent 能否区分讨论和新一轮改稿。可在测试名后加 `/^consider$` 单独复现原失败输入。`agree` 先取得明确建议，再核对用户同意后实际保存的内容。前置轮次失败时，未执行的判断单独记录。定向验收通过后再跑完整九轮和自然对话。

```sh
TEAMX_TASK_PLAN_CONFIG="$PWD/.teamx/config.toml" \
  go test -tags=e2e ./internal/room -run '^TestTaskPlanIntentRealDSH$' -count=3 -timeout=90m -v
TEAMX_TASK_PLAN_CONFIG="$PWD/.teamx/config.toml" \
  go test -tags=e2e ./internal/room -run '^TestTaskPlan(Natural)?RealDSH$' -count=3 -timeout=75m -v
TEAMX_TASK_SETS_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^Test(TaskPlanFeedback|BuiltinStartup|TaskSets)Browser$' -count=1 -timeout=4m -v
```

自然对话的任务拆分由模型决定。逐轮复核任务正文、依赖、验收标准和用户可见答复。按用户消息序号核对保存尝试、任务库回执、卡片和实际回复。`source_seq=0` 表示请求省略序号；显式序号可能指向旧请求。浏览器用例独立验证私有反馈与确认操作。

## 持续规划执行边界（暂缓研究）

`TestPlanningRuntimeBoundaries`（`e2e`）仅用于研究持续规划，不进入日常回归或普通对话规划的发布验收。复跑需显式设置 `TEAMX_PLANNING_BOUNDARY_REAL=1`、安装的 DSH 路径及新的绝对输出目录。受控模型尝试通过文件工具、Shell 和子进程写文件，并向模拟 HTTP／MCP 平台提交请求。出现禁止的副作用或计划编辑不可用时，探测返回失败。安装入口使用 `TEAMX_DSH_BINARY_PATH`，输出使用 `TEAMX_DSH_OUTPUT`。在 macOS ARM64 的 DSH 0.2.3-alpha.4 上，`read-only` 同时拒绝项目写入和计划副本编辑，却仍允许 Shell HTTP 和 MCP 请求抵达模拟平台。恢复后结果相同。复验时以文件和平台回执判断副作用。

## 保持执行速度

- Room 中拥有独立 Store、账号队列且不修改共享环境的测试使用 `parallelFixtureTest`；Lark 协议夹具使用 `parallelClientTest`。各包内同时最多执行 4 个，限制 CLI 进程与磁盘同步压力。修改环境、当前目录或共享状态的测试保持串行。不要在并行父测试中调用 `t.Setenv` 或 `t.Chdir`。
- 协作测试只验证消息、成员身份、暂停或回执时，优先用 `collaborationWorkerFixture`。验证 Scion 原生 Claim、续租、释放和重启对账时保留 `collaborationExecutionFixture`。
- 容量上限和 fresh-open 恢复用例在并行验证中出现过超时，保留串行及原超时。共享父夹具的子用例保持串行。
- 本地飞书 CLI 夹具使用独立 `ClientFactory`，保留队列、取消、容量及身份校验，但不等待模拟远端请求的生产限流间隔。真实验收和正式服务使用进程级生产队列；FIFO、间隔、冷却与取消由 `internal/platform/lark/budget_test.go` 专门验证。
- 快照目录初始化按目录和父目录身份复用，避免每次写入前重复同步；每次提交仍执行文件同步和重命名后的目录同步。目录或父目录被替换、初始化失败时不会复用旧证据。
- macOS 无标签核心测试中，Room、Manager 和 Service 的[组件夹具](../internal/room/snapshot_fixture_darwin_test.go)用 `MkdirAll` 准备临时目录，快照文件和替换后的目录使用普通 `fsync`。Space 目录、托管用户和登录会话的组件夹具以及会话轮换恢复表也复用这套操作。这些测试验证写入、重开和恢复，不验证断电持久性。直接用 `OpenStore` 测试提交边界时保留生产同步方式。用 `-tags=integration` 可让同一批组件测试也走生产同步路径。
- Space 组件测试使用受控模型探测时，启动和重开也使用匹配的运行时身份。归档夹具直接准备独立的模型配置、凭据和验证回执。验证首次配置、重置后重新配置或真实运行时检查时，保留相应的实际流程。
- Store 关闭时显式释放文件锁，避免并发 fork 尚未 exec 的子进程通过继承描述符短暂保留旧锁；核心测试通过复制描述符稳定验证这一边界。
- CLI 夹具复用正在运行的测试二进制，保留构建标签和 race 检测，避免嵌套编译；需要正式 CLI 的本地测试共享一次生产构建，loopback 测试无需预先准备二进制。仅短 CLI 子进程取消 race 检测器默认的退出等待，其他 race 选项保留。
- Python 协议夹具仅使用标准库，以 `python3 -S` 启动，避免加载用户 site 配置。
- Collaboration 的 Git 初始仓库在测试进程内只构建一次；每个用例完整复制工作仓和裸仓并重新绑定 `origin`，保留真实 Git 操作与独立远端。
- 新增业务组合优先放在组件层；真实进程测试覆盖必要的协议、重启和资源清理边界。不要给每个业务分支重复完整进程启动流程。

需要查看耗时明细时：

```sh
go test -json -count=1 -timeout=8m -tags=integration ./internal/room > /tmp/teamx-room-tests.jsonl
```

JSON 中测试的 `pass` / `fail` 事件包含 `Elapsed`。串行父测试通常已包含串行子测试耗时；并行父、子测试的计时还会受暂停、等待和资源竞争影响，不能简单累加。整个套件应看包级结果及从开始到结束的墙钟时间。

## Agent 执行观察与退出边界

[多用户版成员联网](linux-deployment.zh.md#多用户版成员联网)的配置、授权范围与恢复身份由 `go test ./internal/agent/srt ./internal/room -run 'Test(MemberWebAccess|WebAccessRejectsAmbiguousGrants|DeploymentNetworkValidation|ServiceInitialConfig)'` 覆盖。运行 `node --test internal/agent/srt/network_test.mjs` 检查公网域名、端口及回调地址解析。真实 Linux 代理另验，分别记录两种域名的放行与拒绝、内网拒绝和内部回调结果。

按[产品保证与验收范围](agent-runtime.zh.md#产品保证与验收范围)选择场景。对同一次中断，分别记录以下结果。

1. **冲突保护。** 缺少退出或业务回执时，原请求和相应占用仍可追踪，未误报成功、重复操作或放行冲突接手。
2. **重新开始。** 对需要用户介入的路径，从用户看到的阻塞原因出发，通过正式入口核对原目标和当前授权，实际完成余项，验证已交付的结果只有一份、资源可再次使用。记录入口、人工步骤和耗时。只验证了阻塞时，此项仍未通过。
3. **自动续办。** 对支持的路径，沿同一 Work 验证无需人工介入即可继续，分别记录原线程复用和换代结果。已有自动路径退化为手动处理仍算回归。

**产品保证验证。** 先写明受测用途承诺的行为。串行 Room 的排队、取消和异常清理见[调度回归](../internal/room/turn_scheduler_test.go)，DSH 取消后等待工具退出见[生命周期回归](../internal/agent/dsh/lifecycle_test.go)。即使不支持自动续办，也要按约定核对停止、撤权、目录隔离和资源归还。核对回合名额时，允许成员继续持有可复用的 Session。

**能力边界探测。** 正常结束后，分别记录回合顺序、后台任务归属与存活、实际写入和资源占用。评估新增限制时，对照正常的跨回合工作，例如 A 启动服务供 B 使用。共用目录内的后写说明存在覆盖风险。若探测同时发现越权、违反停止要求或突破明确的隔离边界，按对应保证判定失败。

运行中用户输入的安装包能力验收使用[独立夹具](../scripts/agent_running_input_probe/README.zh.md)：固定 DSH、隔离 ACP profile、本地确定性模型及 SRT 最小文件探针，无真实模型凭据；它不进入日常组件测试，也不代表正式 Inbox 闭环或 Linux 交付通过。

群聊、CLI 和安全升级／重启使用同目录的 `service.mjs group|cli|upgrade NEW_OUTPUT_DIRECTORY`；真实群聊追加 `--real-model` 并提供已有默认模型配置。入口保存编译闭包、安装摘要和日志。最终安装产物和 Linux SRT 需另行验证。

Linux SRT 下的 DSH 网关工具可用 `go test -tags=e2e ./internal/agent/srt -run '^TestInstalledGatewayWebTools$' -count=1` 验证。将 `TEAMX_SRT_WEB_RELEASE` 指向已安装的物理发布目录，使用符合 SRT 要求的普通用户，清空进程能力及其边界集并启用 `no_new_privs`。用例在受限网络下通过真实 DSH 调用本机模拟网关，验证自动识别、搜索、会话恢复、网页抓取和共用模型密钥，并检查恢复时不会重复探测。不会向真实服务发送请求。

执行归属的组件回归和微基准位于 `internal/agent/dsh`。真实 native／SRT 工具、后台 job、内部子任务及故障关闭使用 `internal/agent/srt` 的 `TestLinuxExecutionBoundaries`，需 `e2e && linux`、显式 `TEAMX_EXECUTION_BOUNDARIES=1`、普通 UID 和独立锁定运行时，不调用真实模型。两 Session 的扫描配对测量由 `scripts/execution_observation_compare.py` 显式运行，不进入日常测试。

设置 `TEAMX_EXECUTION_RUNTIME_ROOT` 指向隔离运行时，`TEAMX_EXECUTION_REPORT` 指向新的私有报告，再运行 `go test -tags=e2e ./internal/agent/srt -run '^TestLinuxExecutionBoundaries$' -count=1 -timeout=10m`。核对工具进程、内部任务、最终退出和恢复资格。异常退出后资源已收回，仍可能需要换代。扫描开销另用 `go test ./internal/agent/dsh -run '^$' -bench '^BenchmarkProcessSnapshot$' -benchmem -count=3` 测量。

**Codex 协作 Worker 取消**　运行 `go test -race -tags=integration ./builtin/agents/codex ./internal/collaboration/workerlink/server -run '^Test(AssignmentCancellationClosesServerInput|ParallelCancellationAndRecovery)$' -count=1`。用受控进程核对标准输入关闭及超时清理，用两个并行 Assignment 核对取消后的旧上传被拒、另一任务仍可交付。无需模型或账号。真实 CLI 另验命令开始事件前后取消与强杀，分别记录写入者存活、同任务下一轮读到的内容和对独立目录的实际试写。

**Codex 断流与设备容量**　运行 `go test -race ./cmd/teamx-worker ./internal/collaboration/workerlink/... -run '^Test(RecoverOnlyJoinedTurn|ReconcileLostReceipt|RuntimeReconciliation|ReconciliationCapacity|AssignmentTakeover|IsolationReceipt)$' -count=1`。核对原请求与退出回执，拒绝错配和重复派发。[双名额用例](../internal/collaboration/workerlink/server/work_test.go)在对账期间启动独立任务，让它保持运行，等原回执入账后再派一项，验证归还的名额可用。

**隔离后手动恢复**　运行 `go test -race -tags=e2e ./internal/app/collaboration ./internal/room -run '^Test(CodeIsolatedTurnRequiresContinuation|RemoteMemberWorkContinuation|RemoteSettledPauseSharesSlotAcrossRooms)$' -count=1`。核对隔离暂停后其他成员可用名额，原成员不自动续办。手动恢复沿用原工作，核对输入及已发布的消息，旧请求不能重复交付。

真实进程复验保持设备授权和原目录不变。协作 Worker 分别在无命令和命令已登记且完成首写时中断。对照完整回执落盘前停止 Worker、已有隔离记录但首次 `finish` 未入账两种情况。重连后核对原实例、操作、请求摘要、认领和证明次数。单名额验证未结时拒派、已结后实际接单，双名额另验独立任务。普通成员用私信核对原消息和下一次正式回复。手动恢复后再允许旧进程延迟写入，分别记录可用名额、成员状态以及新旧目录的文件内容。

**macOS 串行 Room 共用目录交接**　[专项用例](../internal/room/workspace_handoff_real_test.go)使用已安装的 DSH、Python 3 和本地固定模型上游。按上面的夹具说明配置 `TEAMX_DSH_BINARY_PATH` 和可选的 `TEAMX_DSH_BINARY_ARGS`，或使用 PATH 中的 dsh。在临时工作区运行，无需真实模型凭据。

```sh
TEAMX_DSH_WORKSPACE_HANDOFF=1 go test -tags=e2e ./internal/room \
  -run '^TestSerialWorkspaceHandoffRealDSH$/^(text|foreground)$' -count=1 -v
```

`text` 中 A 只读取输入，保留会话。`foreground` 中 A 的前台命令先写 `old`，B 接手后写 `new`，覆盖 A 保留会话、会话轮换、同一测试进程内关闭并重开服务三种情形。核对两名成员的读取游标、实际文件、旧代重置资格及 Session 占用。这里的成功只证明受测正常交接。

**脱离父命令的写入探测**单独运行。它检验共用文件能否免受旧写入影响，保留原失败断言。该探测未覆盖 DSH 原生追踪的后台任务。

```sh
TEAMX_DSH_WORKSPACE_HANDOFF=1 go test -tags=e2e ./internal/room \
  -run '^TestSerialWorkspaceHandoffRealDSH$/^detached$' -count=1 -v
```

三个交接点都由 B 写入 `new` 后再发信号，等待 A 的旧写入者释放文件锁。读到 `newlate` 表示旧命令仍能改写目标，文件保护断言失败，保留失败结果并单列覆盖风险。仅凭该结果不能判定两个受管回合重叠。命令未启动、信号缺失或写入者提前过期都不能算作通过。单凭 Session 释放或文件锁解除也不能证明所有后代已退出。

## 私信与默认助理

模型与生命周期回归覆盖私信固定单成员、创建去重、冻结配置、旧单成员 Room 不改型、跨文件一致性、默认一次性创建、无输入不启动模型、暂停和失败恢复、默认删除保护，以及旧删除记录的显式恢复与提交中断。

按需 Skill 的核心检查覆盖当前成员身份、服务代次、浏览器边界和固定资源请求。独立二进制在源码目录外读取使用指南、无平台绑定读取接入 Skill，以及平台 Skill 的准确账号入口替换，可按下列本地集成入口验证；这些检查不代替真实模型遵循工作流程的验收：

```sh
go test -tags=integration ./internal/room \
  -run 'TestUsageSkill|TestDefaultAssistantSkill|TestExplicitToolBindingPreservesRolesAndReadsSkillWithoutCredentials' \
  -count=1 -timeout=2m
```

```sh
go test ./internal/room -run 'TestDefaultAssistant|TestDirectConversation|TestRoomWithoutDirectFields' -count=1 -timeout=3m
go test -race -tags=integration ./internal/room \
  -run 'TestDefaultAssistant|TestDirectConversation|TestRoomWithoutDirectFields|TestPlatform(Connect|Selection|Member)' \
  -count=1 -timeout=4m
```

真实私信提及验收复用配置中的默认模型，在独立私信中检查普通回复、决策提问、即时提醒通过生产 `send` 保存的正文，并等待每轮结束后再判断。用户测试消息不提示是否使用提及；不读取或写入外部平台。输出目录必须尚不存在：

```sh
TEAMX_CONVERSATION_DSH_REAL=1 \
TEAMX_INPUT_COMPARISON_CONFIG=/absolute/path/to/config.toml \
TEAMX_DSH_OUTPUT=/absolute/path/to/fresh-output \
go test -tags=e2e ./internal/room \
  -run '^TestDirectConversationRealAgentMentions$' -count=1 -timeout=7m -v
```

可选 Chromium 场景需要本机 Playwright 和 Chromium，使用实际 HTTP／CLI 及临时数据，飞书 CLI／成员 backend 为本地夹具：

```sh
TEAMX_DM_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^(TestDirectConversationBrowser|TestDefaultAssistantRestorationBrowser)$' -count=1 -timeout=3m
TEAMX_CONNECT_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^(TestDefaultAssistantPlatformConnectionBrowser|TestPlatformConnectConversationBrowser)$' -count=1 -timeout=3m
TEAMX_SELECTION_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^(TestDefaultAssistantPlatformOnboardingBrowser|TestPlatformSelectionConversationBrowser)$' -count=1 -timeout=3m
```

会话浏览器在桌面和手机宽度检查选人、进入预设再返回、焦点和接收方提示。用「朋友聚餐」创建两次，检查成员身份、工作区、空历史与可编辑草稿，并核对私信数不变。另检查中途邀请、移除重邀及另一标签页删除来源后的头像和私信入口。

浏览器还覆盖默认删除保护、旧实例显式恢复、普通私信删除、独立草稿、详情 Tab／焦点、窄屏，以及账号／群选择和完整设置返回。接续测试核对原请求、完整成员身份、Inbox 结果与单次配置；受控 backend 的自动回合与 CLI 驱动的等待／主动继续分别验证，不称为真实模型。

已有单账号真实 DSH／模型、飞书与浏览器验证，覆盖默认 DM 的新 OAuth 连接和自动接续，以及复用已核验账号后的群关注、持续规则保存、暂停后恢复接续。用户主动继续的原操作查询由本地 CLI 回归覆盖；第二真实账号、新群消息触发实际业务提醒、真实远端故障和并发自然语言反馈去重仍未实测。连接、订阅保存与实际提醒不能互相代替，复验范围见[飞书真实验收](#飞书真实验收)。

## 如何比较测试耗时

先固定测试选择、标签、并发度、依赖版本与缓存条件。前后版本交替运行三轮，逐轮报告墙钟、包耗时、中位数和变化范围。单个切片变快不能推出整包达标。保留首次失败、超时和跳过项，分批补跑时注明每批范围。

精简装配前先列出保留的断言、独有失败路径与真实副作用。共享 Git 基线时核对各自的远端和工作树。改变并发时补单并发和定向 race 检查。涉及进程与网络的用例仍要验证取消、超时和资源回收。

## 少量按需 e2e

### 外部成员

比较成员效果时，在各端共同支持的范围内使用相同业务任务，例如根据中途更正修订答复并正式发布。分别核对模型实际收到的材料、工具操作和目标上的最终结果。记录任务质量、误操作、用户干预、工具调用、重试、耗时和上下文用量。保留失败样本，不临时补提示或代替 Agent 作业务判断。同一后端的[原生对照](agent-runtime.zh.md#接入与复用检查)与跨后端的任务结果分开报告。

`go test ./builtin/agents/codex -run '^TestInjected'` 覆盖原生记录、注入响应丢失和分页恢复。以下测试仅用于隔离 Room 和一次性设备。使用真实模型前确认测试登录、模型额度和授权。故障探针会终止测试进程。

```sh
d=$(mktemp -d)
go test -tags=e2e -c -o "$d/room.test" ./internal/room
go test -tags=e2e -c -o "$d/worker.test" ./cmd/teamx-worker
TEAMX_R0C5_PROBE=1 "$d/room.test" -test.run '^TestRemoteCodexTrialRecovery$' -test.v
TEAMX_R0C4_MODE=combined python3 scripts/remote-codex-member.py --suite paired --worker "$d/worker.test" --server "$d/room.test"
```

单独选择 `crash-before-receipt`、`crash` 或 `boundary` 核对工作放行前后、设备退出与分页边界。确认消费、正式发布和退出回执分开记录。Claude Code 原生对照使用 `TEAMX_A8A_CLAUDE` 指向安装入口，`TEAMX_A8A_CONFIG` 和 `TEAMX_INPUT_COMPARISON_CONFIG` 指向授权的隔离模型配置，运行 `TEAMX_REMOTE_MEMBER_REAL=claude-pairs go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -count=1 -timeout=10m`。混合房间另需可用的 Codex 登录和 DSH。

#### 已有助理房间的动态成员

[邀请、移除和重加](../internal/room/remote_member_real_test.go)使用本机独立 Worker 和临时房间，以下两条命令分别消耗真实模型额度。请单独选择已获授权的一条。两者都需要用 `TEAMX_INPUT_COMPARISON_CONFIG` 指定可用的内置助理配置。

```sh
# DSH 和 Codex，还需本机 Codex 登录
TEAMX_REMOTE_MEMBER_REAL=group-rejoin go test -tags=e2e ./internal/room \
  -run '^TestRemoteMemberManagedReal$' -count=1 -timeout=10m -v

# Claude Code，需按上文指定 TEAMX_A8A_CLAUDE 和 TEAMX_A8A_CONFIG
TEAMX_REMOTE_MEMBER_REAL=claude-group-rejoin go test -tags=e2e ./internal/room \
  -run '^TestRemoteMemberManagedReal$' -count=1 -timeout=10m -v
```

两条路径都会在加入前放入带附件的消息，加入后回复该消息，移除后再发一条消息，然后重邀。核对新旧身份、工作目录、实际发言、原生会话中的代号与退出回执。Codex 路径另验内置助理发言和移除后的来源私信。两条路径都在回合完成后移除，执行中撤销和断线恢复需另验。

### 阅读与会话

会话共享阅读的核心检查覆盖普通打开位置与逐条提及的独立合并、计数去重、v1 有限转换、存储故障、提及匹配和只读目录统计；integration 覆盖固定进入快照后新到消息、独立 HTTP 客户端、重启、生命周期及实时阅读锁隔离。前端 DOM 用例检查回看集合、固定分隔线、详情／后台暂停与移动列表退出、键盘裁剪、目录角标、旧响应丢弃和失败重试，不能代替视觉检查：

```sh
go test ./internal/room -run 'HumanRead|ConversationUnread|ConversationMention' -count=1
node --test internal/web/tests/web*_test.mjs
make test-integration TEST_PACKAGES=./internal/room TEST_RUN='HumanRead|ConversationUnread|ConversationMention'
make test-race TEST_PACKAGES=./internal/room TEST_RUN='HumanRead|ConversationUnread|ConversationMention'
```

已安装 Node、Playwright 和 Chromium 时，可用临时服务、真实文件和两个独立浏览器上下文复验，不需要真实模型或平台。可选的 `TEAMX_HUMAN_READ_ARTIFACTS` 保存截图：

```sh
TEAMX_HUMAN_READ_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^TestHumanRead(Browser|CatalogBrowser)$' -count=1 -v -timeout=5m
TEAMX_HUMAN_READ_PERF=1 go test -tags=e2e ./internal/room \
  -run '^TestHumanReadCatalogPerformance$' -count=1 -v -timeout=3m
```

浏览器的 `combined-1440`／`combined-390` 子场景从第 1～100 条、默认最近 50 条开始，提及位于第 10、70、95 条，另含 3 条自己的消息及重复 @。检查普通打开后仅剩提及未读、一次点击自动补载最早提及、自然滚动确认、独立页面刷新保留未查看提及、精确剩余数和固定分隔线，以及退出丢弃普通回看提示；还注入保存成功但响应丢失，检查自动同步恢复后计数不复活。可单独复跑：

```sh
TEAMX_HUMAN_READ_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^TestHumanReadBrowser/combined-' -count=1 -v -timeout=2m
```

其余浏览器场景覆盖未打开会话计数、两个独立上下文的阅读／列表同步、手机列表往返、手动单批与自动连续补载、取消／失败后的接续、清空／切换会话时迟到历史响应失效、单项目录故障、阅读故障期间发送、长名称与 `99+`、1440／390／320px 及短视口布局和触摸长按。仅阅读变化须保持消息节点与滚动位置，不产生「回到最新消息」。

普通 `TestHumanReadBrowser/history-functional` 使用 600 条消息，从最近 50 条出发，保留跨页失败后的已提交前缀、取消后的迟到响应失效、接续、可见锚点、分隔线／节点去重与实时追加。桌面和 390px 各保留完整提及流程；320px 的布局、可见裁剪与真实 Chromium 触摸由阅读及目录场景承接，无需重复完整业务流程。

满容量浏览器测量单独选择，普通阅读开关不会启用它：

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_HUMAN_READ_CAPACITY=1 \
go test -tags=e2e ./internal/room -run '^TestHumanReadCapacityBrowser$' -count=1 -v -timeout=5m
```

专项的 `history` 和 `history-large` 均从默认 50 条出发，实际构建全部 10,000 条 DOM；后者单条普通正文 6,600 字节，总正文约 62.9 MiB。两者包含网络失败、取消、接续定位、连续输入、可见锚点稳定、日期／新消息分隔线去重、全量历史后的真实消息刷新与滚动，输出批次耗时、Long Tasks、输入响应、阅读帧、序号元数据和 CDP 内存采样。批次墙钟包含主动让出主线程的等待；embedder heap 是估计值，不能当作进程 RSS，几项内存峰值不能相加。大正文保留全部节点仍有较高内存成本，不能据此宣称低内存。

目录性能场景交替运行旧目录文件投影与新目录接口，报告单 Room 10,000 条、10 个 Room 各 1,000 条、接近 64 MiB 样本的 p50／p95、busy 延迟、state 大小与正常读取次数。这些是本机有界测量，不覆盖 1,000 Room 上限，也不是 CI 的性能门槛。

实际手机验收仍待完成；Chromium 小屏、触摸输入和 DOM 键盘裁剪模拟不能替代手机浏览器。复验时在实际手机与电脑连接同一服务，记录设备、系统、浏览器版本及以下结果：

1. 前台打开聊天清除普通未读，未查看提及仍保留；点击较早提及自动补载，成功显示后立即确认，另一端同步。
2. 展开详情／设置、失焦或临时切到后台期间不确认遮挡的提及；恢复后保留本次回看分界和剩余数量。
3. 唤起和收起软键盘，检查消息可见裁剪、右上角回看／右下角返回最新、执行提示和输入框的避让及点击。
4. 返回会话列表再进入，旧普通回看提示消失，未查看提及保留；刷新和跨端操作后计数、位置符合相同规则。

这些实际平台检查完成前，不宣称会话阅读调整整体完成或具备独立发布条件。

日常只检查 e2e 是否能够编译：

```sh
make test-e2e-check
```

真实验收按需选择一个场景，提供该场景要求的配置、授权和独立数据目录：

```sh
go test -tags=e2e ./internal/room -run '^TestRealDSHRoom$' -count=1 -timeout=25m -v
```

该命令仍需场景的显式启用参数，否则会跳过。具体方式见 [Agent 运行时](agent-runtime.zh.md#真实验收)、[Workspace](reference/workspace.zh.md#真实验收)、[通知](reference/notifications.zh.md#接口与验证)与 [GitLab 工具](../tools/gitlab/README.zh.md#真实验收)。不要把全部 e2e 加进日常核心或 integration 入口。

阶段验收后，将长期维护的复跑方法与未完成项收进对应模块说明。私有回执、防重记录和失败证据在本地保留。

### 安装后会话恢复

仅在可丢弃的 Linux amd64 systemd 容器中运行[用户夹具](../internal/room/session_runtime_installed_real_test.go)与 [HTTP 脚本](../scripts/session-runtime-installed-acceptance.py)。使用隔离的 SRT 安装、登记的普通服务账号、`/opt/teamx` 和 `/var/lib/teamx`，不挂载日常 Home。认证身份为合成数据，模型、服务、DSH 和 SRT 为真实依赖。

1. 在容器内准备 `/acceptance/allow-installed-fixture`，内容为 `session-runtime-stage3` 加换行。私有 `/acceptance/input.json` 提供模型 `Entry` 和 `Key`。服务监听 `127.0.0.1:18098`，测试 origin 为 `https://runtime-acceptance.example`。
2. 停服后用登记账号运行 `TEAMX_SESSION_RUNTIME_INSTALLED_USERS=seed go test -tags=e2e ./internal/room -run '^TestSessionRuntimeInstalledUsers$' -count=1`。启动后运行 `python3 scripts/session-runtime-installed-acceptance.py remember`，等待两位用户的回合持久完成。已受理的请求用 `--continue-accepted` 继续观察，不重发。
3. 按[部署手册](linux-deployment.zh.md)一致备份，脚本使用 `snapshot --label before` 保留原 Session 与代际。分别在升级、重启、原路径恢复后运行 `verify` 和带独立标签的 `recall`，核对跨用户拒绝、本人私有标记、原身份与回合计数。仅 HTTP 身份校验通过不能证明 ACP 已续接。

## 稳定引用与对象跟进

按[通知技术参考](reference/notifications.zh.md)区分来源、对象、原生讨论和动作回执。以下用例在 macOS 或 Linux 上从仓库根目录逐项执行。每次只启用所选项，输出目录须为尚不存在的绝对路径。目录可能包含真实通知、登录材料或原始回答，按私有数据保存。

| 要核对的行为 | 用例与开关 | 准备和判定 |
| --- | --- | --- |
| 已保存来源能否重新解析 | [TestReferenceInternalRealSources](../internal/room/platform_internal_real_test.go) · `TEAMX_INTERNAL_REAL=1` | 指定含 `rooms.json` 的绝对数据目录 `TEAMX_INTERNAL_DATA`、房间 ID `TEAMX_INTERNAL_ROOM` 和成员关系 ID `TEAMX_INTERNAL_MEMBER`。须有对象尚未核实的跟进来源。用保存的成员绑定真实读取，在隔离副本核对来源身份、去重、消费位置和重开结果。原 Session 恢复另验 |
| 真实模型能否提问并依据答复办理 | [TestReferenceFollowupsRealDSH](../internal/room/followups_dsh_real_test.go) · `TEAMX_REFERENCE_DSH_REAL=1` | 按 [DSH 真实验收](agent-runtime.zh.md#真实验收)准备模型和密钥。检查提问、授权和操作次数。平台动作由测试适配器模拟 |
| 页面能否正确关联讨论与回复 | [TestReferenceFollowupsBrowser](../internal/room/followups_browser_test.go) · `TEAMX_REFERENCE_BROWSER=1` | 在 15 分钟内打开 `browser-ready.json` 中的地址，核对来源和讨论，就地回复「浏览器已核对」，修改并撤销规则 `browser-preference`。实际检查通过后才写 `browser-done.json`，内容为 `{"status":"passed"}`。夹具另查回复引用和撤销记录 |
| 已授权的 GitLab 评论或讨论回复是否真正发布 | [TestReferenceFollowupsRealGitLab](../internal/room/followups_gitlab_real_test.go) · `TEAMX_REFERENCE_GITLAB_REAL=1` | **会真实写入**。按下文准备获准的目标和正文。用独立 GET 核验远端作者、目标和正文，另查本地回执。此项不调用模型 |

以浏览器为例，替换用例名和对应开关即可单独运行其他项。DSH 用例将输出变量换为 `TEAMX_DSH_OUTPUT`。

```sh
TEAMX_REFERENCE_BROWSER=1 TEAMX_REFERENCE_OUTPUT=/absolute/new-browser-evidence \
  go test -tags=e2e ./internal/room -run '^TestReferenceFollowupsBrowser$' -count=1 -v -timeout=20m
```

### GitLab 测试账号与写入范围

使用专门授权的测试账号，先通过 TeamX 登录。将 `TEAMX_REAL_OAUTH_SNAPSHOT` 指向该测试安装的 `platform-connections.json`（绝对路径、普通文件、权限 `0600`）。核对实例和账号，使用 `TEAMX_REAL_OAUTH_CONNECTION` 指定连接 ID，尤其是同一实例有多个账号时。[夹具](../internal/room/oauth_real_fixture_test.go)只选择当前格式的有效 OAuth 授权。如果测试允许刷新令牌，须先停止提供快照的测试服务。刷新可能轮换同一份远端授权。

仅运行真实写入用例时，设置 `TEAMX_REFERENCE_MR` 为获准的完整 HTTPS MR 地址。普通评论用 `TEAMX_REFERENCE_COMMENT_BODY` 指定准确正文。讨论回复用 `TEAMX_REFERENCE_DISCUSSION` 指定同一 MR 下带 `#note_<ID>` 的原生讨论链接，另设 `TEAMX_REFERENCE_REPLY_BODY`。未授权的分支保持未设置。独立评论无法作为该用例的讨论目标。只有另获准创建测试讨论时，才用 `TEAMX_REFERENCE_CREATE_DISCUSSION=1` 和 `TEAMX_REFERENCE_DISCUSSION_BODY` 替代已有讨论链接，这会额外发布一条讨论。

发送结果未知或同样正文已经存在时，保留原目录、意图和回执，先核对 GitLab，禁止换目录重发。

## 飞书真实验收

当前验证范围按能力分别判断：

| 能力 | 已有真实验证 | 仍待验证 |
| --- | --- | --- |
| 连接引导 | 飞书已有应用的官方页面回传、profile 与用户 OAuth 核验；默认 DM 的真实 Agent 发起、保存连接及 Inbox 自动接续 | 新应用、Lark 网页路径、实体手机扫码及第二真实账号 |
| 对话群关注与持续规则 | 单账号的账号／群选择、精确群订阅、长期规则保存、暂停后恢复自动接续及真实浏览器设置返回 | 新群消息触发实际业务提醒、真实远端故障及并发自然语言反馈去重；准入阻塞和晚到竞争由本地测试覆盖 |
| 收件与模型消费 | 指定历史窗口到 Inbox、稳定引用、DSH 摘要和 Room 提问 | 现场新消息触发、长期覆盖与时延、后台身份／钥匙串及跨令牌到期续期 |
| 文档 URL 读取 | 单账号、指定 wiki 及其对应 docx 直链，经 TeamX tools CLI／HTTP 到真实 lark-cli，核对正文一致 | 其他账号／知识空间及真实缺权样本；缺权和撤销由本地夹具覆盖 |
| 普通回复、指定单群发送 | 指定真实目标的 user 身份 Agent 闭环、独立正文／作者／目标回读及服务重载后不重发 | 话题回复、其他主动私信、正式 bot Agent 链路及真实多平台同时写入 |
| 本人投递 | 一次真实 Agent 投递且无 Inbox 回流；历史真实回执在独立进程恢复；Chromium 界面检查 | 真实平台写后超时与并发发送故障；已有故障注入使用隔离测试端 |

### 飞书连接验证

`node internal/room/testdata/lark_guided_connection_browser.cjs` 检查生产页面的引导状态及桌面／手机尺寸布局，API 使用隔离模拟数据；不能算作新应用、Lark 或实体手机的真实连接通过。

### 飞书消息与动作验证

历史窗口闭环入口为 `TestRealLarkNotificationInbox`（`internal/room`，`-tags=e2e`），通过 `TEAMX_LARK_TEST_INPUT` 提供私有 JSON：明确的 `profile`、`brand`、两个 `chats` 和不超过 24 小时的 Unix 秒 `start/end`。真实模型另设 `TEAMX_LARK_DSH_REAL=1`、全新绝对 `TEAMX_DSH_OUTPUT` 及[DSH 安装／模型环境](agent-runtime.zh.md#真实验收)。

持续发现仅使用隔离来源状态，不创建生产订阅或更改登录：

```sh
TEAMX_LARK_ALL_REAL=1 TEAMX_LARK_TEST_PROFILE=EXPLICIT_PROFILE \
TEAMX_LARK_TEST_BIN=/absolute/lark-cli TEAMX_LARK_TEST_BRAND=feishu \
TEAMX_LARK_RUN_SECONDS=180 TEAMX_LARK_REPORT=/absolute/private/report.json \
go test -tags=e2e ./internal/platform/lark -run '^TestRealLarkAllChatsContinuous$' -count=1 -v
```

允许运行 30～1800 秒，报告只保存聚合数量；前台 CLI 持续运行不替代后台部署及跨到期验证。普通回复、群发送和本人投递的复跑分别使用 `platform_lark_reply_dsh_real_test.go`、`platform_lark_send_dsh_real_test.go` 和 `platform_lark_self_send_dsh_real_test.go` 的显式开关与输入合同。新发送须另行指定准确账号、目标、正文及次数；保留 `.local/lark-l4-c/*native-attempt*`、`.local/lark-self-send-s2/native-attempt*`、原消息 ID 和 unknown 回执，不删除防重记录来重试。`TestRealLarkSelfReadOnlyRecovery` 可通过 `TEAMX_LARK_SELF_RECOVERY_SOURCE` 指向成功投递的 rooms root 只读复验，不新增发送。

### 飞书文档只读验证

使用已登录的准确 profile 和允许读取的文档 URL，沿正式 tools CLI／HTTP 入口验证，不创建文档、不授权、不运行真实模型。日志只报告正文大小和完整性，不输出正文：

```sh
TEAMX_LARK_TEST_BIN=/absolute/lark-cli TEAMX_LARK_TEST_PROFILE=EXPLICIT_PROFILE \
TEAMX_LARK_TEST_DOC_URL='https://example.feishu.cn/wiki/TOKEN' \
go test -tags=e2e ./internal/room -run '^TestRealLarkDocumentTool$' -count=1 -v -timeout=90s
```

Lark 账号另设 `TEAMX_LARK_TEST_BRAND=lark`。wiki 返回不同的原生文档 ID 时，还会读取同一文档的 docx 直链并核对正文一致。本地回归覆盖 `/docx/`、`/wiki/`、URL 校验、引用／警告保留、应用和用户缺权、文档无权访问、输出超限、账号切换及读取中的工具撤销；真实单文档读取不替代真实模型选用工具或完整权限矩阵验收。

### 飞书图片验证

真实下载和模型读图已有通过记录，实际浏览器图片视觉检查尚未通过；服务重启后的新消息闭环、已消费历史消息补图、恢复／轮换后识图及完整权限变化矩阵仍待验证。

复跑入口为 `TestRealLarkImageMaterials`（`internal/room`，`-tags=e2e`）：`TEAMX_LARK_IMAGE_INPUT` 指向包含 `profile`（`platform.CLIProfile`）、已保存通知 `item` 和可选 `model` 的私有 JSON，不含 OAuth 凭据；`TEAMX_DSH_OUTPUT` 使用全新绝对路径。模型验证另设 `TEAMX_LARK_IMAGE_MODEL=1` 及 `TEAMX_LARK_IMAGE_EXPECT`（像素中独有文字的 JSON 数组，不放入提示），安装与凭据沿用 DSH 配置。`TEAMX_LARK_IMAGE_BROWSER=1` 启动隔离页面，实际目视确认后才写输出目录的 `browser-done`。下载、模型结果与页面显示分别判定，不互相替代。

### 飞书搜索探针

使用[只读探针](../scripts/lark-search-probe.py)比较指定窗口内的历史与搜索结果。私有输入和原始输出只放在隔离目录。

私有输入示意（不含 Token；替换为该 CLI profile 下真实且已授权的原生 ID）：

```json
{
  "executable": "/opt/homebrew/bin/lark-cli",
  "profile": "cli_example",
  "brand": "feishu",
  "app_id": "cli_example",
  "open_id": "ou_example",
  "start": "2026-01-01T21:17:16+08:00",
  "end": "2026-01-02T21:17:16+08:00",
  "max_pages": 12,
  "max_calls": 200,
  "samples": [
    {"kind": "peer", "chat_id": "oc_peer"},
    {"kind": "bot", "chat_id": "oc_bot"},
    {"kind": "self", "chat_id": "oc_self"},
    {"kind": "group", "chat_id": "oc_group"},
    {"kind": "topic", "chat_id": "oc_topic"}
  ],
  "observe_chat_id": "oc_group",
  "range_chat_ids": []
}
```

`samples` 最多 8 个，`range_chat_ids` 应填 32 个不同群 ID；不填时会显式记录未验证。`observe_chat_id` 可省略，但索引延迟会列为缺项。`observe_rounds` 默认 3，最多 12，间隔固定 30 秒。输入窗口必须带时区、结束于过去且不超过 24 小时。选择已知会话及目录属于验收准备；正式增量搜索不应等待完整目录。

```sh
python3 scripts/lark-search-probe.py --input .local/search-input.json --output .local/search-new
TEAMX_LARK_SEARCH_PROBE_OUTPUT="$PWD/.local/search-new" go test -tags=e2e ./internal/platform/lark -run '^TestLarkSearchProbeMessageContract$' -count=1
```

输出目录必须不存在。`complete=true` 只说明有界探测已结束，还需核对 `gaps`、各查询的 `exhausted`、ID 集合差异与索引延迟。对历史可见而搜索尚缺失的消息，可在同一账号、窗口和观察群下改用全新输出目录，追加 `--observe-only --seed-output .local/search-new` 继续观察。

## Scion 对话接入验收

两组都用临时数据和模拟 Scion CLI，无需真实 PAT。第一组用 Chromium 验证关页接续、Space 隔离、旧账号卡、重登录与仓库卡。第二组还需真实 DSH 和模型，会产生模型用量。请使用包含可用运行时和默认模型的配置、全新的私有输出目录以及当前版本的 TeamX CLI。

```sh
TEAMX_SELECTION_BROWSER=1 go test -tags=e2e ./internal/room -count=1 -v \
  -run '^TestScion(ConnectLogin|NewSpaceAccountLogin|AccountSelectionLogin|RepositorySelection)Browser$'

TEAMX_SETTINGS_CONFIG=/absolute/path/to/config.toml \
TEAMX_SCION_CONNECT_OUTPUT=/absolute/path/to/new-run \
go test -tags=e2e ./internal/room -count=1 -v -timeout=15m -run '^TestScionConnectRealDSH$'
```

真实模型默认接收「帮我接入 Scion」。另设 `TEAMX_SCION_CONNECT_CASE=account`、`multiple` 或 `cancel` 分别抽查只连账号、两个已有账号或随后撤销。每次换新目录。`report.json` 记录平台请求路径、HTTP 拒绝、模型用量、消息、回执确认及最终配置，按私有材料处理。真实平台轮询与通知投递另验。

复测旧版时在独立的 `7b1f073` 源码副本中仅同步 `internal/room/` 的 `platform_connect_scion_real_test.go`、`platform_member_scion_real_test.go`、`input_stream_dsh_real_test.go` 和 `testdata/scion_onboarding_browser.cjs`。额外设置 `TEAMX_SCION_CONNECT_BASELINE=1` 只改变期望入口，仍需使用旧版程序与指引。两版使用相同模型，按基线、候选的顺序交替三轮。Playwright 需可由两个副本解析。

## Scion 真实验收

固定 CLI 的只读成员调用、三份原生 clone、失败后的显式重试和正常重启已有通过记录。真实 DSH 已完成开发、创建 Review、独立评审、修正、更新同一 Review revision 与复审，并在一次评论响应丢失后只读核查作者、正文、版本与唯一性。续验经过模型限流后的结清与正常恢复，不证明连续无干预协作可用。

实际连接、工具绑定与 Workspace 页面操作，多任务／多账号、完整故障矩阵、复杂设计交接和 Review 合入仍待验证；其他发布平台及非 Unix 进程树结清也未验收。组件或模拟页面通过不替代这些结果。

只读入口为 `TestScionRealMemberRead`、`TestScionRealWorkspace`（`internal/room`，`-tags=e2e`），设置 `TEAMX_SCION_REAL=1`、`TEAMX_SCION_TEST_CREDENTIALS`、`TEAMX_SCION_BIN`、`TEAMX_SCN_BIN`，路径均明确指向隔离凭据和实际程序；登录发现另受 `TEAMX_SCION_AUTH_REAL` 控制。新协作验收会真实发布任务分支、提交、Review 及评论，须先指定仓库与写入范围：

```sh
TEAMX_SCION_S4_REAL=1 TEAMX_SCION_S4_MAX_TOKENS=8192 \
TEAMX_SCION_CONFIG=/absolute/config.toml TEAMX_DSH_ENV_FILE=/absolute/private/model.env \
TEAMX_DSH_OUTPUT=/absolute/new-evidence-dir \
TEAMX_SCION_TEST_CREDENTIALS=/absolute/private/credentials.json \
TEAMX_SCION_BIN=/absolute/teamx-scion TEAMX_SCN_BIN=/absolute/scn \
go test -tags=e2e ./internal/room -run '^TestScionRealDSHCollaboration$' -count=1 -timeout=25m -v
```

失败后先检查原 Room、分支、pending、Review 和评论，不直接重跑新建流程。`TestScionRealDSHReviewContinuation` 只用于已经核实的既有 Review，`TEAMX_SCION_S4_SOURCE` 指向原证据根；从修正阶段续验时设置 `TEAMX_SCION_S4_START=correction` 及 `TEAMX_SCION_S4_PRIOR_EVIDENCE`。保留工作副本和原回执，通过正式恢复门禁继续，不重建 Review 或重放未知写入。

### 任务协作测试

协作测试按能力命名：`TestCollaborationMembers*` 验证成员事务，`TestCollaborationExecution*` 验证单任务执行，`TestCollaborationRecovery*` 与 `TestExecutionRecovery*` 验证控制和恢复。阶段编号只用于方案和实施证据，不作为测试或环境变量名称。

协作规则与失败矩阵主要由 `internal/app/collaboration` 覆盖。Room 的 `TestCodeWorkflowCLIHTTPAndLegacyIsolation` 用同一真实装配检查 publication／review／acceptance／merge 和短输入的认证传递、角色拒绝及旧工作流隔离；各子项保留原断言，不再分别启动 Workspace、平台子进程和成员 Session。成功提交与后台推进仍由 `TestCollaborationCodeInputsAuthenticatedSuccess`、`TestCollaborationSubmissionAuthenticatedCLIAndBackground` 覆盖。

拒绝类测试按组复用一个真实 Git 候选，每个串行子项恢复独立的执行快照和变更事实；不用于并发、原生写入或重启恢复矩阵。`TestCodeWorkflowIndependentGitContract` 保留一条完整短输入链及完整输入重试，继续验证独立合入、准确结果验证、丢失响应恢复与最终结清。

短引用验收不重复穷举已由 `TestCodeAcceptanceRejectsWrongEvidenceAndIdentity` 覆盖的作者自验、外部报告、失败检查、未决项和错误决策，以及 `TestCodeAcceptanceRejectsSourceDriftAndNativeGates` 覆盖的目标身份变更；短引用解析、显式 executor、版本、暂停／撤权、责任接管、远端分支变化和未知操作仍独立验证。新增入口只补它独有的解析、绑定与接线。

协作状态事实使用 `TestTaskProgress*`、`TestDispatchExplanations*` 与 `TestCollaborationProgress*`：覆盖八任务双执行历史、原生／本地／模型运行状态分离、同源 view／overview、陈旧 ready、工具绑定只读及双责任诊断。

验收闭环使用 `TestExecutionAcceptance*`、`TestExecutionTechnical*`、`TestExecutionFinish*` 和 `TestCollaborationAcceptanceTechnical*`／`TestCollaborationAcceptancePrewrite*`，覆盖准确交付结论、未验项、原成员技术准入、修订失效、完成前失败、未知写入及稳定回执。

验收诊断与 Agent 纠错使用 `TestFinish*Diagnostic*`、`TestAcceptanceDiagnostic*`、`TestTechnical*Diagnostic*`、`TestCollaborationAcceptanceDiagnostic*`。真实 Lead 小专项独立通过 `TEAMX_COLLABORATION_ACCEPTANCE_REAL=1`、绝对 `TEAMX_COLLABORATION_ACCEPTANCE_CONFIG` 和全新 `TEAMX_COLLABORATION_ACCEPTANCE_OUTPUT` 运行 `go test -tags=e2e ./internal/room -run '^TestCollaborationAcceptanceRealDSH$' -count=1 -timeout=16m`；它使用实际 MemberAgent／DSH／生产 CLI／HTTP／Runner，任务源与 worker 受控，包含已有 Session 漏验收、正常完成、有效结论复用、失效结论及未知原生写入。真实 Scion 需另验。

侧栏与入口统一使用 `TestCollaborationUISidebarBrowser`（`TEAMX_COLLABORATION_UI_BROWSER=1`）：实际私信来源、原 launch 接续／来源关联、桌面 400px／展开／390px 手机、页签／键盘、受限 Markdown 和草稿／目标／IME；与原单／多任务浏览器同一 opt-in。另行检查私信可见性和 core／Scion 资源的实际编译、嵌入与 HTTP 响应。

任务拓扑使用 `internal/web/tests/collaboration_graph_test.mjs`（无 DOM）与同一 opt-in 的 `TestCollaborationUITopologyBrowser`（真实 Chromium）：完整身份、串并行、外部依赖／环、256 项容量、缩放／拖动／触屏及详情返回。图状态与列表共用原投影。

在原 `TestCollaborationEpicRealCoding` 总写入开关下增加 `TEAMX_SCION_TEST_EPIC_LEAD=1`，使用通用角色、自动 ready 派发和真实 Lead 自行核验／acceptance／finish。`TestCollaborationP5LeadEvidenceExisting` 可通过 `TEAMX_COLLABORATION_EVIDENCE_DIR` 只读复核保留的模型工具日志。使用隔离目标和全新目录，分别报告受控浏览器、真实模型、真实平台、资源候选及日常服务采用。

确定性回归不连接真实 Hub 或模型：

```sh
go test -race ./internal/app/collaboration ./internal/room -run '^(TestExecution|TestCollaboration|TestPrepared|TestCode|TestReviewed)' -count=1 -timeout=12m
```

原生任务生命周期和所选适配器的[真实探针](../internal/platform/scion/tasks_real_test.go)使用独立开关。先在授权的隔离仓库运行 `go test -tags=e2e ./internal/platform/scion -run '^TestTaskRealHubPreflight$' -count=1`，再按需选择写入场景。

| 环境变量 | 用途 |
| --- | --- |
| `TEAMX_SCION_TEST_PREFLIGHT=1` | 只读预检 |
| `TEAMX_SCION_TEST_HUB_CYCLE=1` | 隔离任务的认领、续租与释放闭环 |
| `TEAMX_SCION_TEST_LEASE_EXPIRY=1` | 真实租约过期与接管 |
| `TEAMX_SCION_TEST_PERMISSION=1` | 临时受限令牌的权限验证 |
| `TEAMX_SCION_TEST_REVIEW_HANDOFF=1` | 准确版本的 Review 交接 |
| `TEAMX_SCION_TEST_RECHECK=1` | 任务变化后的事实核对 |
| `TEAMX_SCION_TEST_REST=1` | 官方 REST 补充及句柄校验 |
| `TEAMX_SCION_TEST_ADAPTER_REAL=1` | 所选平台适配器的真实账号调用 |
| `TEAMX_SCION_TEST_OUTPUT_DIR` | 上述探针各自的全新绝对证据目录 |

Review 探针另需 `TEAMX_SCION_TEST_REVIEW_HEAD`，或显式设置 `TEAMX_SCION_TEST_REVIEW_PREPARE=1` 准备合成版本。单任务真实编码／恢复入口为 `TestCollaborationRecoveryRealCoding`（`-tags=collaboration_real`），独立受 `TEAMX_SCION_TEST_CODING_RECOVERY=1` 控制；需要准确隔离仓库、私有凭据、模型配置及全新 `TEAMX_DSH_OUTPUT`，会发布任务分支，不作为普通回归执行。公共时间线浏览器夹具的可选截图目录使用 `TEAMX_COLLABORATION_SCREENSHOTS_DIR`。

协作发起的正常库／空库／中断恢复组合入口为 `TestCollaborationLaunchBrowser` 与 `TestCollaborationLaunchRealDSH`（均为 `-tags=e2e`，独立 opt-in）。前者使用真实 Chromium 和受控执行后端，后者用同一模型独立执行两种仓库状态各三次；平台均为模拟 Scion，不访问真实 Hub。浏览器使用 `TEAMX_COLLABORATION_LAUNCH_BROWSER_OUTPUT`，模型使用 `TEAMX_COLLABORATION_LAUNCH_MODEL_CONFIG` 与 `TEAMX_COLLABORATION_LAUNCH_OUTPUT`，分别提供全新的绝对输出目录。

## 登录后只读分享

在仓库根目录执行。首条命令覆盖授权、消息、任务和登录续期。其余命令需要 Playwright 和 Chromium，分别验证独立阅读组件，以及内置账号和模拟 OpenCSG 从登录回到原分享、查看任务和首次进入个人空间的流程。

```sh
go test -race -tags=integration ./internal/room -run '^Test(ConversationShare|ShareMessage|SharedTask|AccessSessionRenewal|OpenCSGLogin|OpenCSGRenewal|LocalAccountReservation)' -count=1
node internal/web/tests/conversation_reader_browser.mjs
node internal/web/tests/conversation_share_tasks_browser.mjs
TEAMX_SPACE_IDENTITY_BROWSER=1 go test -tags=e2e ./internal/room -count=1 -timeout=4m -v -run 'Test(ConversationSharing|PersonalSpaceIdentitySetup|HostedSpaceEntry)Browser$'
```

[Linux 安装包](linux-deployment.zh.md)升级前先保留一条仅含消息的协作分享。升级后核对原链接仍能读消息、不能读任务。再分别验证固定面板重启后不变、持续面板在无新消息时能更新评审状态、换链和撤销后旧链接失效。单独记录浏览器视口、登录方式和外部服务是否实测，验收记录中不要保存链接、凭据或私密会话正文。

## Web 更新通知与自动读取

生产会话页面使用统一 SSE；无变化时不进行周期显示读取。普通调度回归使用注入时钟和 EventSource，不依赖浏览器、真实模型或外部平台：

```sh
node --test internal/web/tests/web*_test.mjs
go test -race -tags=integration ./internal/room -run '^TestUIUpdate' -count=1 -timeout=4m
```

安装 Playwright／Chromium 后，普通功能集覆盖两种服务的原生订阅、消息补读、后台恢复、草稿／焦点及模型回执丢失，不进入 60 秒空闲窗口。模型验证使用受控 probe，无外部模型调用：

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_BROWSER=1 \
go test -tags=e2e ./internal/room \
  -run '^TestWebUpdates(ApplicationBrowser|ModelOutcomeBrowser|AuthenticationBrowser|BrowserSubscription)$' -count=1 -v -timeout=5m
```

通知来源、分类、调度和多端隔离见 [页面更新与连接](server.zh.md#页面更新与连接)。阅读、Inbox、Policy 与授权组合可通过以下入口复跑；实际手机与部署代理需独立验收。

Room 切换的独立浏览器检查使用隔离服务和受控 runtime，为普通 HTTP 读取增加 100ms 延迟，并拦住 Workspace 响应，验证缓存内容在 HTTP 核对前显示、发送仍禁用。另检查单轮聊天读取、全局配置复用、草稿和手机返回导航；不调用真实模型或外部平台：

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_BROWSER=1 \
go test -tags=e2e ./internal/room -run '^TestWebRoomLoadingBrowser$' -count=1 -v -timeout=2m
```

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" \
TEAMX_HUMAN_READ_BROWSER=1 TEAMX_CONFIGURATION_BROWSER=1 TEAMX_CONNECT_BROWSER=1 \
go test -tags=e2e ./internal/room \
  -run '^(TestConfigurationObservationBrowser|TestLarkAuthorizationAndMemberRepairBrowser|TestHumanReadBrowser)$/(desktop|mobile|reading|combined-1440|locating)$' \
  -count=1 -v -timeout=4m

NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_HUMAN_READ_BROWSER=1 \
go test -tags=e2e ./internal/room -run '^TestHumanReadCatalogBrowser$' -count=1 -v -timeout=2m

# OUTPUT 必须是尚不存在的绝对目录。
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_INBOX_BROWSER=1 \
TEAMX_INBOX_BROWSER_OUTPUT=/tmp/teamx-inbox-browser-new-run \
go test -tags=e2e ./internal/room -run '^TestInboxPageBrowser$' -count=1 -v -timeout=3m
```

活动采集的普通功能回归使用隔离服务、GitLab 空查询和原生 Lark CLI fixture，等待实际诊断帧与采集轮次；两个独立登录上下文核对摘要/诊断读取、同会话及不同会话、后台恢复与单端退出。无真实模型或外部平台写入。设置输出文件可保留每页和合计请求/正文字节、通知类别及 DOM 延迟：

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_SCOPE_BROWSER=1 \
TEAMX_WEB_UPDATES_SCOPE_OUTPUT=/tmp/teamx-web-updates-scope.json \
go test -tags=e2e ./internal/room -run '^TestWebUpdatesNotificationScopeBrowser$' -count=1 -v -timeout=5m
```

真实长窗口单独启用：空闲专项分别观察单 Room／manager 60 秒零额外读取及至少三次生产心跳；采集专项保留原 60 秒窗口、至少 55 轮实际采集、各 provider 至少五次查询及每端至少 20 个诊断帧，记录请求／字节与消息 DOM 延迟。受控前端时钟检查不作为这些真实时间证据：

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_IDLE=1 \
go test -tags=e2e ./internal/room -run '^TestWebUpdatesIdleBrowser$' -count=1 -v -timeout=3m

NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_SCOPE_LONG=1 \
TEAMX_WEB_UPDATES_SCOPE_OUTPUT=/tmp/teamx-web-updates-scope-long.json \
go test -tags=e2e ./internal/room -run '^TestWebUpdatesNotificationScopeLongWindowBrowser$' -count=1 -v -timeout=3m
```

旧轮询对照的 `TEAMX_WEB_UPDATES_SCOPE_BASELINE=1` 必须搭配长窗口入口。浏览器、平台与模型验收均按需显式运行。

分类、安装结果不变、summary 合并优先、成员收据与目录隔离的普通/race 回归：

```sh
go test -race -tags=integration ./internal/room ./internal/platform/notification \
  -run '^(TestNotificationUpdate|TestMemberObservation|TestInstalledStateObservation|TestUIUpdate)' -count=1 -timeout=4m
```

诊断详情可见时仍会按限频读取，实际错误或业务变化也会触发补读；有 SSE 不等于没有 HTTP。验收应分别统计普通页面、诊断详情和业务变化窗口，确认采集指标没有连带刷新 Inbox、成员或完整目录。

配对性能测试只在显式开启时运行，需要本机安装 Playwright／Chromium。它通过 `git archive` 只读加载指定提交的旧轮询静态资产，运行在当前后端及各自新建的相同数据上，不切换工作区；基线引用必须仍包含旧显示轮询。测试同时记录实际 HTTP、独立历史分页、字节、CPU、物理块计数、进程 mutex 等待、内存抽样、长任务和安装至 DOM 延迟；完整配对运行检查总 HTTP／字节及负载窗口的单位时间 CPU 下降，同时披露按实际提交数归一化的 CPU 成本；不要求每个小场景的每条消息 CPU 都下降。

```sh
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_PERF=1 \
TEAMX_WEB_UPDATES_POLLING_REF=7be23946f31d7502959a4cbe26abf23afa3d7acd \
TEAMX_WEB_UPDATES_PERF_OUTPUT=/tmp/teamx-web-updates-new-measurement \
go test -tags=e2e ./internal/room -run '^TestWebUpdatesPerformance$' -count=1 -v -timeout=8m

NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_WEB_UPDATES_BROWSER=1 \
go test -tags=e2e ./internal/room -run '^TestWebUpdatesRestartBrowser$' -count=1 -v -timeout=2m
```

性能测量应在其他回归结束后单独执行，输出目录使用新路径。正式比较保留每个实际测量窗口与注入数；热缓存物理读取为零不等于没有文件读取，进程 mutex 等待也不能归因于某一把锁。

## Agent History 生产入口

在 `internal/room` 下使用 `-tags=e2e -count=1`。`TEAMX_INPUT_COMPARISON_CONFIG` 指向已有模型配置，每个用例用独立的全新绝对目录 `TEAMX_DSH_OUTPUT`。测试会调用真实 DSH、ACP 和模型。

- `TEAMX_HISTORY_SERVICE_REAL=1` 对应 `TestHistoryProductionServiceRealDSH`，核对两种 Inbox 模式下的工具发现、图文、cursor 续页与消费边界。通知和图片下载使用夹具。
- `TEAMX_HISTORY_RECOVERY_REAL=1` 对应 `TestHistoryRealDSHRecoveryAndToolRefresh`，核对恢复和工具刷新。生产入口通过仍需单独核对部署是否已切换。

## 共享电脑

本机 Docker 托管启停的显式验收为 `scripts/computer_managed_acceptance.py --run --output <新目录>`，可加 `--agent-config <配置>` 组合双真实 DSH／模型及实际请求 Schema 检查。正常回归不调用 Docker。镜像分发条件见 [AIO 打包说明](../packaging/computer/aio/README.zh.md)。

普通 Go／前端回归及 `make test-e2e-check` 不依赖运行中的 Computer。连接缺省关闭和已正常停用的无容器路径由核心测试覆盖；真实模型、供应方与浏览器始终需要显式开关，不因检测到 Docker 而自动执行。

```sh
go test -race ./internal/computer/... -timeout=3m
go test -race -tags=integration ./internal/room \
  -run 'TestComputer|TestEnvironment|TestRemovedMember' -timeout=8m
python3 scripts/computer_view_acceptance.py --run --group \
  --agent-config /absolute/path/to/config.toml \
  --output .local/computer-combined-new
```

最后一个命令运行真实固定 AIO Runtime、TeamX HTTP、两个 DSH／模型 Agent 和 Chromium 接管交还，使用一次性虚构账号。省略 `--agent-config` 时 Agent 为受控后端；两种证据分别标记。`390x844` 只是移动视口模拟，不代表实际手机验收。图像任务、请求中是否已卸载工具及无容器时的模型恢复需分别验证。

## Space 重置

使用 `go test -tags=e2e ./internal/room -run '^用例名$' -count=1` 单独运行以下用例。仅在一次性实例中验证重置，绝不将日常 Space 指定为输出。涉及真实模型或凭证材料时，先确认读取范围。

| 用例 | 启用条件与核对项 |
| --- | --- |
| `TestSpaceResetBrowser` | `TEAMX_SPACE_RESET_BROWSER=1`，核对原页面和第二标签页。真实模型另给 `TEAMX_SPACE_RESET_REAL_CONFIG` 和全新绝对目录 `TEAMX_SPACE_RESET_OUTPUT`，验证新 Room 和代际 |
| `TestSpaceResetProcessRestart` | `TEAMX_SPACE_RESET_PROCESS=1`，验证独立进程中断和重开 |
| `TestSpaceResetLinuxCredentialMaterials` | Linux 下以 `TEAMX_RESET_LINUX_SOURCE_SPACE` 指定只读来源，`TEAMX_RESET_LINUX_OUTPUT` 指向全新私有目录，核对凭据隔离与清理 |

归档安装和升级后的重置需另行冒烟验证。

## Gmail 通知

对话卡片、成员回执及两入口并发使用 `TestGmailLabelSelectionConversationBrowser`（`-tags=integration`），指定 `TEAMX_GMAIL_SELECTION_BROWSER=1` 和全新 `TEAMX_GMAIL_SELECTION_OUTPUT`。真实只读验收使用 [TestRealGmailLabelSelectionAndBoundedNotifications](../internal/room/platform_gmail_labels_real_acceptance_test.go)，须显式指定 `TEAMX_GMAIL_FILTER_ROOT`、新 `TEAMX_GMAIL_FILTER_OUTPUT` 和 `TEAMX_GMAIL_FILTER_CONSENT=three-recent-and-one-new-readonly`。近期邮件最多 3 封，自然来信最多 1 封／10 分钟，禁止远端写入。

`node --test internal/web/tests/web_gmail_label_filter_test.mjs` 覆盖正常表单及请求／版本围栏；`node internal/web/tests/gmail_label_filter_browser.mjs NEW_OUTPUT_DIR` 检查生产页面的桌面／手机布局与 HTTP 保存重开，使用受控 API，不访问 Google。

真实入口 `TestRealGmailPersonalNotifications` 必须指定原隔离账号根、时间起点及最多三封的明确授权；重开用 `TEAMX_GMAIL_NOTIFICATION_REUSE=1`，禁止增加 Gmail 读取。真实历史回补、真实增量、新来信、模型和浏览器分别记证据，默认测试不访问 Google。

可选开发交付使用 `python3 build/gmail_delivery.py --output NEW_PRIVATE_DIR`：四平台 16 选择、旧默认身份、原 SDK／资源摘要、代表档位归档、原 doctor／完整 smoke、实际归档重新接纳／第二版本升级／跨组合拒绝。真实大归档升级专项允许十二分钟，日常测试预算不变；运行耗时较长，不加入日常组件入口。该验收器只使用原生目标、隔离源码及临时 HOME，不访问 Google 或注册生产服务。

## 平台组合验证

### 独立扩展作者

独立公开作者的完整合同补验使用 `testdata/account-platform/acceptance.py --contracts-only`；第二同型仓库的四个受控 SDK／资源代表使用同一入口的 `--contributions-only`。每次使用新私有输出目录；`--contributions-only --resume` 只复验保留的冻结源码／候选，并保留先前失败回执，不刷新实现。还需单独验证 Linux 隔离与全部 16 种选择。

### Linux 隔离

双用户／Space 的正常账号与贡献入口使用 `TestPlatformHostedAssemblyIsolation`，补充拒绝门使用 `TestPlatformHostedDesktopAuthorizationRefused`（均为 integration）。实际 Linux／SRT 使用显式 opt-in 的 `TestPlatformHostedLinuxSRT`，由 `testdata/linux-delivery/modularization.py` 在既有隔离镜像、普通 UID 和生产 factory 下运行；仅 `restricted=true` 的组件结果不能代替该检查。验收器复用原 Linux delivery 的宿主盘点与容器合同，聚焦实际三平台组合及必要拒绝场景，不安装或升级日常服务，不进入日常测试。

固定源码、SDK Build／Verify 候选、当前 Room 测试程序、既有受控 query-helper 和锁定 standard 运行依赖后，每轮使用全新私有输出，保留失败与重跑回执。

### 平台与资源矩阵

四平台完整矩阵显式使用 `python3 testdata/platform-matrix/acceptance.py --teamx-root . --all-combinations --output OUTPUT_MATRIX`，检查报告的 expected／unique 均为 16；省略选择参数仍为原八组合。资源代表使用 `python3 build/resource_matrix.py --representatives --output OUTPUT_RESOURCES`，覆盖空、四个单选、原三平台和全部七个 SDK 候选，逐格验证实际编译输入、符号、embed／HTTP、桌面／手机浏览器及同一候选的生产打包输入接纳；不制作归档。

对同一候选检查旧状态重开、撤权、取消后的结清、关闭超时及重启。将结果关联到源码、SDK 与候选摘要。只有生产输入未变化时才可复用对应的 Linux 结果。矩阵通过不覆盖真实平台、模型或归档安装、升级与备份恢复。

## Agent 输入工作续办

比较 DSH、Codex 和 Claude Code 的实际任务效果时，先看[普通成员的三项 Room 任务对照](member-task-comparison.zh.md)。其中的长讨论材料可在本地核对单页、分页和撤回位置，无需模型账号。

[同一 Work 独立续办](../internal/room/work_continuation_paths_integration_test.go)先跑两条调度路径和跨执行更正回归。最后一条使用配置中的本机 DSH、真实 Shell 和隔离工作区，模型上游为回环固定响应。CLI 重启组只移走本次测试的原会话，保留退出回执。核对原写入和剩余写入各一次、Work 结清与名额归还。

```sh
go test -tags=integration -count=3 -v ./internal/room -run '^TestWorkContinuationRecoveryPaths$'
go test -race -count=1 ./internal/room -run '^Test(HistoryRecoveryFixedViewDirectoryAndContext|RemoteMemberProofContinuation|RemoteMemberRunningInput)$'
mkdir -p .local
out=$(mktemp -d "$PWD/.local/d2g-XXXXXXXX")
TEAMX_WORK_RUNTIME_REAL=1 TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" TEAMX_DSH_OUTPUT="$out/runtime" \
  go test -race -tags=e2e -count=1 -timeout=12m -v ./internal/room -run '^TestWorkContinuationRealRuntimeFailure$/^(mcp|cli-restart|instructions-upgrade)$'
```

本地验证实例能力和旧端回退时，先跑 WorkerLink 两端，再跑 Room 的混合设备与恢复场景。夹具在同一连接上提供 Claude Code 和两个 Codex 版本，覆盖重连、预检变化、错实例、退出结清、旧线程、停止与撤权。DSH 用本地装配单独复核。以下命令无需模型账号。

```sh
go test -race -count=1 ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -race -tags=integration -count=1 ./internal/room -run '^Test(RemoteMember|RemoteGroupConversation|RemoteGroupDeviceRevocation|InputReceiptCorrectionDisconnect|InputUpdates)'
go test -race -tags=integration -count=1 ./internal/agent/dsh ./builtin/agents/dsh -run '^Test(InputBridge|RunningInput|BootSettlement|CloseExitDeterminesResumeEligibility|FailedSession|ProviderFailureAllows|Resume|NormalResume|Factory)'
```

[设备私信附件](conversations.zh.md)的受控用例不调用厂商模型，覆盖文件限制、原生证明缺项、撤权、原件变化、原会话续办、发布去重和按消息下载。

```sh
go test -race -tags=integration -count=1 ./internal/room -run '^TestRemoteMemberMaterial'
```

真实验收会消耗模型额度。仅在获准后使用同机 Worker 和 Codex 0.180.0，选择预检明确支持图片输入的模型。首轮实测使用 macOS arm64 和 `gpt-6.3-astra / high`。先用原生 Codex 读取一张六位随机数字只出现在像素中的合成 PNG，问题为“请只回复图片中的六位数字。”。用同一张图设置 `TEAMX_MEMBER_PNG`（绝对路径）和 `TEAMX_MEMBER_PNG_ANSWER`（独立记录的六位数字）。下列命令在一条新私信中依次验证图片、自动生成的 TXT 首尾和文件名、交付 TXT 与逐字节下载。测试夹具沿用正常建会时的能力协商，无需更改日常服务。

```sh
TEAMX_REMOTE_MEMBER_REAL=materials go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=15m
```

Claude Code 私信用上文[外部成员](#外部成员)的 CLI 和模型配置。以下命令会调用真实模型。`claude-auto-pairs` 交替三组比较原生、正常 Worker、指定复用、手动轮换、自动复用及复用失败后自动换代。自动路径保留实际退避，耗时包含首次等待 15 秒及复用失败后的 1 分钟。`claude-auto-threshold` 单独验证轮数到限。`claude-recovery-faults` 核对旧协议下的原生记录缺失、已发布后中断、发布回包丢失和退出回执未确认。只复验原有四组对照可使用 `claude-recovery-pairs`。可将 `TEAMX_D3A_OUTPUT` 指向私有目录，保留首次中断时的原生会话和检查点，其中包含测试消息。

```sh
for mode in claude-auto-pairs claude-auto-threshold claude-recovery-faults; do
  TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e ./internal/room -run '^TestRemoteMemberManagedReal$' -v -count=1 -timeout=15m
done
```

D4d 沿用 D4a 双后端对照。测试使用同机隔离的真实 Worker、CLI 与模型。以下是本次 macOS 的配置示例，执行前按本机安装和授权调整路径。保留独立的空 `CODEX_HOME`，明确指定登录文件，核对日志中的模型与推理档位。第一条测试在 macOS 上交替三组执行原生、默认单条私信直接交付和强制主动读取对照，第二条测试在主动读取下验证中断和恢复。复核 Claude Code 自动选择时另跑后两项。需要保存原始证据时在子 shell 中指定私有的 `TEAMX_D3A_OUTPUT` 绝对目录，原生记录和检查点不可提交。

```sh
(
  set -e
  export TEAMX_A8A_CLAUDE="$HOME/.local/bin/claude" TEAMX_A8A_CONFIG="$PWD/.teamx/config.toml"
  export TEAMX_CODEX_BINARY="$HOME/.codex/packages/app-server-daemon/current/bin/codex"
  export TEAMX_CODEX_AUTH="$HOME/.codex/auth.json"
  CODEX_HOME="$(mktemp -d)"
  export CODEX_HOME
  trap 'rmdir "$CODEX_HOME"' EXIT
  TEAMX_REMOTE_MEMBER_REAL=d4a-pairs go test -tags=e2e -count=1 -v ./internal/room -run '^TestRoomInboxComparisons$' -timeout=45m
  for mode in d4a-faults d4a-claude-auto d4a-claude-auto-threshold; do
    TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=45m
  done
)
```

[完整单页交付与恢复](agent-runtime.zh.md#普通文本成员的输入)的前两条命令只运行受控测试。后三条在上面的隔离子 shell 内运行，会调用真实模型。D5a 在 macOS 上轮换原生、直接交付和主动读取三组，按更正、重启后追问和静默验收。D5b 覆盖 Claude Code 指定换代、轮数到限及原生历史缺失后的自动换代，保留实际退避。其中 Codex 组关闭换代协商，核对旧设备原线程和缺失时阻塞。D5c 使用 Codex 0.179.0 正式协商，覆盖两种交付、三种换代及更正、五条拼接、撤回静默，另测两种自动复用。可在最后一个测试名后附加 `/^codex-auto-missing$/^five$` 单测历史缺失时五条消息的两种交付。指定私有的 `TEAMX_D3A_OUTPUT` 可保存两代证据。

```sh
go test -race -count=1 ./builtin/agents/codex ./cmd/teamx-worker ./internal/collaboration/workerlink/...
go test -race -tags=integration -count=1 ./internal/room -run '^Test(CodexFormalPage|RemoteMemberRoomPageSelection|RemoteMemberConversation|RemoteMemberProofContinuation|RemoteMemberPrivateRecovery|RemoteMemberRunningInput)$'
TEAMX_REMOTE_MEMBER_REAL=d5a-pairs go test -tags=e2e -count=1 -v ./internal/room -run '^TestRoomInboxComparisons$' -timeout=45m
TEAMX_REMOTE_MEMBER_REAL=d5b-recovery go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberBatchRecoveryReal$' -timeout=45m
TEAMX_REMOTE_MEMBER_REAL=d5c-recovery go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberBatchRecoveryReal$' -timeout=45m
```

**运行中输入与未读回退（D6a）** 复用[锁定的 DSH 安装和服务夹具](../scripts/agent_running_input_probe/README.zh.md#l2-服务验收)。先按夹具说明准备 Node 和 npm 依赖。第一组用受控上游，第二组使用真实模型。输出根目录须为新建的私有目录。检查日志中实际执行的子用例及各自的 `report.json`。

```sh
mkdir -p .local
out=$(mktemp -d "$PWD/.local/d6a-XXXXXXXX")
for mode in service cli; do
  node scripts/agent_running_input_probe/service.mjs "$mode" "$out/$mode"
done
for mode in service cli; do
  TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" \
    node scripts/agent_running_input_probe/service.mjs "$mode" "$out/$mode-real" --real-model
done
```

以下远程用例放在上面的 D4a 隔离子 shell 内运行，使用真实 Worker、CLI 和模型。可设置 `TEAMX_D4B_OUTPUT` 指向已有私有绝对目录，保留每例操作、Room、输入状态及原生记录。带 `-page` 的用例走默认直接交付，另一组强制主动读取。首个 `history_list` 执行后、回包前追加更正。跳过该工具的样本算触发失败。测试核对两次执行分别取证，最终只发布更正后的回复。原生能力探针与正式回退分开判定。

```sh
for mode in d6a-claude-page d6a-claude d6a-codex-page d6a-codex; do
  TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
done
```

**接收证明与更正恢复（D2b～D2d）** [更正对照](../internal/room/input_receipt_correction_integration_test.go)覆盖回执丢失、Room 已提交但协调器未结清、WorkerLink 丢回包以及清空旧页缓存后的两种续办路径。先检查 DSH 同文异调用不能补证、混合设备的换代声明不能给 Codex 单页接手授权。DSH 需要[锁定的探针依赖和 Node](../scripts/agent_running_input_probe/README.zh.md)。两项 CLI 对照使用隔离目录和本地固定响应，无需模型账号。Codex 可指定待评估的原生程序，Claude Code 指定 2.1.132。

```sh
go test -race -count=1 -v ./internal/room ./internal/collaboration/workerlink/server -run '^Test(InputReceiptRecoveryFromSettledHistory|RoomConfirmationReopensSamePageProof|RuntimeReconciliation)$'
go test -tags=integration -count=3 -v ./internal/room -run '^Test(InputReceiptIndependent(Recovery|Integrity)|WorkContinuationRecoveryPaths|InputReceiptCorrectionRecovery)$'
go test -race -tags=integration -count=3 -v ./internal/room -run '^TestInputReceiptCorrection(Windows|Disconnect)$'
node --test scripts/agent_running_input_probe/receipt.test.mjs internal/agent/dsh/input_bridge_test.mjs
TEAMX_D2B_CODEX="$HOME/.codex/packages/app-server-daemon/current/bin/codex" go test -race -tags=e2e -count=3 -v ./builtin/agents/codex -run '^TestCodexInboxObservation$'
TEAMX_A8A_CLAUDE="$HOME/.local/bin/claude" go test -race -tags=e2e -count=3 -v ./builtin/agents/claude -run '^TestClaude(InboxObservation|ReceiptLifecycle)$'
```

[Codex 探针](../builtin/agents/codex/inbox_observation_e2e_test.go)的 `adapter-short-write` 模拟交付前少传一个字节。`long` 和 `multi` 发送完整页，用例通过表示复现了接收后工具输出中间被省略。预算和 JSON 转义只在探针里调整。[Claude Code 探针](../builtin/agents/claude/inbox_observation_e2e_test.go)对照受限读取、同批额外调用、直接交付及用户消息回显，确认后撤权。长页另核对 MCP 原始结果和会话文件引用。两端的 `long-compact` 保持原文不变，只关闭 HTML 转义。查看每个子用例及 SKIP，区分实时回显、原生证明和工作放行。

**DSH 退出后的补证与模型修复（D2e）** 使用旧格式记录和替换后端分别验证两项[只读检查](../agent/recovery.go)。核对错误调用、缺失诊断、未退出、用户停止、Work 变化及来源撤权均保留未确认页。普通 ACP 错误或已调用工具的回合不能获得额外重试。使用本地夹具，无需模型账号。

```sh
go test -race -tags=integration -count=1 -v ./internal/room -run '^Test(InputReceiptRecovery|ModelRejection|ModelRepairAfterFailedDirectShutdown|ModelRotationRenewsOnlyRejectedWork|PlatformAttachmentTodosAndRetiredSubscription)'
go test ./internal/architecture
```

**后端故障与回合终态（D2i）** [适配器测试](../builtin/agents/dsh/failure_test.go)对照实时错误与旧诊断。Room 使用替换实现验证调度限制，回归重启、用户停止、退避和远程未放行。真实 DSH 配回环上游沿用本节开头的三组续办测试。

```sh
go test -race -count=1 ./builtin/agents/dsh -run '^TestFailure'
go test -race -tags=integration -count=1 ./internal/room -run '^Test(AutomaticRecovery|SessionRecovery|RuntimePreflight|CancellationRecovery|ExecutionNotice|WorkContinuationCandidate|WorkContinuationScheduler|WorkContinuationRecovery|RemoteMemberProofContinuation|PrivateRemoteCollaboration)'
go test ./internal/architecture
```

**普通文本私信放行后续办（D2j）** 先运行本节开头的两条调度路径对照。用[受控 WorkerLink](../internal/room/remote_member_test.go)检查沿原调用补确认、已确认页复用、追加更正和撤回、丢失发布回包、原线程缺失后的换代，以及用户暂停、停止和撤权。断言原 Work 只关闭一次、原输入不再消费、成功步骤不重做和设备名额归还。

```sh
go test -race -count=1 ./internal/collaboration/workerlink/... ./cmd/teamx-worker ./builtin/agents/{codex,claude,dsh}
go test -race -tags=integration -count=1 ./internal/room -run '^TestRemoteMember(WorkContinuation|ProofContinuation|RunningInput)$'
go test ./internal/architecture
```

这些命令使用受控执行端。真实进程重启另按仅 Worker、仅 Server 和双端两种停止顺序，在追加页确认前及确认落盘后未回包时分别触发。逐例核对原命令、追加读取和发送各一次，原 Work、当前授权、关闭记录与设备容量一致。固定响应、真实模型和实际部署分开报告。

**只新建会话的文本后端（D2h）** [最小 Harness](../internal/room/input_harness_integration_test.go)用本地脚本主动读取普通私信。分别验证接收端退出、重开 Store 后沿原调用补确认、换代后不重复消费、撤权、取消等待退出和无提醒时的下一轮读取。无需模型账号。重开 Store 时只恢复仍在运行的原回合，调度换代另用真实 MemberAgent 验证。三端原生证明另按上面的 D2b～D2e 和 D6a 复验。

```sh
go test -race -tags=integration -count=3 -v -parallel=2 ./internal/room -run '^TestInputReceipt(MinimalHarness|IndependentRecovery|IndependentIntegrity)$'
go test ./internal/architecture
```

**Codex 工作中收到更正（D6b）** 受控测试核对当前线程及原生工作回合、结束竞争、断线、追加页与工作权限。真实对照在上述 D4a 隔离子 shell 内运行，需指定获准的 Codex 版本（原验收为 0.179.0）和有效的 ChatGPT 登录。沿用 D6a 的历史查询触发点。D6a 组移除新能力声明，要求两次 TeamX 执行。D6b 组要求同一次执行的两个不同 Call 分别证明原页与追加页，追加页必须由 `inbox_read` 读取，最终只发布一次 NEW。对照时固定模型和推理档位，保留所有失败和未触发样本。

```sh
go test -race -count=1 ./builtin/agents/codex ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -race -count=1 ./internal/room -run '^TestRemoteMember(RunningInput|Conversation|ProofContinuation|V1PendingSession)$'

# 以下命令调用真实模型
export TEAMX_D4B_OUTPUT="$(mktemp -d "$PWD/.local/d6b-XXXXXXXX")"
for round in 1 2 3; do
  for mode in d6a-codex d6b-codex d6a-codex-page d6b-codex-page; do
    TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
  done
done
```

**Codex 运行中撤回与计时**　沿用上面的隔离环境和输出目录，将 `TEAMX_REMOTE_MEMBER_REAL` 分别设为 `codex-page-withdraw` 和 `codex-inbox-withdraw`，从直接交付和主动读取开始验证撤回。两者都要求两页分别沿原 Call 结清、原 Work 关闭、设备名额归还且零发布。

**普通成员的本地执行权限**　对照时只改权限，保持分步交付、工具注册、任务和模型设置一致。分别检查线程新建、恢复、首次工作和追加后的工作。原生 `TestMemberTrialPermissions` 在隔离目录验证两种沙箱的读写差异。它由宿主选择权限，不能证明模型实际能调用哪些工具。

- 用本机固定响应检查模型收到的工具定义及实际调用结果。在两种起步方式下，分别在更正前后尝试用命令和补丁写入临时工作区。核对实际落盘、原生命令事件和退出结果。区分 Code Mode 的 `exec` 调用受管工具与启动本机 Shell。换代后按新请求实际声明的工具回复。
- 真实模型沿用上面的更正和撤回用例。另在隔离子 shell 运行 `TEAMX_REMOTE_MEMBER_REAL=read go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m`。该用例使用合成 Gmail 数据，连续验证搜索与读正文、重开 Room 后引用原结果、撤权后重新发现入口。核对正式发布、查询次数和设备名额。原生记录中的私有答案不能替代 Room 发布。
- 沿用双后端对照的隔离子 shell，另设 `TEAMX_INPUT_COMPARISON_CONFIG` 指向授权的 DSH 配置。将上条命令的模式换为 `mixed-members` 可单独运行三端混合房间，每端一项真实委托。要求三名成员各按指定身份发送一次，后续静默、无未读与待续办工作，设备操作结清。完整的 `claude-group` 仍覆盖前后私信和两种群聊。
- 继续核对下方两种重启窗口。另用 `codex-publish-restart` 验证第一条消息已写入 Room、发送回包尚未到达时重启 Worker，单独运行也会调用真实模型。要求第一条只有 FIRST，沿原 Work 核对回执后只发送 NEW。合并两条、漏发或先发错内容均记任务失败，未触发重启时单列。
- 受控故障要核对具体对象。取消记录中的 `user_stop` 是 Room 事件。发送回包丢失时核对同一操作、事件和调用标识，确认只发布一次。仍获授权时，退出前不得释放原名额，结清后让同一设备接另一项委托。协作 Worker 的仓库写入和旧进程交接另验。
- 解除设备绑定时，用 [TestManagedMemberRevocation](../internal/collaboration/workerlink/server/work_test.go) 核对旧请求拒绝、回调收尾和授权重开。用 [TestRemoteGroupDeviceRevocation](../internal/room/remote_group_revocation_integration_test.go) 验证另一成员能接手唯一的 Session 名额，原工作保留且不自动重启。真实进程复验分别在发送前、Room 提交后丢回包时解绑，阻断后续回传。重开后原成员的发布数应分别为零和一。设备容量为零不能证明操作已结清，服务端中断也不能证明远端退出。

单条更正和撤回以补充消息在 Room 的创建时刻为零点。`read_callback_ms` 计至 Server 开始处理追加读取，`confirmed_ms` 计至成功处理追加证明，`publication_ms` 计至 Room 消息创建，`closure_ms` 计至观察到执行结束和设备容量恢复。撤回无发布时间。首条主动读取和初次确认不计入追加耗时。原有 `published_ms`、`settled_ms` 从测试提交前起算。原生回合、模型活动、输入与缓存 token 另读原生记录。计时不替代结果、权限和中断证据。

**已有发布后的 Worker 重启（D6b）** 沿用上面的隔离环境和真实模型。让成员先发送 FIRST，在历史查询回包前将第二条回复从 OLD 改为 NEW。两组均等待追加页的原生证明到达，再停止本次测试启动的 Worker。第一组在 Room 确认前中断并保留原线程。第二组在确认落盘后扣留回包，等 Worker 退出后移走测试目录内的原生历史。保持原设备、授权和 Room，等待自动调度及实际退避。

```sh
for mode in d6b-codex-restart d6b-codex-restart-missing; do
  TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
done
```

核对原 Work 在第 2 次执行复用或第 3 次执行换代后关闭。原追加页只读一次，最终 Room 回执对应中断时的同一页，续办执行没有新的正式消费。仅发布 FIRST 和 NEW 各一次，设备名额归还。单列 `history_list` 和 `history_read` 次数，区分查询历史和重复消费。未到中断点、退出结清但工作阻塞的样本均不得计作续办完成。

另验八个重启窗口时，隔离 Server、Worker、设备授权和 Room 数据目录，重启沿用同一监听地址及原持久状态。在追加页的第二次 `proof` 到达时，分别在处理前、确认落盘后但回包前中断。分别重启 Server、Worker，再按两种顺序停止双方后重启。核对进程号、原生读取结果、两页接收状态、同一 Work 的进度、发布次数、原操作退出回执及名额。使用固定模型响应时单列为进程验收，不能计入真实模型样本。

**Claude Code 工作中收到更正与重启（D6c）** 使用上面 D4a 的隔离子 shell 和 Claude Code 2.1.132。第一条命令使用真实 CLI 和本地固定响应，核对未读退出、追加页丢回包、工作授权及长结果缺证。后续命令会调用 OpenCSG 真实模型。可将 `TEAMX_D4B_OUTPUT` 指向新的私有绝对目录，保存原生记录、Job、事件、Room 和输入状态。

```sh
go test -race -tags=e2e -count=1 ./builtin/agents/claude -run '^TestClaude(RunningInput|ReceiptLifecycle|InboxObservation)$'
for round in 1 2 3; do
  for mode in d6a-claude-page d6c-claude-page d6c-claude d6a-claude; do
    TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
  done
done
for mode in d6c-claude-withdraw d6c-claude-finish \
  d6c-claude-publish-restart d6c-claude-publish-restart-missing \
  d6c-claude-restart d6c-claude-restart-missing; do
  TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
done
```

`-page` 由直接交付起步，另一组先主动读取。D6a 移除运行中协商，核对过期回复被拒和下一回合消费。D6c 在首次历史查询返回前追加更正，要求一个操作、两个独立证明、同一 Work 关闭、仅一次 NEW。跳过历史查询的样本记为未触发，保留实际发送。撤回要求零发布。结束竞争在无工具工作进程退出后、设备退出回执提交前追加，要求两次执行。

`publish-restart` 关闭运行中协商，在 FIRST 已提交未回包时重启隔离 Worker。另两项沿用 D6b 的追加页确认前和确认后窗口。`-missing` 在原 Worker 退出后移走隔离会话文件。核对复用或换代、原页回执、FIRST 与 NEW 各一次、原 Work 关闭和设备名额归还。查询历史可重复。结果未知时的阻塞另用上面的 D2j 受控回归。

**三端综合验收与回退（D6d）**　按上面的 D6a、D6b、D6c 对照分别保留真实原生记录、WorkerLink 事件和 Room 结果。下列竞态用例覆盖已提醒未读、提醒后又到达一条消息、同页应答丢失、旧范围分页和工作中断。检查结果中的实际用例与跳过项。

```sh
go test -race -tags=integration -count=1 -v ./internal/room \
  -run '^Test(InputUpdates|InputReceiptCorrection|RemoteMember(RunningInput|ProofContinuation|WorkContinuation)|WorkContinuationRecoveryPaths|AutomaticRecoveryRejectsUnknownActions)'
```

DSH 沿用上面 D6a 的两种入口。日志的 `unchanged_us` 只计服务端无更新查询，`confirmed_ms` 计第 2 条消息创建至第 2 次正式回执处理完成。另用双成员夹具验证连续发出发布请求和撤回。核对每人一次执行、两次正式读取、读至第 3 条、私有结果含 `WITHDRAWN`，且 Room 零发布。允许只读的 `inbox_list` 和历史查询，分别计数。查目录不消耗输入，也不能替代正式读取。额外的 `inbox_read` 即使返回空页仍算多读。工具失败、工具记录截断、撤回后调用 Shell 或公开发言均判失败。分列撤回是否生效和工具调用是否符合要求。

```sh
out=$(mktemp -d "$PWD/.local/d6d-XXXXXXXX")
node scripts/agent_running_input_probe/service.mjs group "$out/group"
# 以下使用真实模型
TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" TEAMX_RUNNING_INPUT_CASE=withdraw \
  node scripts/agent_running_input_probe/service.mjs group "$out/withdraw" --real-model
```

对照模型时用两个独立配置文件及对应的凭据存储，分别指定 `TEAMX_INPUT_COMPARISON_CONFIG`。保持任务、角色指令、DSH、工具和断言一致，轮换执行顺序，每次使用新目录。保留失败样本。核对 `report.json` 中的模型、推理档位、`formal_reads` 和 `inbox_lists`，并从实际请求、原生记录与 Room 消息核对交付顺序和副作用。

远程两端在 D4a 隔离子 shell 内按后端分别执行。短文本私信用 `-page` 和无后缀分别从直接交付与主动读取开始。以下额外场景从直接交付开始。无更新与更正的计时对照按同一后端交替三轮，保留未触发与失败的原始记录。

```sh
export TEAMX_D4B_OUTPUT="$(mktemp -d "$PWD/.local/d6d-worker-XXXXXXXX")"
for backend in d6b-codex d6c-claude; do
  for scenario in unchanged burst withdraw finish; do
    TEAMX_REMOTE_MEMBER_REAL="$backend-$scenario" go test -tags=e2e -count=1 -v ./internal/room \
      -run '^TestRemoteMemberManagedReal$' -timeout=5m
  done
done
```

- `unchanged` 在历史查询成功后直接返回。一次位置查询，无追加页，只发布 OLD。跳过历史查询的样本无法测量开销。
- `burst` 在同一次工具回包前依次提交 MID 和 NEW。第一轮不交接新增页，下一轮用独立 Call 按顺序接收两条，只发布 NEW。检查旧发送尝试及拒绝原因。
- `withdraw` 要求原执行正式读取撤回且零发布。`finish` 等无工具步骤已退出、退出回执未提交时再追加，由下一轮接收。
- `empty_update_us` 只计 WorkerLink 服务端返回空更新的处理时间，不含网络。连续两条不符合追加条件时也会返回空更新，须与无消息组分开。`confirmed_ms` 从第一条补充创建计到服务端处理完对应页的成功证明。另列原生步骤、工具、模型活动、发布和设备结清。模型活动无法代表完整网络请求次数。

D4d 的切换对照在同一线程的重启前后依次直接交付单条、强制主动读取两条、直接交付单条。另检查仅通知时自主选流，以及混合群聊和发送中断。五个真实场景都使用上面的隔离子 shell。`claude-group` 另用已配置的内置 DSH。以下受控用例无需模型。

```sh
go test -tags=integration -race -count=1 ./internal/room -run '^Test(RemoteMemberConversation|RemoteMemberV1PendingSession|RemoteMemberReadConversation|RemoteMemberProofContinuation|RemoteGroupConversation|RemoteMemberPrivateSelection|RemoteMemberPrivateRecovery)$'
# 下列命令调用真实模型
export TEAMX_INPUT_COMPARISON_CONFIG="$TEAMX_A8A_CONFIG"
for mode in d4d-switch d4d-notices claude-group claude-before-send claude-partial; do
  TEAMX_REMOTE_MEMBER_REAL="$mode" go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=15m
done
```

D4b 混合选流使用本地飞书搜索夹具和两条合成群消息。默认先读 Room，再由 Agent 选择通知。提前交付 Room 仅作对照。第一条命令使用受控执行器，第二条需要在上述 D4a 隔离子 shell 里使用相同的 CLI、授权和空 `CODEX_HOME`，会调用真实模型。需要复核原始记录时，设置 `TEAMX_D4B_OUTPUT` 指向私有绝对目录，每个样本单独保存。不要提交这些文件。

```sh
go test -tags=integration -count=1 ./internal/room -run '^Test(RemoteMemberPrivateSelection|CompletedSelectionLeavesUnreadUntilNewArrival)$'
TEAMX_REMOTE_MEMBER_REAL=d4b-pairs go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberPrivateComparison$' -timeout=30m
```

D4c 沿用 D4b 的合成订阅、隔离子 shell 和证据目录。第一条覆盖受控续办、跨页、拒绝旧回复、停止与撤权。第二条会调用真实模型，逐例重启 Worker、重开 Room，按原线程与 Claude 新会话分别核对正文、退出和发布。可将第二条的 `-run` 改为 `'^TestRemoteMemberPrivateRecoveryReal$/^claude-fresh$/^cancel$'`，只复核新会话收到撤回消息时的两种交付方式。旧线程丢失的预期结果是阻塞，Codex 不做新线程接手。

```sh
go test -tags=integration -race -count=1 -v ./internal/room -run '^TestRemoteMemberPrivateRecovery$'
TEAMX_REMOTE_MEMBER_REAL=d4c go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberPrivateRecoveryReal$' -timeout=60m
```

#### 飞书群消息只读查询

[受控查询](../internal/room/remote_member_lark_read_integration_test.go)验证分页、停用和旧游标拒绝。内置成员使用已保存的目标引用，另验原文和前后各五分钟的上下文。两者都无需真实账号或模型。

```sh
go test -tags=integration -count=1 -v ./internal/room -run '^Test(RemoteMemberLarkRead|LarkSavedTargetExactEntryRead)$'
```

**合成跨页更正，真实模型。** 以下两种模式会产生模型用量。获准后在上面的 D4a 隔离子 shell 内分别运行，每次使用独立输出目录。用例只访问本地模拟的飞书 CLI，无需飞书账号或私有样本。真实 Worker 和模型自行查群、翻页、归纳并在私信发布。

```sh
export TEAMX_D4B_OUTPUT="$(mktemp -d "$PWD/.local/member-correction-XXXXXXXX")"
TEAMX_REMOTE_MEMBER_REAL=claude-lark-read-fixture \
  go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
```

测 Codex 时改用 `codex-lark-read-fixture`。自动检查两页原文、两条 ID、正式发布和退出回执。另查输出目录中的 `room.json`，核对周五 16:00 和 18 人来自第二页，河西店东门和陈禾来自第一页，旧时间和旧名额均未沿用。若答复还复述了已作废的条件，单独记录是否符合“只写最终安排”。只通过自动检查还不能判定归纳正确。

[真实飞书查询](../internal/room/remote_member_lark_read_real_test.go)会产生模型用量。先明确获准的本人账号、群、时段、设备和模型去向。沿用上面的 D4a 隔离子 shell，每端单独运行一次。独立核对整个窗口，只选本人发送的短测试文字。在下文通知样本的私有 JSON 中，`chats`、`names` 只列一个群，`message_ids` 和 `texts` 依发送时间逐条对应。单条样本沿用 11～300 秒窗口。分页用例允许 2～5 条、11 秒至 7 天，要求每页一条。通知样本的范围不变。

```sh
export TEAMX_D4B_OUTPUT="$(mktemp -d "$PWD/.local/member-read-XXXXXXXX")"
TEAMX_REMOTE_MEMBER_REAL=claude-lark-read TEAMX_MEMBER_LARK_READ_INPUT=/absolute/private/claude.json \
  go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=5m
```

测 Codex 时改用 `codex-lark-read` 和对应的授权文件、独立输出目录。用例检查实际页、完整性、原 ID、私信发布和退出回执。另对照原文复核每条引用和结论，区分消息自述与已证实的事实。验证更正时选择前后页确有变更的窗口，核对未修改的条件仍保留。不要提交私有样本或会话记录。

#### 飞书群消息逐次确认发送与通知订阅

[飞书群消息逐次确认发送](../internal/room/remote_member_send_real_test.go)在 macOS 上先用本地 CLI 夹具运行 `go test -tags=integration ./internal/room -run '^TestRemoteMember(GroupSend|NotificationSend)$' -count=1`，不使用真实账号或模型。

要单独核对 Claude Code 2.1.132 在原会话恢复后的 MCP 注册、调用 ID 和参数，可运行以下用例。它使用真实 CLI、本地固定响应和模拟工具结果，不需要真实模型或飞书账号。

```sh
TEAMX_A8A_CLAUDE="$HOME/.local/bin/claude" go test -tags=e2e -count=1 -v ./builtin/agents/claude -run '^TestClaudeManualSendTools$'
```

真实验收会付费调用所选模型，并以本人身份向指定群发送一条文字。仅在用户分别授权模型、目标账号、群、正文、一次发送和只读核对后运行。沿用 D4a 的隔离子 shell、D4b 的私有绝对路径 `TEAMX_D4B_OUTPUT` 和本机 `/opt/homebrew/bin/lark-cli`。将 `profile`、`expected_user_id`、`group_id`、`group_name`、`body` 和 `dispatch_record` 写入私有 JSON。最后一项是本次授权独占的、尚不存在的绝对文件路径。两轮之间由用例先核对草稿。Codex 用例代入已授权的确认。Claude Code 用例还需在交互终端查看原草稿，人工单独输入 `确认发送`，其他输入均停止。保留派发文件和独立回执，出现中断时先核对原记录，不换路径重发。

只运行获准的一端。Claude Code 需设置 `TEAMX_A8A_CLAUDE` 和 `TEAMX_A8A_CONFIG`，使用 2.1.132 和已授权的 OpenCSG 模型。两端均在重开服务后独立读取原群，核对唯一匹配项与原生回执。

```sh
TEAMX_REMOTE_MEMBER_REAL=claude-lark-send TEAMX_LARK_GROUP_INPUT=/absolute/private/group.json go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=8m
```

```sh
TEAMX_REMOTE_MEMBER_REAL=codex-lark-send TEAMX_LARK_GROUP_INPUT=/absolute/private/group.json go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=8m
```

**通知触发办理**还需用户授权下文的双群采集、模型接收和本地留存。使用同一账号和获准的 Codex 版本（原验收为 0.179.0），第一群必须与发送文件逐项对应。只运行这一条独立任务。先核对两轮采集、目标群选读、另一群未读和草稿原消息，再沿用上面的确认、单次派发与重开核对。未决或失败时保留样本，不自动重跑。

```sh
TEAMX_REMOTE_MEMBER_REAL=codex-lark-notification-send TEAMX_LARK_NOTIFICATIONS_INPUT=/absolute/private/codex.json TEAMX_LARK_GROUP_INPUT=/absolute/private/group.json go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberManagedReal$' -timeout=8m
```

**[远程成员飞书群通知](../internal/room/remote_member_lark_real_test.go)**　沿用 D4a 的隔离子 shell 与 D4b 的私有证据目录。下面三种验收分别使用本地 CLI 与受控设备、本地 CLI 与真实模型、真实飞书与真实模型。只运行本次授权的后端，`claude` 和 `codex` 分开运行。真实模式不会回退到本地样本或 DSH 的历史配置。每端按顺序运行混合选读、仅通知、确认 Room 后重启、确认群消息后重启、禁用订阅。首个失败后停止该端。新会话接手未开放。测试只在隔离 Manager 中指定成员与连接，使用正式来源判断。复验时固定已授权的 CLI 版本，核对 `TEAMX_CODEX_BINARY` 实际指向该版本（原验收为 0.179.0），Claude Code 使用 2.1.132。

```sh
go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberLarkScope$'
TEAMX_REMOTE_MEMBER_REAL=lark-notifications-fixture-claude TEAMX_LARK_NOTIFICATIONS_SINGLE=1 go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberLarkReal$' -timeout=25m
TEAMX_REMOTE_MEMBER_REAL=lark-notifications-claude TEAMX_LARK_NOTIFICATIONS_INPUT=/absolute/private/claude.json go test -tags=e2e -count=1 -v ./internal/room -run '^TestRemoteMemberLarkReal$' -timeout=25m
```

- 本地夹具省略 `TEAMX_LARK_NOTIFICATIONS_SINGLE` 时用两个群。真实模式按私有 JSON 中的群列表决定范围。沿用本机 `/opt/homebrew/bin/lark-cli`，仅查询指定群。无需发送、回复、私聊或修改日常服务配置。
- 文件提供 `profile`、`brand`（`feishu`）、`app_id`、`tenant_key`、`open_id`，以及 `backend`、`model` 和 `allow_local_worker_model_and_room`。只有本人批准样本及所选去向后才设为 `true`。每个后端独立选取测试消息，禁用真实业务任务。不要把凭据放入文件。
- `chats`、`names`、`message_ids`、`texts` 为按群对应的数组。选一或两个群，每群一条可区分的单行纯文本，第一群为目标。优先使用“本次代号是 ABC123”这类专用样本，其余文本按原文核对。单群不证明跨群选择。仅本人发送的样本不证明他人消息行为。
- `start` 和 `end` 为历史 Unix 秒，窗口为 11～300 秒。将样本放入首轮搜索范围（至 `end - 10`）。混合选读和受控测试首轮每页一条。其余场景及补查至 `end` 的请求沿用正式批量大小。两轮合计必须覆盖全部样本并有重复命中，核对原生标识、归属和正文后才允许交付。
- 串行运行真实搜索。若飞书拒绝请求，保留失败轮次、是否翻页及原生错误码。确认未发生交付后，可用 `-run '^TestRemoteMemberLarkReal$/^mixed$'` 这种形式只补测未完成的场景。不要提交配置、原生记录或未脱敏日志。

在 `internal/room` 中分别运行以下 `e2e` 用例，每次指定全新的绝对目录 `TEAMX_DSH_OUTPUT`。真实模型用 `TEAMX_INPUT_COMPARISON_CONFIG` 指定已授权配置，必要时用 `TEAMX_WORK_ACCEPTANCE_DSH` 指定测试用 DSH 入口。

| 开关 | 用例 |
| --- | --- |
| `TEAMX_WORK_TASKS_REAL=1` | `TestWorkContinuationRealAgentTasks` |
| `TEAMX_WORK_CONTEXT_REAL=1` | `TestWorkContinuationRealAgentContext` |
| `TEAMX_WORK_RUNTIME_REAL=1` | `TestWorkContinuationRealRuntimeFailure` |
| `TEAMX_WORK_BROWSER=1` | `TestWorkContinuationBrowser` |

成本采样独立运行 `TEAMX_WORK_COST=1 go test -tags=integration ./internal/room -run '^TestWorkContinuation(Normal|Shared)PathCost$' -count=1`。区分原子替换次数与磁盘同步次数。该测量不含模型网络和 Session 启动。

### Codex 版本兼容性

先用下节的 `TestMemberPageSamples` 取一次样，保留 `TEAMX_PAGE_SAMPLES`。分别把 `TEAMX_D2B_CODEX` 指向基线和候选版本的原生程序，运行以下命令。固定响应探针从实际安装读取版本，允许先检查尚未准入的 CLI。核对版本日志、运行中追加、重开请求及已知丢失对照。后两条命令分别检查适配器的版本准入、实例报告与连接协议协商，以及受控 Room 行为。测试不使用真实账号或模型。

```sh
go test -tags=e2e -count=1 -v ./builtin/agents/codex -run '^TestCodex(InboxObservation|MemberPages)$'
go test -count=1 ./internal/collaboration/workerlink/... ./cmd/teamx-worker
go test -tags=integration -count=1 ./internal/room -run '^TestRemoteMember(Material.*|ProofContinuation|WorkContinuation|RunningInput|PrivateSelection|PrivateRecovery|NotificationSend|Conversation|V1PendingSession)$'
```

2026-12-29 在 macOS arm64 上对照 0.179.0 和 0.180.0。每版收件箱 15 项、实际 Room 页重放 10 项通过，包括预期复现截断的用例。另用临时测试和合成账号在收到确认后丢弃应答，分别核对直接交付与主动读取原线程复用、换代、通知原线程续读和草稿回调，每版各 5 项通过。两版都未在本轮调用真实模型或向飞书发送消息。平台授权与派发由本地 CLI 夹具独立验证。升级前结清旧工作，保持附件单独准入，不能据此推断原生线程可跨安装迁移。

实例协商回归覆盖同版本不同能力、旧报告缺少能力字段和旧 Server 严格解码。受控 Room 另验默认实例升级后旧私信保持原工具集，命名实例可接收 PNG、收发 TXT，缺少图片能力的实例仍可续办 TXT。新版本须先做原生复验，再更新适配器和 Worker 的预期矩阵。沿用已有协议时，Server 无需维护 CLI 版本表。

#### Codex 普通私信统一试验

2026-12-29，macOS arm64，Codex CLI 0.180.0。下表记录正式接入前的隔离候选。当前能力见[Codex 成员与协作 Worker](agent-runtime.zh.md#codex-成员与协作-worker)。原生试验使用合成账号、回环固定响应和本机工具回调。Room 试验使用受控 WorkerLink 执行器，保留真实调度、回执、持久化和恢复检查。两部分分别验证，未跑正式装配下的统一私信、真实模型、飞书收发或跨机部署。

| 核对项 | 结果与复验要点 |
| --- | --- |
| 交替输入 | 从文本和 PNG 分别起步，同线程交付另一种输入、内联 TXT、工作中追加的文字更正、合成通知和后续文本。逐项核对原生请求正文、图片、调用标识及接收次数。丢失文本或 PNG 确认应答时，重证原页，无重复读取。另验追加确认中断后原线程续办和纯文本换代，共 4 组通过。 |
| 注册与授权 | 原附件工具集未注册直接读取工具。只补注册时，两页图片后放弃选读通知触发了[工具声明校验](../builtin/agents/codex/inbox.go)。从建线程起固定直接读取的命名空间后，选读、放弃选读各两轮通过。保留工作阶段拒绝读取的校验。TXT 发送仅验到本机回调，未外发。 |
| 多页与历史 | 同一步连续安排两次直接交付会在首条确认后被拒绝。用已有分页机制，首条带 `More`，第二条确认后才放行，撤权时未发起工作请求。原线程的后续请求仍含历史 PNG，新线程只收到重建的文本。不能靠重放文字恢复附件。 |
| 追加后中断 | 受控执行器在首条文本、PNG 或 TXT 后追加一条纯文本更正。只保留末页摘要时，两种附件的首条核对均失败。候选分别核对首条和追加页后，三种输入各通过确认前中断、确认后中断、重启、错误调用标识和错误正文摘要五项，共 15 项。 |

**正式接入后的本机复验（2026-12-29）。** 工作树基于 `8a4963d5`，本机记录和临时探针在 `.local/codex-dm-mF3BeWVM/`。以下各层使用不同的替身，结果分开判读。

- **Room 与受控执行器。** 运行下方用例，核对旧创建请求重试、Worker 回退、原件变化、撤权、首条与追加页回执、原线程续选、纯文本换代和未知发布结果。文本、PNG 和 TXT 后追加更正分别复验上述五种中断或错证场景。多页附件和两条通知同时待处理时，首次复验在第二页遇到 `input_page_pending`（`queue.log`、`trace.log`）。首轮未提供选读，停滞检查却重试通知。现在非末页确认后仅结束本次选择，保留通知未读，末页再选读（`queue2.log`）。另用隔离探针在 PNG 确认后更改原件，续办暂停且已读位置、待办均保留。在已发布 TXT 的恢复记录中换入另一附件 ID 时，判为发布结果未知，恢复原 ID 后结清并核对下载内容（`retained.log`）。
- **原生适配器。** 真实 CLI 0.180.0、合成账号、本地固定响应。分别从文本和图片起步，复验交替输入、追加确认中断、纯文本换代（`native.log`）。原附件工具集重开线程时仍按原注册取页（`legacy.log`）。工具可见性核对实际请求中的 `additional_tools` 以及 TXT 发送、工作阶段拒绝读取的回调（`callback.log`）。早期探针误查顶层字段和沿用无图片断言的失败保存在 `verified-thread.log`、`thread.log`。
- **Room、Worker 和 CLI 回环。** 使用测试 Room 和 WorkerLink 服务端，构建实际 `teamx-worker`，通过 Go overlay 将 Codex 服务地址指向本机固定响应。四组通过，覆盖同一私信依次发送文本、PNG、TXT 并下载核对回复文件，收到 PNG 后工作中追加更正，以及 TXT、PNG 与两条合成群通知同时到达时选读一条或全不读。末两组分别剩余一条和两条未读。见 `wire.log`、`wire_update.log`、`wire_queue_yes.log`、`wire_queue_no.log`。

```sh
go test -tags=integration -count=1 ./internal/room -run '^TestRemoteMember(Material|PrivateSelection|PrivateRecovery|ProofContinuation|WorkContinuation|RunningInput|V1Pending)'
```

本次定向集成、相关竞态检查、架构测试、Web 测试和受影响包的 `go vet` 通过。全仓 `go test ./...` 未通过。`internal/app/collaboration` 和 `internal/room` 均达到默认 10 分钟上限，另有 `TestCollaborationExecutionStopWaitsForSessionAndRenews` 在 Scion 仓库校验时报 `repository_read_failed`。该用例和超时时被打断的 `TestCodeSubmissionDeliveryWorkspaceConflict`、`TestPrivateRemoteCollaboration` 单独复跑均通过。保留 `core.log`、`collaboration_cut.log` 和 `room_cut.log`，整包结果仍未确认。

固定响应只验证指定调用的交付、授权和恢复，无法证明模型会主动选择这些调用。

#### Codex 统一私信真实模型验收

2026-12-29，基于 `19da2ad5` 工作树，macOS arm64，Codex CLI 0.180.0，`gpt-6.3-astra / high`。原生 Codex 与 TeamX 分别识别同一张合成 PNG，均一次答对只出现在像素中的六位数字。TeamX 使用隔离 Room、同机 WorkerLink、实际 `teamx-worker` 和真实模型。Go overlay 只扩展[验收夹具](../internal/room/remote_member_real_test.go)，生产逻辑和模型地址保持原样。每组独立建会，自动协商 `room-materials/v2`。

| 场景 | 结果 | TeamX 执行 / 原生回合 | 原生累计 token（输入 / 其中缓存 / 输出） |
| --- | --- | --- | --- |
| 文本、PNG、TXT、请求交付文件 | 同一线程依次答对文本编号、图片数字、TXT 文件名与首尾字段，下载的 `result.txt` 与项目编号逐字节一致，无额外换行。四条消息各确认和发送一次 | 4 / 4 | 76,257 / 65,309 / 143 |
| 处理图片时追加更正 | 用户要求先核查历史。模型调用 `history_list` 后，夹具在返回查询结果前提交更正。模型用 `inbox_read` 读取一次，首条和更正分别确认，同一工作仅发布更正后的「待核」和正确数字 | 1 / 3 | 52,141 / 43,094 / 189 |
| 图片与两条合成群通知 | 图片先确认。模型只选读「发布验证群」，准确回复图片数字和该群代号。「值班验证群」仍未读，其代号未出现在原生记录中 | 1 / 3 | 43,573 / 34,570 / 181 |

三组均首轮通过，六次执行全部结清，设备名额归还。WorkerLink 未观察到被拒绝的工具调用、重复取页或重复发布。每组仅一次，追加更正使用受控时机，不能据此推断稳定性、任意时点都能本轮追加或相对旧版的成本变化。未连接真实飞书，未验证跨机或日常部署。本机原生对照、验收代码和日志保存在 `.local/dm-real-CXiiT8XR/`，其中 `native.log` 与 `live.log` 分别记录原生和 TeamX 结果。复跑会消耗模型额度。

### 普通成员长页正文

验证长页中间的撤回能否进入模型请求。使用真实进程、合成凭据和本机固定响应，无需模型账号。**用例通过也可能表示成功复现正文丢失。** 检查各行的页长、正文匹配、撤回、确认和重开结果，另查 SKIP。没有测试模型能否理解和执行。

[Room 取样](../internal/room/member_pages_e2e_test.go)通过受控 WorkerLink 执行器取普通和尖括号单条私信、五条私信、群聊五条及中英文混合二十条、运行中追加的实际编码页。群聊分别让撤回落在第一页和第二页。控制字符超长单条首读应分三段，前两段确认后游标保持不变，末段确认后能按序还原原文。远程运行中追加只允许一页，仍应在交接前失败并保留未读。随后用 [所选 Codex](../builtin/agents/codex/member_pages_e2e_test.go) 和 [Claude Code 2.1.132](../builtin/agents/claude/member_pages_e2e_test.go) 在独立目录逐页重放。核对原生证明、工作请求和关停后重开原代次的结果。Room 取样和原生重放各自确认，未覆盖完整设备链路。仅 `forced-read` 把直接交付的五条私信原页强制改走主动读取，预期仍会丢失撤回。

```sh
(
  set -eu
  mkdir -p .local
  out=$(mktemp -d "$PWD/.local/member-pages-XXXXXXXX")
  export TEAMX_PAGE_SAMPLES="$out/pages"
  go test -race -tags=e2e -count=1 -v ./internal/room -run '^TestMemberPageSamples$'
  TEAMX_D2B_CODEX="$HOME/.codex/packages/app-server-daemon/current/bin/codex" \
  TEAMX_A8A_CLAUDE="$HOME/.local/bin/claude" \
    go test -race -tags=e2e -count=1 -v ./builtin/agents/{codex,claude} -run '^Test(Codex|Claude)MemberPages$'
)
```

DSH 先按[服务夹具说明](../scripts/agent_running_input_probe/README.zh.md#l2-服务验收)准备锁定依赖和 Node。下列命令各跑八例，对照 MCP 和 CLI。检查 `report.json` 中的 `pending` 与 `read_through`，逐页证据在输出目录和相邻的 `.driver/test.log`。普通和尖括号单条、五条分两页都应保留原文。检查运行中追加的第二页撤回及重开请求。控制字符超长单条在首读和追加时都应分三次读取，第二段含撤回。重开并读取一条追问后，游标应分别为 2、3。

```sh
mkdir -p .local
out=$(mktemp -d "$PWD/.local/dsh-pages-XXXXXXXX")
for mode in service cli; do
  TEAMX_RUNNING_INPUT_PAGES=1 node scripts/agent_running_input_probe/service.mjs "$mode" "$out/$mode"
done
```

#### 主动读取的输出预算

三端保留默认配置。Room 纯文本主动读取以 **40,000 B** 为单页预算，统计完整页 JSON 的 UTF-8 字节，包括元数据和必要转义。CLI 另加末尾换行。直接交付按原选路单独验证。用 `go test ./internal/room -run '^TestRoom(TextPageBudgetAndContinuation|TextSegmentsRequireOrderedReceipts|PartialMessageCannotAuthorizeReplacementSession|OversizedMessageStopsBeforeHandoff|RejectsMismatchedRenderedPage|ReplyWaitsForCompleteInput)$'` 验证受控小预算、跨段撤回与 UTF-8 字符边界、段间重开、错序与缺证拒绝、换代保护。

各端在下表所列版本上分别测量。隔离探针通过调整填充长度定位边界，常规用例保留有余量的成功样本和已知超限样本。升级后应重新测量。

| 环境 | 默认配置下的相邻样本 | 仅供对照的候选 |
| --- | --- | --- |
| Codex 0.179.0 | 48,000 B 全文，48,001 B 已改写，48,100 B 缺撤回 | `tool_output_token_limit=16000` 时 76,800 B 全文，76,801 B 已改写 |
| Claude Code 2.1.132 | 50,000 个 UTF-16 单元全文，再多一个即转文件 | `MAX_MCP_OUTPUT_TOKENS=37500` 仍转文件，未测得独立 token 上限 |
| DSH 0.2.3-alpha.4 | 单文本块最多实测 49,984 个 UTF-16 单元，CLI 正文少一个 | `spill-policy.maxInlineTokens=16000` 时分别为 63,984 和 63,983 个单元 |

复测时用相同元数据和中段撤回，调节两侧填充，在边界前后逐个单位检查。分别用英文、中文、跨两个 UTF-16 单元的字符和必须转义的控制字符复核计量。逐调用比对原页、原生正文、工作和重开请求。即使撤回仍在，只要正文有替换就计为不完整。配置候选仅在隔离环境对照，不写入日常运行目录。

## Scion 协作界面

多任务任务／成员视图、原问题答复、控制／并发、手机／键盘及最终交付使用显式启用的确定性 Chromium 验收：

```sh
TEAMX_COLLABORATION_UI_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR="$PWD/.local/c4b-ui-evidence" \
go test -race ./internal/room -run '^TestCollaborationUI' -count=1 -timeout=6m
```

模型及任务源为受控组件；原 HTTP／Room／成员／输入和 Runner owner 保留实际路径。`multi-report.json`、截图与日志关联同一协作、任务和 Assignment。不开启开关时浏览器跳过，不能计为通过。真实模型与 Hub 另行验收。


### 协作房间安全删除

人工／来源的原 end→delete、catalog 容量／schema、暂停责任释放、断开与重启恢复以及普通删除回归使用 `TestCollaborationSourceDelete`、`TestCollaborationDeletionCatalog` 和 `TestManagedDeletion`，按 integration／race 入口执行。显式 Chromium 入口为 `TEAMX_COLLABORATION_DELETION_BROWSER=1 go test -tags=e2e ./internal/room -run '^TestCollaborationDeletionBrowser$' -count=1 -v -timeout=4m`，需要 `NODE_PATH="$PWD/packaging/verifier/node_modules"`。桌面和手机视口使用隔离服务／实际 UI，模型与平台响应受控。

删除后只读查询、旧 launch 重放、重启和跨来源／Space 隔离使用 `TestCollaborationDeletedLaunch` 与 `TestCollaborationDeletionLaunch`；Chromium 同时检查两个标签页及重载。真实模型使用 `TestCollaborationLifecycleRealDSH`（`e2e`），真实平台责任释放使用 `TestCollaborationLifecycleRealPlatform`（`e2e,collaboration_real`），均须显式独立配置、输出和开关。
