# Agent 执行中输入 L2：群聊与完整边界

日期：2026-12-09。对应[运行中输入方案](../AGENT-RUNNING-INPUT-PLAN.zh.md)的 L2。沿用 L1 的同一接口、两个 hook、执行绑定和正式输入管线；本阶段覆盖群聊、CLI、续办／Calendar、分页／图片、成员替换、generation 更换及重启／安全升级。日常运行服务未升级，生产打包锁未调整；最终安装和 Linux SRT 采用留 L3。

## 实现与边界修正

L1 已按身份为每个成员独立查询，不以 mention 筛选，也已具备 CLI 提示入口。本阶段验证并复用这些路径，没有新增任务分派、接收人队列、消费格式、调度规则或用户开关。

唯一生产修正是在更新响应生成后再次调用原执行身份检查，覆盖查询期间成员被移除、Session 或 turn 被替换的窗口。检查保持只读、可取消，不借用正式输入 lease；已读与在途响应的竞争仍允许一次有界过时提醒，未增加消费确认。组件用例在最后检查点撤销身份，断言不能返回更新。

新增隔离服务验收及可复跑入口，复用 L1 的持久 Session 证据与默认模型凭据读取。群聊使用已有 parallel 调度配置让两个成员同时运行；测试同步屏障分别释放 A／B，不能将串行运行误当成共享会话中的同时提醒。CLI 直接复用 L1 服务夹具，只切换 Inbox 模式和真实 bash 工具的正式调用。

## 独立证据

实际运行时仍为 L0 固定的 npm `@deepseek-ai/dsh@0.2.3-alpha.4`、Node `26.13.1`，本机 macOS ARM64 native。真实模型使用现有默认配置 `deepseek-v4.1-flash-1017`；仅在隔离 Room 发验收结果，无外部平台写入。

| 场景 | 核对结果 |
| --- | --- |
| 只 @开发 A，评审 B 同时执行 | A／B 均获知并正式读取；A 计算并只发布一次 `DEV_RESULT=42`，B 保持原只读任务且不公开回复 |
| 无 @ 的共同纠偏 | A／B 均正式读取，私有结果包含 `SCOPE=ANALYZE_ONLY`；没有公开消息或修改 |
| 只 @人类的背景，接着无 @ 的开发新任务 | 一次合并到最新位置；A 只发布一次 `TASK_RESULT=42`，B 阅读共享上下文但不代办或回复 |
| A 先读、B 仍在模型请求中 | A 的 ReadThrough 不推进 B；B 稍后在原 turn 内独立获知并正式消费 |
| 两成员各持有未结束的旧页，随后 burst | 各自先完成原固定范围，再读取新范围；成员 after_seq 和 ReadThrough 均独立 |
| CLI pre-step 与结束前补查 | 分别为 3／4 次模型请求、两次正式 received、一条持久提醒；ReadThrough=2，均只有一个 TeamX／DSH turn |
| CLI 查询 503／超时 | 原任务正常完成，无提醒或额外步骤；1000 ms 检查预算有界，不后台重试 |
| CLI 结束补查后才提交 | 原 turn 结束，原调度创建第二个 turn 正式读取；没有提示或 reopen |
| CLI max-tokens／received 失败 | 保留原 failed 和证明门禁；前者不注入、后者仅一次模型请求且 ReadThrough=0 |
| 工作续办期间追加纠偏 | 提醒不修改 WorkID／续办次数／原页证据；正式读取将补充关联到同一工作，原恢复与完成流程结清 |
| Calendar-only 收到新用户输入 | 查询不创建工作；正式读取时按原混合回合规则建立关联，Calendar 原 claim／结果／发布 owner 不变 |
| 待交付图片和分页 | 提醒不下载图片、预留页或刷新图像／读取额度；正式交付仍执行缓存授权复核和原 received 门禁 |
| 成员移除后以相同 AgentID 重新加入 | 旧 token 拒绝；新 MembershipID 从原准入位置开始，能观察后续用户更新，不继承旧执行 |
| generation／turn 替换 | 未撤销的旧执行也不能跨 generation 查询；新绑定固定新 start_seq，独立观察后续用户输入，未消费原未读 |
| 实际安装包旧 Session 与服务重启 | 旧合同 Session 先正常结清，真实服务识别不兼容并安全轮换；旧 backend.json 字节不变，原输入被读取。再次重启保留新 generation、已读、暂停和新未读，旧 input token 经 HTTP 返回 401 |

