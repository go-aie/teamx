# P2.4 普通对话多轮修订与启动

2026-12-21，macOS，基于 `922035cc` 和本地 P2.2 至 P2.4 工作区。来源为原用户与建稿成员的私信。普通 Room 仍只向原用户投影私有卡片，未向其他成员开放草稿读写。未部署日常服务。

## 运行时 Agent 需要判断什么

- 从用户原话区分新建、另建、追问、试改、保存和明确启动。用户指定了平台任务时沿用原链接。仓库不明时先确认。
- [发送时绑定](../../internal/room/task_plan_request.go)确定目标和版本。原私信已有草稿启动只需本次启动消息和已确认仓库，目标分支沿用原启动协议。声明了版本时必须匹配。建稿同时启动或普通 Room 启动仍用建稿回执。
- 本机 DSH 在本轮只有一个明确人类请求时，`collaboration tasks open` 可以省略消息序号。多个请求必须明确指定。修改时在副本上操作，按返回的命令保存。保存、恢复和放弃保留明确请求依据，重试不会自动切换到新消息。启动仍由原用户确认，旧版确认不能启动新版。
- [公共指引](../../internal/room/prompts/agent-guide.md)保留入口和意图边界。命令和示例在[局部帮助](../../internal/room/task_sets_cli.go)，由会话角色和实际副本能力决定显示范围。无新增模型工具或私信常驻段落。公共指引文件从基线 31,864 字节变成 31,740 字节。该数值不含工具结果、Skill 和动态上下文。

## 验证范围

[组件](../../internal/room/task_sets_test.go)验证切回原计划、拒绝错误版本或任务集、单条请求推导、多条请求拒绝、重试、附件、恢复和旁观者隔离。启动卡仍以原消息、原用户和发布版本为准。[Scion 适配器](../../internal/app/builtinplatforms/scion/code_independent.go)拒绝把 Issue 地址当成嵌套仓库。任务库、适配器、架构、Web、Room 定向竞态和 CLI 帮助测试通过。Web Node 测试 1300 项通过。

[受控 Chromium](../../internal/room/testdata/task_sets_browser.cjs)使用普通 Room、受控成员和模拟仓库。两个窗口属于同一用户。v2 保存后丢弃响应，读取并核对原字节。拒绝 v1 启动，取消 v2，再通过 HTTP 并发发布 v3。一个窗口继续读 v2，另一个保留未保存的输入，拒绝切换或发生写冲突都不会清空。新请求生成 v3 启动卡，再从原计划定位卡片、确认和查看进展。冒用另一用户身份的请求收到 403 且不含私有内容。独立账号的两个真实登录会话未验证。

目录测试三次耗时 10.31、10.17、10.33 秒，启动测试三次耗时 13.06、13.28、19.07 秒。选中任务时记录到一次完整 view，8,007 字节。调整消息入口后两项复测通过，耗时 11.43 和 14.53 秒。

## 真实模型与操作成本

[多轮测试](../../internal/room/task_plan_dsh_real_test.go)使用本机 DSH、默认模型 `deepseek-v4.1-flash-1017`、临时项目、统一 Inbox、生产 CLI 与原生文件工具。夹具只提供受控 Scion 代码能力，关闭平台工具。由测试模拟用户点击、目标执行成员和并发人工修改。真实 Agent 负责来源私信，测试直接核对协作进展。没有真实平台写入，也没有单独运行真实 Backend 配受控模型。

九轮输入依次为建《导出报表》v1、只读追问依赖和验收原文、改中文表头 v2、申请启动后取消、另建《校对》、切回导出并另发 v2 启动请求、改双语表头 v3、重新申请启动、修改《校对》时遇到并发写入。测试逐字节比对任务包，核对旧卡失效、非原用户拒绝、实际启动消息、版本摘要、仓库、分支、进展任务、冲突后保留副本，以及历史版本和临时项目未变。

统计每个结束的工具调用一次。失败含非正常状态和输出中可见的非零退出码，包含主动注入的并发冲突。一个 shell 调用可能执行多条命令或自行处理退出码。字节为人类输入及诊断记录中的工具输入输出之和，部分长帮助被截断。未计完整模型上下文或供应商 token。耗时包含会话初始化。未完成样本只统计实际执行部分。

