# 协作状态事实 P1

日期：2026-12-10。对应[协作执行与 UI 改进方案](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)的 P1；不包含 P2a／P2b 的能力准备、问题扩展和验收写入，也不包含 P3／P4 的界面和拓扑。

## 读模型与归属

`internal/app/collaboration/task_progress.go` 的 `ProjectProgress` 是无副作用投影。Room 从原 Definition、成员 journal、Execution 快照、公共问题回执、成员 actor 的有界只读 Inspect 和原派发缓存装配输入；`/v1/collaboration/view` 与 Lead 专用的 `/v1/collaboration/overview` 返回同一 `progress` 合同。浏览器原有呈现本期不变，后续 P3 消费此合同。

- `tasks[].task_ref` 使用 provider／instance／scope／native_id 完整身份。当前 Assignment、Worker Membership 和历史执行顺序来自原 journal；有两个未归档责任时返回 `identity_conflict`，没有被默认选中的当前 Assignment。只读允许解释该冲突，其余校验和所有写入继续严格拒绝。
- `stage` 表达业务阶段，`runtime_state` 单独表达执行者 running／queued／idle／retired／unknown。没有可检查的运行时或 Inspect 超时时保留 unknown，不启动服务或推断为空闲。`running` 按未归档的准确 Worker Membership 去重统计，包括发生任务责任冲突的实际运行者；`runtime_complete=false` 表示计数仍有未知成员，不把续期或占用名额算为模型运行。
- `native` 保留原生状态、claimed、checkpoint、handoff 与观察时间；`delivery` 标记保存 ID、commit、重复复核的原 Assignment、版本存在性及作者报告的测试证据类型。`Verification` 不等于独立测试。旧完成记录标记 `legacy_completed`，不补造新 acceptance。
- `reasons[]`、`next` 给出有界分类、影响、责任人和准确目标。未完成依赖保留直接 TaskRef；可直接定位到前置任务负责人／操作员时复用其下一步。历史错误只放历史，不变成当前执行故障；没有细分续期记录时只说明 execution_error。
- `questions` 只关联原 owner 与已经公开的问题回执；不读取到投影中的定向同伴正文。`pending_answers` 与 `operator_items` 分开，普通待负责人验收不算待用户答复，同一负责人工具缺口不会被多个任务重复计数。Lead 原问题扩展仍属 P2a。
- `counts` 按叶任务阶段互斥统计，Epic／父容器不计入 `total`；`occupied` 沿用所有未归档 Assignment。完整范围未知时 `freshness.complete=false`；缺少原生事实、尚不能判断叶任务或容器的项单列 `unclassified`，不编造叶任务总数，也不把已知子集当作整体完成。

`freshness` 与 `dispatch_freshness` 分开保留 scope／ready 来源时间、完整性、陈旧和分类错误；`basis` 保留 Room instance、journal／control／execution 的独立 revision 和各观察时间，不提供伪全局 revision。必要来源缺失、陈旧、双责任、外部重新打开或本地／原生矛盾均不能制造完成结论。所有写入仍由原 owner 重新准入。

## 既有派发与工具事实

`CandidatesExplained` 与原 `Candidates` 共用一次候选判断；原派发循环保留本轮 native ready／未 ready、占用、停止、原生 claimed、scope 拒绝、并发名额、拒绝冷却和依赖版本核验结果。每次新 scope 先使旧 ready 解释失效。暂停、未启用和停止优先于旧 ready；读取接口不做额外任务源调用。

Room 的工具检查只读指定 Lead Membership、所选工具类型、Platform ID／Version／Generation 和 disabled 记录。它区分缺失、停用、不匹配和未知，给出成员平台配置目标；不获取凭据、不调用 Prepare、不验证远端永久可用性，也不在旧房间自动启用工具。

新任务定向补充采用完整 TaskRef 的摘要来源引用。旧裸编号引用只有在冻结 scope 唯一确定完整身份时才读取／恢复原消息回执；不迁移历史消息，也不放宽跨目标重试。

## 验证

纯投影覆盖八任务、同 commit 双执行、历史错误、当前交付、空闲／排队、准确完成与外部完成、重新打开、未知写入、暂停、结清、双责任、不同 scope 同编号、陈旧 ready、范围截断、外部依赖及原问题归属。

Room 集成覆盖：无运行时的八任务 API 读取；真实成员 actor 空闲且交付待验收时，human view 与认证 Lead overview 判定一致；worker 不能读取这两个投影；缺失／停用／旧 Membership／账号或 generation 不匹配的工具事实；读取不启动服务、启用工具、修改原执行／journal 或额外读原生任务源。双责任可以读取且写入被拒绝。

复跑命令：

```sh
go test -race ./internal/app/collaboration/... -count=1 -timeout=2m

go test -race ./internal/room \
  -run '^TestCollaboration(Progress|UIProjection|UIMultiProjection|ConversationOverview|Dispatch)' \
  -count=1 -timeout=4m

go test ./internal/room -run '^TestCollaboration' -count=1 -timeout=10m
```

本轮结果：应用层全包 race 通过；Room 状态／UI 投影／overview／派发定向 race 通过，最终原问题同次读取及旧消息回执补验通过；完整协作回归 87 项通过、两个浏览器 opt-in 用例跳过（415.892s）。`TestScopedHelp|TestUsageSkill` 的 integration race，以及 Scion 平台、Scion 应用贡献、architecture 全包检查均通过。`git diff --check` 通过。

本期不运行真实 Lead 模型、真实 Scion 或浏览器组合验收，不将组件结果计为 P5。没有新增 Web 资源或持久格式，无需资源生成及数据迁移。
