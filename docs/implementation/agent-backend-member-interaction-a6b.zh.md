# A6b · 同一设备上的多个 Codex 实例

2026-12-24 · [主方案第 4 节](../AGENT-BACKEND-MEMBER-INTERACTION-PLAN.zh.md#4-a6b--同一设备上的多个运行时)的工作区候选。macOS arm64，Worker 协议 1，Codex 0.179.0。同机回环，临时设备目录、合成任务和一个已授权的 ChatGPT 登录。未更改日常服务、用户配置或外部平台数据。

## 使用和恢复

[配置示例](../scion.zh.md#同一设备使用多个-codex-实例)可选。先升级 Server 再升级 Worker。只用单实例时沿用原命令、配对、目录和请求摘要。启用清单后，登录和程序来源在设备上配置，普通预检不调用模型。未列出、暂停或预检失败的实例不接新工作。空清单保留对旧操作的核对能力。

- [Worker](../../cmd/teamx-worker/instances.go) 在每个实例的私有目录绑定首次连接预检通过的账号指纹。命名目录按稳定 ID 划分，再按原成员或 Assignment 隔离。实例内的安装与原生会话检查沿用 [A6a](agent-backend-member-interaction-a6a.zh.md)。本次两项均沿用本机登录来源。
- [协议](../../internal/collaboration/workerlink/runtimes.go)单独协商 `runtimes/v1`。预检并行，各自上报状态和模型来源，不传安装路径、登录文件或账号指纹。命名任务在领取、工具事件、退出和恢复时核对实例。未结清的命名操作会阻止不支持实例的旧 Worker 接管。
- [Room](../../internal/room/collaboration_remote_worker.go) 按用户、Space 和设备核对授权。用户选择及协作确认区分实例，名额按物理设备合计。相同设备内的合格目标按 ID 排序，用已占名额在并行派发时分配目标。恢复整批任务前先核对全部原实例和设备余量。同一成员或任务的互斥跨实例生效。
- 更换登录、安装或配置前先安全暂停并结清。出现异常时停止新派发，保留能识别新记录的两端和原设备私有目录，按原操作及请求摘要核对。命名目标恢复原 ID、登录和安装。旧单实例恢复无清单配置。不要把旧目录移给新实例或直接降级读取新记录。

## 兼容性与受控测试

在临时目录分别用 `c243c4c7` 和工作区的 WorkerLink 代码编译探针。Server 和 Connector 分进程，经回环 TLS 使用合成授权与受控执行器，检查领取、结果和完成记录。

| Server | Worker | 无清单 | 命名任务 |
| --- | --- | --- | --- |
| 旧 | 旧 | 通过 | 无此能力 |
| 旧 | 新 | 通过 | 拒绝，容量为 0 |
| 新 | 旧 | 通过 | 无此能力，另有未结清命名任务时拒绝接管的测试 |
| 新 | 新 | 通过 | 通过 |

第一次新旧探针中的命名请求缺少 Assignment、模型和强度，收到授权拒绝。补齐探针字段后重跑全表通过。协议测试另覆盖错误实例领取及退出、摘要不匹配、登录失败、暂停、移除、降限和 Server 重启。换账号拒绝用合成指纹验证。

跨 Room 用例覆盖最后一个名额的双向竞争、暂停释放、整批恢复失败无临时预留。混合房间受控用例核对两个同设备实例的路由、发言身份、输入游标和恢复边界。

Chromium 验证协作启动卡和私信选择。桌面和手机宽度下能区分等待名额与登录失效，同设备勾选两个实例仍只计算一次并发上限。私信使用受控设备状态，协作使用测试设备和受控平台。Web 自动化 1305 项通过。

方案指定的 Worker、WorkerLink、Room 定向用例和架构测试通过。额外的 `go test -count=1 ./internal/room` 在 10 分钟时超时，正在执行 `TestGitLabConnectBrowserAndAccountBoundaries/wrong_actor`。超时前 `TestPublicAccountQueryAccessNormalEntrypoints` 的受控 CLI 查询返回 HTTP 500。两个用例单独合跑一次、再用 `-count=3` 复跑均通过。未确定 500 的原因，整包回归未通过。

## 真实 Codex

两轮独立运行均通过。两套配置都采用 `gpt-6.1-sol`，`personal` 为 low，`work` 为 medium，强度为配置值。只在隔离目录使用同一登录，未验证两个真实账号、跨机或 Claude Code。下表记录加强重启和线程断言后的第二轮。

| 私信 | 线程摘要前缀 | 首问发布 / 结清（毫秒） | Worker 重启后发布 / 结清（毫秒） |
| --- | --- | ---: | ---: |
| personal | `99ff8b14` | 18962 / 20804 | 11177 / 13194 |
| work | `10985168` | 17670 / 19592 | 19348 / 21833 |

[私信夹具](../../internal/room/remote_member_real_test.go)准备配对记录，设备上限为 1。两个私信分别记住合成代号，重启同一 Worker 后在原线程答对各自的代号。四轮的 `claim`、`page`、`proof`、`send`、`finish` 各 4 次，退出后均无临时登录副本。第一轮整组 103.62 秒，第二轮 100.04 秒。第一轮 personal 首问和续问发布 / 结清分别为 26599 / 28054、27016 / 29134 毫秒，work 为 15773 / 17877、13689 / 16419 毫秒。第一轮按重启后答对代号及事件次数核对，第二轮增加连接版本、线程和临时登录副本断言。

[并行协作](../../internal/room/collaboration_remote_worker_real_test.go)使用回环 TLS 和测试仓库授权，任务来源、Lead 和协作工具响应受控。实际 Worker 上限为 2。ALPHA、BETA 并行写出正确文件，线程摘要前缀分别为 `1a53b7d3`、`12f8e4a3`。进程、工作区和临时登录副本独立，满载时不能继续派发。ALPHA 原线程续办写出 REVISED，BETA 退出后新派 GAMMA 成功，全部退出后占用归零。第一轮整组 112.36 秒，第二轮 110.91 秒。按 ALPHA、BETA、REVISED、GAMMA 排列，首轮 Worker 耗时 31.525、30.808、29.581、37.860 秒，第二轮为 31.022、30.055、34.107、30.302 秒。两组样本不足以判断长期稳定性。原生工具、提示词和输入消费协议未变，本次没有做原生速度对照。

## 真实 DSH 与 Codex 混合房间

2026-12-24，基于 `b84e79f8` 的工作区候选，[A9a 混合房间复验](../../internal/room/remote_member_real_test.go)以 `group-instances` 模式运行一次通过，用例耗时 45.00 秒。两个 Codex 实例均通过预检。夹具用 `personal` 私信成员身份预占设备唯一名额，实际调用模型的是房间内的 Alice（内置 DSH）和 Bob（`work` Codex）。

用户只发一条消息。Alice 在设备满载时发出合成代号，此时 Bob 处于 `device_wait`，保留两条未读，执行 ID 和会话回合数均为 0。释放名额后，Bob 自动回复代号加 `-OK`。两人各发言一次，作者和顺序正确，最终均已完成且未读归零。Worker 的 `claim`、`page`、`proof`、`send`、`finish` 各一次。

## 复验入口

```sh
go test -race -count=1 ./builtin/agents/codex ./cmd/teamx-worker ./internal/collaboration/workerlink/... ./internal/architecture
go test -race -count=1 ./internal/room -run '^Test(Remote|DirectConversationAssistant|PrivateRemote|Worker|Codex|PrivateWorker)'
node --test internal/web/tests/web*_test.mjs
TEAMX_DM_BROWSER=1 TEAMX_COLLABORATION_UI_BROWSER=1 go test -count=1 -tags=e2e ./internal/room -run '^(TestDirectConversationBrowser|TestCollaborationStartupCardBrowser)$/^default$'
```

以下命令会使用本机登录并消耗真实模型额度，需先确认范围。

```sh
dir=$(mktemp -d)
go build -o "$dir/teamx-worker" ./cmd/teamx-worker
TEAMX_A6B_WORKER="$dir/teamx-worker" TEAMX_REMOTE_MEMBER_REAL=instances \
  go test -count=1 -v -tags=e2e ./internal/room -run '^TestRemote(MultiRuntimeCodex|MemberManagedReal)$'

# 混合房间单独运行，用例自行构建 Worker，另需可用的 DSH 模型配置。
TEAMX_REMOTE_MEMBER_REAL=group-instances TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" \
  go test -count=1 -tags=e2e -timeout=9m -v ./internal/room -run '^TestRemoteMemberManagedReal$'
```
