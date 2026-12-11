# 输入页准备失败的结清与诊断

本次处理针对正式输入页在准备超时后停留于 `reserved`、结束诊断只剩 `input_page_pending` 的问题。

## 行为

- 准备或验证返回超时、取消时，只有尚未尝试 handoff、持久化结果确定、原操作已经返回的页，才通过现有 owner 和 `Abort` 结束预留。输入保持未消费，材料预算不重新授予。
- 终止操作忽略请求已取消这一等待状态，但仍等待已经接纳的 owner 操作完成，并由仓库再次核验持久页阶段。共享页沿现有协调路径解除保护。
- `awaiting_confirmation`、已尝试 handoff 或 `ErrCommitUnknown` 继续保留屏障，不按准备失败释放。
- 回合的最终交付检查先关闭正式读取准入、等待已接纳读取收尾，再检查页状态；成员保存终态时仍重复原有幂等结清。
- 保留安全的失败阶段、页标识和错误分类。仍受阻的回合把该诊断写入既有 Agent 失败检查点；安全终止的页把原因写入既有 `Failure` 字段，不增加持久化格式或新的恢复 owner。

实现入口：`internal/room/input_stream_reader.go`、`input_stream_failure.go`、`input_stream_receipt.go` 和 `dsh_host.go`。

## 验证

`TestInputPreparation*` 覆盖取消、超时、同流重试、预算不重置、诊断脱敏与保存、已交付和未知提交不释放、共享保护解除，以及结束检查等待超时请求收尾。

真实 DSH/MCP 验收复用 `TestInputSimplePersistentRealDSH`，通过 `TEAMX_INPUT_SIMPLE_PREPARATION_TIMEOUT=1` 在隔离通知准备中注入一次超时。模型重试后，两条测试通知各完成一次持久接收确认，失败页保持未消费。测试没有平台请求或外部写入。

现场副本额外验证原 Session 已结清、业务操作没有未知结果，再调用既有停止 Work 路径：旧页进入 `failed_before_output`、旧 Work 关闭，14 条待读输入全部保留。

本轮扩大回归还遇到已有契约断言失败（`TestInputStorageUsesStaticSourceAssembly`、`TestInputToolsMinimalContract`、`TestDSHTimeSupplyLifecycleAndPolicyIndependence`）和 `TestWorkContinuationSchedulerPauseAndStops/idle` 时序波动；去掉本次读取、诊断及结束检查改动的 overlay 对照均可复现，未把扩大回归记为全绿。

本地证据：`.local/input-page-recovery-20261210/`。日常服务恢复通过原生停止 Work 和重新调度完成，不修改消费检查点、不删除历史或重放原调用栈。

Mac 日常服务已在全部成员没有活动执行时正常关停并切换至候选构建，未强杀。恢复自动调度后，新构建实际完成一个正式读取回合，输入页已结清并取得接收证明。Linux 服务本轮未变更。

## 2026-12-11：准备完成后的生命周期关闭

回合取消、服务关闭和重启可能使验证返回 `ErrClosing`，而非请求上下文的取消错误。此前该分支只保存通用准备失败诊断，已准备但尚未交付的页因此遗留为 `prepared`，阻止后续恢复。

现在该错误沿相同的交付前 `Abort` 路径结清，记录 `input_preparation_closing`，诊断分类为 `closing`。已尝试 handoff、等待确认和提交结果未知的页仍保留屏障。没有增加恢复 owner、持久格式或消费授权。

新增回归复现准备提交后关闭生命周期的三个入口，核对输出未交付、输入未消费、页已结清及关闭诊断；扩展已有测试核对 `ErrClosing` 不释放已交付和提交结果未知的页。现场副本通过既有停止 Work 路径验证后端已结清、业务结果无未知状态，恢复前后 154 条待读输入保持一致。该副本验证没有外部调用。

本地证据：`.local/work-butler-diagnosis-20261211/`。

现场已通过管理接口暂停并停止原 Work，再恢复调度；结清时两份平台消费记录的摘要均未改变。Mac 服务的并行更新已带入本次修复，运行进程映射的可执行文件与已核对二进制一致。恢复后的第 1527 回合随后经历一次服务重启，其未交付页自动进入 `failed_before_output`，原因是 `input_preparation_closing`；第 1528 回合自行启动，没有再次留下 `input_page_pending`。独立候选构建没有覆盖并行更新的二进制。Linux 服务未变更。