真实群聊核对的是实际 Room 发布记录和工具调用，不能用模型自述代替。每例每人只出现一个 TeamX turn、一个 DSH turn start/end 和一条正常持久化提醒；各自正式 read/received 次数及查询耗时见原始报告。普通私有结果不当作公开回复。对模型可见的提示仍无任务正文或新授权。

最终真实群聊计数如下。原页读取与原结束答复已发生两次请求，括号为收到补充后的新增请求；正式读取包含原页和新范围。每人 received 均为 2 次，持久提醒均为 1 条。

| 场景 | A／B 模型请求（新增） | A／B 更新查询 | A／B 正式读取 | 公开发布 A／B |
| --- | --- | --- | --- | --- |
| 只 @A | 5（+3）／4（+2） | 7／6 | 2／2 | 1／0 |
| 共同纠偏 | 4（+2）／4（+2） | 6／6 | 2／2 | 0／0 |
| 人类背景＋新任务 | 5（+3）／4（+2） | 7／6 | 2／2 | 1／0 |

查询在本机通常约 0.5–2 ms（handler 耗时，含身份复核，不含模型时间）；不解释为 Linux 性能。CLI 无响应路径仍为三个检查点累计约 3 s，与 L1 的每次 1000 ms 总预算一致。

## 证据位置与复跑

最终原始报告均在本地，不纳入版本控制：

- `.local/agent-running-input-l2-group-final/report.json`：确定性双成员服务闭环。
- `.local/agent-running-input-l2-group-real-final-04/report.json`：真实群聊行为及工具调用。
- `.local/agent-running-input-l2-cli-final/report.json`：CLI 七条路径。
- `.local/agent-running-input-l2-upgrade-final-02/report.json`：实际 DSH 安全升级及服务重启。

各报告的 `.driver` 同级目录保存安装摘要、Go 参数、编译排除清单和日志。失败尝试保留在其他隔离目录；未将失败或中止报告视为通过。早期夹具曾未配置并行调度、遗漏 bash 的必填 description，以及对合法只读历史查询／shell 引号形式限制过严，均仅修正验收夹具；未放宽生产身份或消费规则。

复跑使用[服务验收入口](../../scripts/agent_running_input_probe/README.zh.md#l2-服务验收)。本次重新执行 `go test -tags=e2e ./internal/room -run '^$'` 确认普通 e2e 编译仍失败，日志为 `.local/agent-running-input-l2-e2e-compile.log`：`member_notifications_real_test.go` 的通知配置类型及 `platform_notification_selection_real_test.go` 的旧 GitLab 字段未对齐。当前全量 e2e 的无关字段漂移与 L1 相同；runner 用 Go overlay 编入全部普通测试源码及三个相关进程用例，不修改生产代码。该闭包通过不代表全量 e2e suite 可编译，Linux 与最终产物未在此阶段验收。

## 定向回归

- Node 输入桥合同：14 项通过，包含双成员 after_seq 隔离、CLI 提示和原消费证明。
- `go test ./internal/agent/dsh ./internal/agent/srt -count=1 -timeout=2m`：通过，包含桥接字节指纹变化、未结清拒绝替换和结清后安全轮换。
- `go test -race ./internal/room -run '^TestInputUpdates|^TestWorkContinuationRecoveryPreservesCalendarResults$|^TestUnifiedRoomFormalImagesShareBudgetAndRecheckCachedAuthority$' -count=1 -timeout=90s`：通过。最终日志为 `.local/agent-running-input-l2-race-final-02.log`。
- 原 `TestInputUpgradeRotatesSettledDSHContract` 服务集成回归通过；保留原当前合同、恢复上下文和旧证据，未放宽 CheckResumeConfig。
- Room 受影响前缀回归 202 项主用例通过（含子用例），记录 `.local/agent-running-input-l2-regression.jsonl`。此轮之后新增的 generation／重新加入断言另由上述最终 race 覆盖。

前缀命令：

```sh
go test -json ./internal/room \
  -run '^(TestInputUpdates|TestUnified|TestInputStream|TestMCP|TestMemberAgent|TestDSH|TestWorkContinuation|TestCalendar|TestRotation|TestAutomaticRotation)' \
  -skip '^(TestUnifiedUnusedProviderDoesNotExpandBaseInformation|TestUnifiedMCPAuthenticationOutputAndTerminalBarrier)$' \
  -count=1 -timeout=5m
```

两项排除为 L1 已在未加入该功能的基线重现的已有失败，理由与证据见 [L1 记录](agent-running-input-l1.zh.md)。本阶段没有为通过验收修改它们，也未运行全仓测试。
