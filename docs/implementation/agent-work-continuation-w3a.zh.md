# Agent 中断工作续办 W3a：同 Session 自动续办

日期：2026-12-08。源码基线：`8ecf954d8e575cba867a72ddb5febc0c77e85c51` 的工作区，包含 W1a／W1b／W2 和原有未提交改动。对应[主方案 14.4 节](../AGENT-WORK-CONTINUATION-PLAN.zh.md#144-w3a同-session-自动续办)。本批接入成员调度，使用临时 Room、生产 DSH 适配器和受控组件验证；未切换日常服务、调用真实模型或写入业务平台。

## 实现与准入

- unified-input 成员的输入驱动回合，在预留原回合预算后、保存 running checkpoint 和打开 Session 前，经原输入 owner 建立 WorkID。续办绑定同一根及准确 execution；Calendar-only 不预建记录。已有记录期间，同成员的其他输入和到期工作不能绕过续办准入。
- `workReady`／`continuationReady` 接入原 `ready`、scheduler 名额、Granted 和 StartGranted；Pending=0 仍可唤醒。名额后重新核对成员、原用户意愿、材料状态与原业务 unknown 门禁。使用原维护 timer，不新增任务队列或用户配置开关。
- 本批自动准入要求原 Session 对象仍存在、generation 一致、旧回合已结清且有准确终态。仅结构化 `max_tokens`／`max_turn_requests` 获得健康 Session 的故障暂停豁免。错误树若另含存储、协议、清理或 disabled 原因，不获得豁免。暂停取消后的 interrupted 记录，仅在原 backend 确认纯取消结清、终态记录 `cancelled` 时，才能在用户恢复且原门禁通过后继续；夹带硬错误的 interrupted 不取得这项准入。
- `TurnRecord.EndKind` 保存结构化限额／拒绝原因；正常 `end_turn` 与 `refusal` 按同根同执行关闭。正常成功不因记录残留而自行再执行；旧成功窗口继续复用 W1a 对账验证。
- 工作记录持久保存 `auto_resume_attempts`、`next_at`。第一次续办前等待 15 秒，之后分别等待 1 分钟、5 分钟；最多额外三次，在再次进入 Session.Run 前持久预留。首次 Open 失败且尚未建立 input execution 时，也能保存失败终态、保留根，工作 Prompt 次数保持零。
- 输入、新页、普通恢复和内部重试不重置工作预算。原人类启用入口或显式 Retry 可授予新一轮有限尝试，持久保存 `retry_grants`／`last_retry_at`。内部普通 run 仅恢复启用意愿，不重置次数；业务未知、权限和未结清门禁仍然生效。

本批只自动使用健康的原 Session。没有 Session 对象、故障 Session、未解决门禁、退避或次数耗尽时，不为该根提前申请替代 Session，也不让后来输入另起一根。故障换代、正常阈值轮换后的继续、服务重启自动恢复仍在 W3b 完成组合接入与验收。

## 控制与上下文

- 沿原 collaboration enabled 意愿处理暂停；无论等待还是运行中暂停，限额终止回调都不能重新启用成员。暂停并取消保留材料和同一根，恢复后仍计原有限次数。
- 活跃执行继续使用 execution_id 停止；终态按持久人类停止意愿关闭，不把普通 pause 当成 stop。空闲续办继续使用 work_id＋expected_revision；仍打开的 Session 经异步 owned close 结清，原 backend 再检查准确 generation，之后提交停止回执／释放保护。清理期间保留工作所有权和停止意愿，重复请求不发起另一份停止。
- owned close 之后如有新的合法输入，适配器仅通过原 resume／配置检查惰性打开同 generation；停止本身不启动模型、不换代、不启用成员。真实进程与跨重启组合仍需 W3b。
- 状态提供次数、deadline、耗尽原因和原阻塞诊断；原停止按钮在空闲、暂停、耗尽时仍可用。耗尽且没有未读输入时，原“启用”入口仍可授予有限重试。
- W2 的合并上下文和精确 History 原样复用；已正常交付的限额终止保留同 Session 已供给事实，避免重复原请求预览。初始正常回合不预建恢复 cursor。后来的人类输入仅标记存在，并提供原正式 Inbox 入口；示例验证先读取该输入再收尾。

## 工程验证

| 新测试 | 行为出口 |
| --- | --- |
| `TestWorkContinuationSchedulerEmptyInboxAndSuccess` | 实际正式读取并确认至零未读；无新消息定时再入原 Session；WorkID／generation 不变，正常成功关闭且不自激。 |
| `TestWorkContinuationSchedulerBeforeFirstRead` | 首次正式读取之前限额终止；同根自动再入后使用普通 Inbox，无伪造历史材料。 |
| `TestWorkContinuationSchedulerBudgetNewInputAndExplicitRetry` | 三次持久预留和退避；新消息不能续额或另起根；人类启用授予有限新额度并保存审计；新人类上下文入口和正式读取。 |
| `TestWorkContinuationSchedulerPauseAndStops` | 自动等待期间暂停／恢复；活跃与空闲精确停止；空闲停止异步结清；重复停止不产生新执行，停止后不复活。 |
| `TestWorkContinuationSchedulerRefusalAndHardFailure` | refusal 关闭且不规避；仅相同错误文字、joined 存储错误、disabled 均不获得自动续办豁免，新消息也不绕过。 |
| `TestWorkContinuationSchedulerPauseCancelsAndGate` | pause＋cancel 保留记录；恢复启用不绕过 unknown gate，门禁解除后同根有限继续。 |
| `TestWorkContinuationSchedulerCancelledHardErrorRemainsBlocked` | 取消夹带存储错误时，普通恢复也不将 interrupted 当成健康可复用。 |
| `TestWorkContinuationSchedulerReservationFailureNeverPrompts` | 预留写入注入提交失败后冻结；模型未获得额外调用，不创建替代 Session。 |
| `TestWorkContinuationPreparedOpenFailureRetainsZeroPromptBudget` | Open 失败且无 input execution，失败终态及材料根仍持久有效，工作次数保持零。 |
| Web `exhausted input work exposes finite retry without unread messages` | 零未读、额度耗尽时显示原启用／停止入口，点击只请求原控制 API。 |

继续复用 W1a／W1b／W2 的准确材料、共享保护、成功窗口、停止重开、损坏、容量和 History 预算测试；没有重建这些夹具。

验证命令与结果：

```sh
go test -race ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecovery|DSHRecovery|MemberAgent|UnifiedDSH|UserStop)' \
  -count=1 -timeout=4m

go test -tags=integration ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecovery|Input(Calls|Tools|Normal|Receipt|MCP).*|Unified(DSH|Room|Event).*|SessionRecovery.*|AutomaticRotation.*|.*UserStop.*|StopReasonsAndFaults.*|MemberAgent.*|SharedInbox.*)' \
  -count=1 -timeout=4m

go test -race -tags=integration ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecovery|.*UserStop.*|MemberAgent|UnifiedDSH|SessionRecovery|AutomaticRotation|DSH.*)' \
  -count=1 -timeout=4m

go test ./internal/inputstream ./internal/agent/dsh ./internal/calendar \
  -count=1 -timeout=4m

node --test internal/web/tests/web_app_test.mjs
```

上述定向工程、integration、race 与相邻组件检查通过；Web 全文件 228 项通过，`git diff --check` 通过。最终 race 还包含正常取消与夹带硬错误取消的区分、首次读取前自动续办和全部 DSH 适配器回归。

本批报告定向工程、integration 和 race 结果，不等同整个 Room 包或 e2e 套件通过。W2 已记录的真实模型小样本继续作为前置证据；本批受控组件不冒充真实 ACP 故障、平台副作用或进程结清验收。正常路径成本、完整模型矩阵和日常采用条件仍由 W4 收口。