| 组合 | 第几次 | 完成轮数 | 工具调用 | 失败 | 字节 | 截断 | 秒 | 结果 |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| 显式传序号 | 1 | 2 | 7 | 2 | 4,752 | 0 | 23.79 | 追问使用旧序号，无可见回答 |
| 显式传序号 | 2 | 9 | 45 | 0 | 39,897 | 2 | 93.13 | 通过 |
| 显式传序号 | 3 | 9 | 41 | 7 | 32,252 | 1 | 90.84 | 通过，追问、保存后重读和冲突后有失败调用 |
| 支持单条自动定位 | 1 | 9 | 39 | 2 | 30,650 | 2 | 100.44 | 通过，追问误用后恢复 |
| 支持单条自动定位 | 2 | 2 | 6 | 2 | 4,264 | 0 | 13.91 | 建稿后追问无可见回答 |
| 支持单条自动定位 | 3 | 9 | 38 | 2 | 27,267 | 1 | 75.81 | 通过，建稿期间误用 open 后恢复 |

两组使用相同的九轮输入，均为三次中两次通过。后组还调整了局部帮助和仓库校验时机。成功样本调用数较少，不能据此认定自动定位单独带来了改善。第二次追问只有一次工具调用，没有发出可见回复。缺少可见回复时，系统无法可靠推断模型希望公开哪些内容，不能自动公开私有输出。

早期压力样例在取消后立即原样重发同一条启动消息。加长指引后仍有两次在启动卡之外重复发言。缩短后的三次分别为验收标准写进正文、完整通过（48 次工具调用，32,443 字节）、追问未回复。再给打开结果增加回复提示后，三次分别停在重新申请启动、追问和重新申请启动。上述重复输入与表中明确切回后再申请的场景分开统计。保留对原意、隐私和授权的判断，避免继续叠加通用操作步骤。

### P1 与已有平台路径回归

[既有来源私信测试](../../internal/room/collaboration_launch_dsh_real_test.go)直接提供已读的人类消息和序号，使用同一默认模型、真实 DSH、生产 CLI 与模拟 Scion 子进程和 HTTP。各组均通过三次，无工具失败。下表的字节仅含诊断中的工具输入输出。单轮夹具不经过完整多轮的 Inbox 消费，不与上表直接相减。

| 请求 | 工具次数 | 工具字节 | 耗时（秒） |
|---|---|---|---|
| 仅建稿 | 3、3、2 | 2,905、2,473、1,835 | 10.75、9.30、7.50 |
| 已有任务分析 | 2、2、2 | 2,168、2,042、2,208 | 7.72、7.85、7.96 |
| 已有任务关联 | 2、2、2 | 566、563、590 | 6.47、6.83、6.32 |
| 已有任务启动卡 | 3、2、2 | 6,060、5,264、5,224 | 9.99、7.90、7.59 |

启动卡每次各有一条工具记录被截断。平台任务没有改建为内置草稿。另测 Chromium 已有链接路径三次通过，耗时 3.86、3.50、3.60 秒。

## 复现

在仓库根目录执行。真实模型测试使用本地配置，最后一项使用全新的临时输出目录。多轮测试中任何一次失败都会让整组命令返回失败。

```sh
go test ./internal/app/localtasks ./internal/app/builtinplatforms/scion ./internal/architecture ./internal/web
go test -race ./internal/room -run '^Test(BuiltinCollaborationRoom|DirectTaskPlanOpen|TaskSetsEmptyCatalog|SourceTaskLink|TaskLinkLifecycle|TaskLinkStartupAndHistory|ScopedHelpDoesNotAccessServiceOrCredentials|DSHAdapterIsolationMetadataAndPrivateOutput|CollaborationLaunch.*|CollaborationStdinHelpExamplesThroughAuthenticatedCLI)$' -count=1 -timeout=6m
node --test internal/web/tests/web*_test.mjs
TEAMX_TASK_SETS_BROWSER=1 go test -tags=e2e ./internal/room -run '^Test(BuiltinStartup|TaskSets|TaskLink)Browser$' -count=3 -timeout=6m -v
TEAMX_TASK_PLAN_CONFIG="$PWD/.teamx/config.toml" go test -tags=e2e ./internal/room -run '^TestTaskPlanRealDSH$' -count=3 -timeout=36m -v
TEAMX_COLLABORATION_LAUNCH_MODEL_CONFIG="$PWD/.teamx/config.toml" TEAMX_COLLABORATION_LAUNCH_OUTPUT="$(mktemp -d)/output" go test -tags=e2e ./internal/room -run '^TestCollaborationLaunchRealDSH$/^(draft|card|link|analysis)$' -count=1 -timeout=30m -v
```
