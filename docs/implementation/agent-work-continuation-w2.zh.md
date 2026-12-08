# Agent 中断工作续办 W2：精确读取与低负担上下文

日期：2026-12-08。源码基线：`8ecf954d8e575cba867a72ddb5febc0c77e85c51` 的工作区，包含 W1a／W1b 和原有未提交改动。对应[主方案 14.3 节](../AGENT-WORK-CONTINUATION-PLAN.zh.md#143-w2精确读取与低负担上下文)，前置安全证据继续复用 [W1a](agent-work-continuation-w1a.zh.md) 和 [W1b](agent-work-continuation-w1b.zh.md)。

本批完成准确 History、合并上下文与真实 Agent 小样本验证。产品调度仍不创建恢复工作；测试驱动先按原 owner 绑定工作和 running checkpoint，再使用生产 inputSession／Prompt 接点。本批没有启用自动续办、迁移、切换日常服务或写入真实业务平台；自动调度、故障换代和采用条件留给 W3a–W4。

## 读取与预算

- `history_recovery.go` 从已验证正式交付页构建本执行的固定准确集合。候选不变成已读证据；后续追加材料不替换已签发视图。签发不创建活跃 query、不预扣调用或图像额度，不持久化 cursor／正文副本。
- 本执行的已签发描述最多 `historyCallLimit`（1024）项，只接受实际签发且签名／工具／选择／offset 一致的入口。描述不随五分钟闲置 TTL 或四个 query 的淘汰消失；目录、正文入口及续页均可按需重建。描述容量耗尽返回原 `history_budget`，不伪装成完整目录结束。
- 恢复目录仍用 `streams`／`next_cursor`。每行一个推荐 `read_cursor`，`material_count` 是该流的准确证据数；来源、账号和对象标签保留。普通 `stream_ref` 仍读取原流的最新保存窗口，没有变成隐式工作子集。恢复默认目录 10 行、正文 20 条，调用 cursor 时不添加 limit。
- 同一执行中，同调用 ID 的参数摘要检查、调用上限、文本／图像额度都留在原 History owner。缓存失效后的重建保守再次计费，不返还任何额度；同一尚在缓存的调用重放不重复下载／计费，但仍复查权限。不同调用 ID 重放沿原规则计费。传输撤销清除旧结果／入口，重新签发仍沿用原执行累计预算。
- 合法回收早于材料的无关前缀时，只将恢复查询重新绑定到当前可读 publication。逐一核对原位置仍属于同一可见流、provider／partition／grant，保留固定 Through 与准确位置。普通 History 原有 snapshot／cursor 过期规则不变；缺失或失权不回退到 latest。
- 原查询 pin、图像下载、位置标记、缺图原因、帧预算和输出前账号检查继续复用。回收边界变化时丢弃旧图像访问范围并重新准备；这也不返还额度。缓存命中和重建都在输出前复查成员执行、工作仍有效、持久停止意愿、grant 和原材料访问证据。

## 一份相关上下文

新增 `dsh_work_context.go`，由 `dsh_host.go` 在 inputSession 建立之后供给。工作续办每次都有标记和当前入口，不受通用 `recoverySupplied` 抑制；该分支替代通用恢复包，并不另供给无关 Calendar 待办。

- 同 Session 不固定重供最近 20 条消息和全局 25 项事项，也不重复原请求预览。新 Session 提供有界的已保存原人类请求和准确正文入口；不猜测没有保存的目标或私有思考。
- 首屏最多 10 个流，保留完整目录入口、原输入入口、证据总数和省略数量。预算裁剪按完整记录省略预览／进度／目录行，保留续办标记、入口、新人类输入标记和覆盖说明。目录按需分页，不要求扫描或清空。
- 业务事实仅由准确输入位置的已有对象关联，或已有动作／问题与 Room 消息的关联选入。相关事项包括已保存的成功／unknown 动作编号和状态、已关联的人类答复；未关联的全局未完成事项不进入新任务上下文。读取不创建关联、不补答复、不改原业务 owner。
- 待交付的人类正文单独标记，并给出当前模式的正式 Inbox 入口：HTTP MCP 的 `inbox_read {"stream_ref":"..."}`，或 CLI 的 `"$TEAMX_CLI" inbox read --stream REF`。工程只报告存在待交付输入，指示含义由 Agent 正式读取后判断。
- guide 和 History 工具 usage 对齐：已有事实足够就继续；仅按原 ID 补查影响下一步的缺证据，缺 ID 才 list。明确保留实时版本要求、显式回执查询和 unknown 门禁；新授权动作不新增历史回执预查，也不例行重新请示。删除了将“confirm consumption once”交给模型的表述。

上述上下文只是已提交证据和读取入口，不构成新的调度、授权、消费或任务完成依据。

## 工程验证

| 测试 | 行为出口 |
| --- | --- |
| `TestHistoryRecoveryFixedViewDirectoryAndContext` | 13 个流、首屏省略与完整目录续页；签发零 query／零扣额；同轮实际追加正式输入后原视图不变；HTTP／CLI 新人类入口、预算裁剪和原请求保留。 |
| `TestHistoryRecoverySurvivesUnrelatedPrefixReclamation` | Room 与私有材料之外的旧前缀实际回收，再经 TTL 重建准确正文与续页；普通查询仍过期。 |
| `TestHistoryRecoveryReplayImagesAndRevocation` | 真正 History MCP 输出的图像位置／重放；同 ID 参数冲突、TTL 重建计费、跨调用图像耗尽、缓存输出前账号拒绝、传输撤销与重新签发后不续额。 |
| `TestHistoryRecoverySharedIdentityAndGrant` | 已确认共享材料跨测试执行准确读取；另一成员不能使用 cursor，原成员撤销 grant 后缓存结果也拒绝。 |
| `TestHistoryRecoveryStopAndDescriptorBounds` | 描述固定上限；关闭回执尚未形成时，原持久停止意愿已阻止恢复输出。 |
| `TestHistoryRecoveryRechecksStopAfterImagePreparation` | 图像下载期间注入持久停止意愿，输出前拒绝整份结果，不回退预算、不改原材料与消费。 |
| `TestHistoryRecoveryOnlyRelatedSavedBusinessFacts` | 复用原 action／followup 流程实际提交成功动作和人类答复；恢复仅提供相关事实，原保存树不变，无输入关联时不供给全局事项。 |
| `TestHistoryRecoveryBeforeFirstDeliveryUsesNormalInbox` | 首次读取前失败没有伪造历史证据，提供普通正式 Inbox 入口，零误消费。 |
| `TestWorkContinuationDSHPromptUsesOneWorkContextEveryAttempt` | 原 DSH backend／prepareTurn 路径多次供给单一工作上下文；不调用通用恢复包，后续同 Session 不再提供原请求预览，也不供给无关 Calendar 待办。 |

W1a 的六流／非连续页／四 query 淘汰／TTL 入口与续页重建、旧执行 cursor 拒绝、成功窗口只补关闭，W1b 的三类正文保护／附件／停止／损坏／容量边界继续复用。普通 History、图像、共享 grant、输入协议及 Session／控制回归一并运行，没有重建这些夹具。

验证命令：

```sh
go test ./internal/room \
  -run '^Test(History|DSHRecovery|WorkContinuation)' -count=1 -timeout=3m

go test -race -tags=integration ./internal/room \
  -run '^Test(WorkContinuation|History|DSHRecovery|RoomInputClearProtects|SharedInboxConsumedMemberRelease|UserStop)' \
  -count=1 -timeout=4m

go test -race ./internal/room \
  -run '^Test(HistoryRecovery|WorkContinuationDSHPrompt)' -count=1 -timeout=2m

go test ./internal/room \
  -run '^Test(Input(Calls|Tools|Normal|Receipt|MCP).*|Unified(DSH|Room|Event).*|SessionRecovery.*|AutomaticRotation.*|.*UserStop.*|StopReasonsAndFaults.*|MemberAgent.*|SharedInbox.*)' \
  -count=1 -timeout=4m

go test ./internal/inputstream ./internal/agent/dsh ./internal/calendar \
  -count=1 -timeout=4m
```

上述工程检查通过；最后新增的 Prompt 接入和输出前停止窗口另经第三条 race 命令通过。完整 Room 包沿用 W1b 已记录的四项平台能力断言／超时限制，本批没有将定向回归等同为全包通过。成本、完整模型矩阵及采用仍留 W4。

## 真实 Agent 小样本

`TestWorkContinuationRealAgentContext` 使用本机配置的真实 DSH／ACP 和 `deepseek-v4.1-flash-1017`，在临时 Room／独立 Session 数据中运行，工具连接生产 History／Inbox MCP。正式读取与失败绑定由隔离驱动完成；并未声称发生真实运行时故障或自动换代。

| 样本 | 结果 |
| --- | --- |
| 同一真实 Session 已有原请求和足够证据 | 续办零工具调用，直接得出原结果，没有固定读取／回执／重新授权链。 |
| 全新真实 Session 缺关键通知证据，目录混有无关 MR | 直接使用相关流的 `read_cursor`，仅一次 `history_read`；未重新读取完整供给的原请求、扫描目录、读取无关流或落到更新的 latest；准确恢复原 token。 |

初轮发现新 Session 先回看已完整提供的请求，再读取必要通知。保留该失败证据，明确提示“已有请求细节足够时不为确认范围／授权重读”后复验通过。两种用法在最终源码再次以 race 运行，断言实际工具名及参数、原保存树不变和输出结果，没有用模型自报替代轨迹。

原始 Prompt、结果和调用轨迹保存在本地 `.local/work-continuation-w2-real-20261208-{01,02,final}/report.json`，不提交。真实业务平台请求／写入为零；“无需重复发布／重新授权”仅是这两个只读小样本的观察，完整业务／副作用行为矩阵仍由 W4 收口。

### e2e 编译限制与复验

直接 `-tags=e2e` 编译遇到原平台测试旧字段：`member_notifications_real_test.go` 的 Lark Config 类型，以及 `platform_notification_selection_real_test.go`／`platform_settings_gitlab_dsh_real_test.go` 的 `GitLab`／`GitLabConfig`。本批没有修改这些测试或对应平台字段。

为运行本批真实样本，Go overlay 仅从编译集合排除以下无关测试及其依赖用例，实际工作区文件保持原样：

```text
member_notifications_real_test.go
platform_notification_selection_real_test.go
platform_member_scion_real_test.go
platform_settings_dsh_real_test.go
platform_settings_gitlab_dsh_real_test.go
notification_owner_real_test.go
shared_inbox_real_test.go
```

复验时创建本地空文件 `excluded_test.go`，内容为 `package room`；Go overlay 的 `Replace` 将上述七个文件的绝对路径映射到该空文件。保留本批样本、真实 DSH 工具和全部生产实现。最终运行命令（路径按本机调整，输出目录必须尚不存在）：

```sh
TEAMX_WORK_CONTEXT_REAL=1 \
TEAMX_INPUT_COMPARISON_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_OUTPUT="$PWD/.local/work-continuation-w2-real-FRESH" \
go test -race -overlay=.local/work-continuation-w2-build/overlay.json \
  -tags=e2e ./internal/room -run '^TestWorkContinuationRealAgentContext$' \
  -count=1 -timeout=7m -v
```

这份证据支持 W2 的隔离读取与理解出口，不表示整个 e2e 套件通过，也不表示日常服务已采用。
