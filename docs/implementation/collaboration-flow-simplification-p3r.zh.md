# P3r 原操作恢复与阻塞处理

2026-12-12。范围见[方案 §6.4](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#64-p3r-原操作恢复与阻塞处理)。验证使用工作区中的 P3a.1 和 P3a.2 实现。新流程仍限内部测试。

## 原操作由谁恢复

| 已保存事实 | 下一步 |
| --- | --- |
| planned，尚未写入 | 重启沿用 Recover 的保留暂停，原控制 continue 复查通过后才可推进。已有 I/O 在途时等待。服务沿用原 ID、请求、交付摘要和独立结论。旧 strict 仍由原 Lead 使用原 finish ID 和请求体恢复。 |
| pending 或结果未知 | 原 operator reconcile 只读核对确切请求。核对尚无结论时保留阻塞，不从当前任务状态推断原操作成功。 |
| 原生明确拒绝 | 交接和收尾回执保留失败阶段和分类。检查原责任、Review 或合入事实，不从定时调度重发。 |
| 原生已完成，本地结清失败 | 保留原生完成回执。再次核对原生结果、目标包含关系和原 Session 后才结清。核对失败或缺少结清证据时继续占用名额。 |

[AdvanceCode](../../internal/app/collaboration/code_advance.go) 复用原 dispatcher 和可取消的 I/O 槽。[交接](../../internal/app/collaboration/code_transition.go)和[收尾](../../internal/app/collaboration/code_completion.go)仍分别拥有写前检查和持久回执。恢复与首次执行共用 P3a 的入口。没有新增调度器、公开写入参数或流程版本。

## 观察与提醒

- 保留 Room 的单步时间预算和平台内部读取预算。服务交接前、Review 刷新及收尾验证遇到暂时不可用时，每轮最多进入一次原步骤。连续三轮失败后保存 RecoveryFailure，交原控制核对。轮次计数留在 Runner，成功读取或恢复检查通过后清零。没有给原生写入增加重试。
- 过期观察不能证明候选已变。新鲜观察确认候选变化时，Lead 检查差异，必要时正式返工。仅目标输入变化时，重验依赖目标的检查。写前因目标输入变化中止的服务交接，只在保存新 ready 后才让原未写入回执失效。
- [Room 指引](../../internal/room/collaboration_execution_guidance.go)区分原 Lead 恢复、服务等待和 operator 核对。阻塞提醒沿用 attention_required，按原业务事实去重。旧发布请求仍可从 Scion 帮助找到 publish，新的交付沿用 submit_delivery。

## 验证边界

[核心故障测试](../../internal/app/collaboration/code_operation_recovery_test.go)使用隔离 Git、受控原生接口和落盘后的 Runner 重建，核对原请求、原责任、写入次数、归档与恢复控制。[Room 测试](../../internal/room/collaboration_operation_recovery_test.go)核对指引和提醒去重。真实 DSH 与 Scion／Hub 组合留待 P3n 汇合后的扩展验收。本阶段没有迁移协作或升级日常服务。

核心与 Room 定向 race 已通过，包含旧 strict 与服务请求的重启恢复、在途等待、响应丢失、结清失败、未知结果核对、目标输入复验、控制和提醒去重。架构检查及 Scion 的平台、工作区和内置适配包测试通过。回归期间发现收尾测试夹具切换版本时与维护协程并发读写，已在 Runner 锁内完成夹具切换并复测。
