# 原对话结束协作 P1

日期：2026-12-10。范围：[生命周期方案](../COLLABORATION-CONVERSATION-LIFECYCLE-PLAN.zh.md)的 P1；P2 删除与 P3 删除后查询／防重放／真实组合验收尚未实施。

## 使用与授权

原对话的 Agent 先查询准确 launch，再提交结束：

```sh
teamx collaboration launch-status --id ORIGINAL_LAUNCH_ID
teamx collaboration end --id STABLE_END_ID --revision CONTROL_REVISION --input - <<'JSON'
{"source_seq":42,"launch_id":"ORIGINAL_LAUNCH_ID","target":{"room_id":"LINKED_ROOM_ID","room_instance":"EXACT_INSTANCE"}}
JSON
```

`source_seq` 是原发起人明确要求结束的新消息，须晚于启动消息。后端核验当前 execution credential／来源 ServiceInfo／Membership、非 worker 身份、原 launch 来源、完整目标身份、两条真实人类消息及可见性；已有 control.Initiator 时还核对原作者。creating、初始化损坏及未结清的 Workspace 操作沿现有人工处理入口，不恢复创建事务。

只新增 `/v1/collaboration/source-end`。CLI 不接受无关 `--room`、`--assignment`、`--source-seq` 或正文中的 human caller／替代 action。模型判断明确自然语言意图；询问能力、暂停和多个不明目标不构成结束授权。CLI help、Agent guide 与 usage skill 已同步这些约束。

## 原 owner 与持久证据

人工与来源校验后进入同一 control 业务函数。原 control receipt 附最小来源上下文：来源成员、原 CLI 操作 ID、launch ID、新消息序号、真实人类作者及规范化请求摘要；不保存消息正文、凭据或第二份生命周期状态。service epoch 每次重新校验，不进入跨重启的语义摘要。

受理仍先持久保存 Ended／Paused／DispatchPaused／Pending，随后通过原 Lead settlement、Runner.Stop 和成员退役结清。请求断开不取消已受理的控制执行。结束 join 已进入的 dispatcher iteration 后读取 journal；新成员准备不能跨越已保存的结束门槛，原有已受理成员事务仍可沿原操作恢复。无 runtime 时沿原 Room settlement 检查，不把 service 缺失当作结清证明。

仅 end／stop_task 的终止循环改用 CanArchive 决定是否跳过；legacy submitted 经原 Stop 显式 ReleaseSubmission，暂停责任也经 Stop 释放。pause／continue 继续使用 CodingEnded；普通 Close 的暂停责任保留语义不变。已可归档执行不重复完成／释放，未知写入及 code-policy 的原保护不放宽。

`launch-status` 只读原 control：`end_pending` 与 `ended` 分开，只有原 end receipt Done、Pending 为空才投影已结清。`end.operation_id` 是实际 control 回执引用，`end.source_operation_id` 是原 END CLI ID，`end.expected_revision` 是首次 revision；`control.revision` 提供新请求的控制依据（缺文件时仍为 1）。结束保留 Room 与历史，不代表未完成原生任务已完成。

丢响应或重启后，查询仍使用原 **launch ID**／启动消息序号，重试使用原 **END CLI ID、正文和首次 revision**。同 ID 改正文／revision 拒绝；来源操作不能移到另一个目标。人工仍可通过原 control 回执续接，保留来源证明，不依赖原来源消息仍存在。未知原生释放先由原人工 reconcile 只读核对，来源重试不重放未知写入。

## 验证

新增核心回执结构校验及 `integration || e2e` 的来源链路测试，复用现有认证 CLI、Scion 适配／本地原生进程、Room／MemberAgent／Runner 与重启夹具。平台响应和模型为受控组件，未访问真实 Hub。

```sh
go test -race -tags=integration ./internal/room \
  -run '^TestCollaborationSourceEnd' -count=1 -timeout=5m
make test-race TEST_PACKAGES=./internal/room \
  TEST_RUN='TestCollaborationSourceEnd|TestCollaborationLifecycle|TestCollaborationLaunchStatus|TestCollaborationDispatch|TestCollaborationConversation'
make test TEST_PACKAGES='./internal/app/collaboration/... ./internal/architecture ./internal/platform/tool'
node --test internal/web/tests/web_app_test.mjs internal/web/tests/web_collaboration_navigation_test.mjs
make test-e2e-check TEST_PACKAGES=./internal/room
```

覆盖同来源成功、执行绑定伪造／旧身份／错误目标／其他人类消息拒绝、严格 CLI 输入、同 ID 重试和改意图冲突、只结束保留历史、真实回合结清前保持 pending、断开继续、暂停／submitted 释放恰好一次、已完成无重复释放、pending end 重启后原 ID 续接及未知释放不重放。查询／已完成重试核对文件内容、mtime、目录和原生调用未变化。

结果：

| 检查 | 结果 |
| --- | --- |
| P1 来源结束及回执校验，race | 7 个测试组及其子场景通过；错误目标路径、未知释放及同 ID 改到另一个真实关联 Room 的最终补查通过 |
| 来源／生命周期／launch-status／派发／原对话定向 race | 通过，约 147 秒 |
| collaboration 应用层、codeapi／taskapi、architecture | 核心与全仓所含 race 均通过 |
| 两项 Web 测试文件 | 247 项通过，无跳过 |
| Room e2e 编译检查 | 通过；仅编译，不计为浏览器／模型验收 |
| `go vet ./internal/room`、`git diff --check` | 通过 |
| 全仓 race | 相关应用层与架构包通过；出现下述无关失败后，按用户要求停止剩余 Room 全包检查，聚焦 P1；不计为全仓通过 |
| `go vet ./...` | 未通过：Scion／Lark 适配及测试中已有外部类型的位置式结构字面量告警 |

全仓核心入口中的 `TestPlatformSkillScenarioCoverage` 因现有共享 `platforms/SKILL.md` 混入 Scion 专属说明而失败；P1 未修改该文件。全仓 race 也出现同一失败，并出现 `TestVersionCachePreservesPartialProcessOwnership` 的进程清理 deadline exceeded；后者隔离 race 重跑通过。没有把这些结果计作全仓通过，也没有修改无关平台指引或 DSH 清理逻辑。用户明确要求聚焦重点相关功能后，停止其余全仓长回归；P1 核心验收已完成。

## 交付边界

本轮没有 source-delete、删除 catalog 回执或删除后防重放，也没有真实模型意图区分、真实平台责任释放、浏览器组合、归档或部署验收。Mac 与 Linux 日常服务均未升级到本轮代码；未操作现有 Room 或认领。
