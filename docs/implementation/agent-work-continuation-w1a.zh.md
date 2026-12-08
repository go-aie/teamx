# Agent 中断工作续办 W1a：隔离最小链路

日期：2026-12-08。源码基线：`8ecf954d8e575cba867a72ddb5febc0c77e85c51` 的工作区。对应[主方案 14.1 节](../AGENT-WORK-CONTINUATION-PLAN.zh.md#141-w1a最小链路与关键可行性)。

本批实现可复用的内部接缝，由测试装配驱动。MemberAgent 尚不创建恢复记录、不自动续办；没有新增用户开关、人工续办入口或 Agent 工具。结论只覆盖 W1a，不能用于日常服务采用。

## 实现

- `work_continuation.go`：成员输入 owner 串行保存 `agents/<membership>/continuation.json`。记录版本、成员身份、修订与 checksum，固定起始 execution／Room 和私有输入边界；保留一个 WorkID、当前 execution、准确页与原生证明。内部上限为 256 页、4096 个去重定位、1 MiB。
- `TurnRecord`：增加 `work_id`、`work_generation`、`end_kind`。旧回合无关联时保持原行为；本批只接受跟踪回合的正常 `end_turn`，其他终止分类留后续批次接入。
- 正式 Room／私有页：原协议 Reserve 后、准备正文与 Handoff 前保存准确页引用。候选引用不表示消费；框架确认、Room 的 Confirm／SettleOwned、私有 Confirm／Receive 仍使用原协议。相同页重试不重复保存。
- 原 `SaveAgent` owner 操作：在旧 Attempts 被替换前保存已 settled 且满足 receipt 要求的原证明、结果摘要与准确位置；终态成功持久化后才关闭记录。关闭只留小回执，不积累材料历史。失败保留记录，新测试执行通过原输入屏障后才能绑定同根。
- `history_recovery.go`：从已验证页签发当前执行的目录 cursor。每行给出可直接传给原 `history_read` 的 `read_cursor`，页内仅含精确 Locations 的去重集合。目录与正文继续用原 `cursor` 参数，无 schema 变更。
- 恢复 cursor：一个当前执行内的有界描述保存集合、范围和随机签名密钥，按需生成查询；不预建每个流的 query。TTL／四 query 缓存淘汰只清理查询结果，恢复位置可由签名 cursor 重建。正文、图像准备、输出前检查和调用／字节预算都走原 History 管线。普通 History 的过期规则不变；传输撤销会丢弃恢复描述，不返还预算。

`prepareContinuation`、`continuationHistoryCursor`、`reconcileContinuation` 都是内部接缝。当前只有测试调用前两者创建工作／签发入口；产品调度和恢复上下文尚未接线。`work_context` owner 操作不全量刷新输入投影，也不决定回合或业务成败。

## 可重复成本基线

先在新增行为前运行基线，再在相同夹具下比较未跟踪／跟踪路径。夹具为 unified-input Room 普通文本与本地已保存 GitLab 通知，每页一条，包含框架正式确认；不请求网络。

| 路径 | 正式读取 owner 操作 | 正式读取快照提交 | 终态 owner 操作 | 终态快照提交 |
| --- | ---: | ---: | ---: | ---: |
| 原 Room 文本 | 23 | 8 | 1 | 2 |
| 原私有通知 | 25 | 9 | 1 | 2 |
| 隔离跟踪 Room 文本 | 25 | 9 | 1 | 4 |
| 隔离跟踪私有通知 | 27 | 10 | 1 | 4 |

正式读取的 Room 基线为 `input-state.json` 六次、原页结果一次、`room.json` 一次；私有路径为 input state 六次、页结果／source association／consumption 各一次。跟踪路径多一次候选引用提交；读取及框架确认重入各多一次 owner 操作，第二次去重不写盘。

终态原路径是 Seal 与 `agent.json` 各一次；跟踪路径在同一次 owner 操作内多保存原验证依据与关闭回执。创建恢复记录、保存 running checkpoint、绑定新执行和 Session 初始化不包含在这张按读取／终态分段的表中。不是完整回合延迟、fsync 次数、正文日志字节或部署吞吐测量；W4 仍需完整成本验收。

基线由 `TestWorkContinuationBaseline` 固定断言 owner 操作和已成功原子替换的快照数量；日志按文件列出提交。不跟踪的路径不会创建 continuation 文件。

## 行为证据

| 测试 | 已验证出口 |
| --- | --- |
| `TestWorkContinuationReadFailureNewExecution` | Room 两页＋私有两页经原框架确认后消费为空，再注入失败。新 generation／turn 的 Begin 清空旧 Attempts，但 WorkID、精确页和证明仍在；目录／正文准确取回原输入，后来输入不混入，History 不写消费或关联。旧执行 cursor 拒绝复用，正常终态关闭同根。 |
| `TestHistoryRecoveryEvictionTTLAndBudget` | 六个私有流，各含同一分区内不连续的两个定位；目录及正文分页正确。签发不预建 query，缓存保持四个。淘汰后续页、TTL 后首入口和目录可重建；重建不续额，预算耗尽返回原 `history_budget`。用途不符、签名修改及已撤销 cursor 被拒绝。 |
| `TestWorkContinuationSuccessCheckpointReconciliation` | 成功 checkpoint 已落盘，关闭替换处注入 unknown commit。原 Store 保持冻结；重开真实存储后，新的测试准入只补关闭并拒绝重跑，再次对账不写盘。未创建后续输入执行。 |
| `TestWorkContinuationCandidateDoesNotProveDelivery` | Handoff 后未收到框架确认，候选无交付证明，Room 消费不变；失败后尝试绑定新执行仍受原 `input_page_pending` 屏障限制。 |
| `TestWorkContinuationSaveFailurePreventsHandoff` | 引用替换失败时没有输出、正文结果或 Handoff，消费不前进，Store 沿原 unknown-commit 规则冻结。 |
| `TestWorkContinuationPreparedExecutionRejectsOldSuccess` | 新绑定已提交但 running checkpoint 尚未写入，旧 execution 的成功不能关闭当前工作，保留绑定与材料。 |

成功窗口中的“未重跑”是隔离准入拒绝创建新输入执行的证据；本批没有调用模型，不能表述为真实 Session／进程验收。

## 验证命令

```sh
go test ./internal/room \
  -run '^Test(WorkContinuation|HistoryRecoveryEviction)' -count=1 -v -timeout=3m

go test ./internal/inputstream ./internal/agent/dsh ./internal/room ./internal/calendar \
  -count=1 -timeout=4m

go test ./internal/room \
  -run '^Test(WorkContinuation|History|Input(Calls|Tools|Normal|Receipt|MCP).*|Unified(DSH|Room|Event).*|SessionRecovery.*|AutomaticRotation.*|.*UserStop.*|StopReasonsAndFaults.*)' \
  -count=1 -timeout=4m

go test -race ./internal/room \
  -run '^Test(WorkContinuation|History|UnifiedDSH.*|UnifiedRoom.*|UnifiedEvent.*|.*InputReceipt.*|.*UserStop.*)' \
  -count=1 -timeout=4m
```

实际结果：W1a 行为出口、History／输入确认／Session 恢复等上述定向回归与 race 检查通过；`internal/inputstream`、`internal/agent/dsh`、`internal/calendar` 默认包测试通过。真实模型／DSH 进程／平台等 opt-in 验收未启用，跳过不计为对应真实验收通过。

完整 `internal/room` 包**未通过**：出现以下三项既有失败，并在 4 分钟达到包级超时，不能把该次执行算作完整回归。三项均用 Go overlay 将本批修改文件还原至 HEAD、清空本批新增 Go 文件后独立复现，未改动工作区其他文件：

- `TestSharedCapacityAndHelpAreEffectiveCapabilities`：帮助文本中已有 Gmail 平台／工具声明，原断言未适配。
- `TestInputStorageUsesStaticSourceAssembly`：静态来源装配已含四个平台，原数量／字段断言未适配。
- `TestUnifiedUnusedProviderDoesNotExpandBaseInformation`：新增夹具 provider 后实际为五个，原断言固定为四个。

这些原测试保持原样；本批的通过结论以隔离行为出口与相关定向回归为依据，不声明整仓测试全绿。

## 后续边界

- W1b：跨重启的三类正文／附件保护、共享页证明、回收竞争、损坏与容量完整矩阵、空闲准确停止及状态投影。本批记录本身**尚不叠加正文 GC 保护**，不能据此承诺长期保留。
- W2：完整目录展示、图像／grant／撤权／多调用身份与传输组合、合并恢复上下文、真实 Agent 使用及指引。缓存丢失后的重复调用目前保守重复计费，不返还额度；完整重放合同在 W2 收口。
- W3a／W3b：原调度器自动唤醒、有限次数与退避、用户控制、真实故障 Session 换代与进程结清、Calendar 边界及服务重启组合。
- W4：完整真实行为、容量和成本验收、兼容与采用准备。当前未部署、未迁移日常数据、未运行真实模型或平台副作用验收。
