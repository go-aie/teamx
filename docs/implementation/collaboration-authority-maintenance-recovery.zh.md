# 执行权维护未知结果恢复

日期：2026-12-11。承接 [Review 确认恢复](collaboration-review-confirmation-recovery.zh.md)。

## 定位

现场新 T1 使用独立工作副本和任务分支，没有 publication／Review 操作。最后成功心跳为 16:03:03，Scion 原 lease 到 16:08:03；本地留在 `PendingAction=maintain`、`code_authority_requires_reconciliation`，执行已物理结清。只读查询时，原 run／fence 仍匹配，没有 Review 交接或其他执行者接管的证据。

持续卡住的代码原因可复现：`maintainCode` 写入原维护 intent 后，一次错误会保留 PendingID；原维护循环对任何非空 PendingID 都直接返回，缺少原维护责任的只读核对路径，因此不再续租，最终 lease 过期。修改前回归用例明确得到 `writes=1 reads=0 phase=blocked`。

触发当次心跳失败的底层错误没有被原代码持久化，不能追溯为网络、权限或 CLI 故障；本次没有把故障注入当成现场网络原因的证明。私有只读现场摘要在 `.local/authority-maintenance-fix-20261211/production-readonly-diagnosis.json`。

## 最小修复

- 仅为原维护 intent 增加只读恢复。瞬时／未知维护失败后，经新的 Account Call 查询原私有责任；匹配且有效的原 grant 才允许后续维护。旧心跳不重放，不重新认领。
- 尚未证明时保持执行阻塞。只读暂时失败利用原 ticker 每 30 秒核对一次；明确的权限、身份、协议拒绝仍交给原控制入口。release、Review、merge、close 等 intent 不进入这个维护恢复分支。
- 原责任确认 ended／lost 后停止自动维护，保留执行阻塞及原回执；不能将当前无责任解释为任务完成，也不能自动接管新责任。
- 如果 worker 已物理暂停，维护核对成功只恢复为保留暂停，仍由原 continue 恢复模型。StopRequested、已有暂停及其他操作不被清除。
- 复用既有 `renewal_failure`，补充 stage，记录原维护失败；`recovery_failure` 单独记录随后只读核对的失败。Scion 区分 `authority_load`、`heartbeat`、`authority_observe`，只保留公共分类及 sentinel，不暴露原生错误正文或私有句柄。
- 更新 Authority 合同说明及 managed-code 指引，没有新增后台恢复器或维护写入重试器。

## 验证与边界

核心故障注入覆盖丢响应后核对原 grant、读取失败后退避恢复、责任结束／丢失、错误句柄、过期、权限拒绝、其他 pending intent 和停止控制。断言一次原心跳、没有重认领、不自动重启已暂停 worker，并保留原失败阶段及原因。

真实 Scion 使用全新回环 Core／Hub／PostgreSQL 和与前次验收匹配的官方二进制。新增场景实际执行心跳后丢弃响应，重建 Authority 并只读确认原私有责任，心跳调用数保持为 1，随后完成受管 Review／合入／关闭流程。八个真实适配器场景通过；该证据不等于真实模型完整旅程或现场历史触发原因已重现。

验证通过：协作应用及 codeapi／taskapi、Scion 适配器、架构包的完整选定范围 race（协作应用 375.553s）；最终维护／失败分类定向 race；Room 原账号 Call／Agent 状态视图／角色诊断定向 race；选定应用包 vet 和 diff 检查。首轮广域 race 暴露验收夹具在维护运行时无锁替换 Authority，本次仅为该初始化补锁，原失败用例两次复验及最终完整选定范围 race 均通过。Room 首次编译遇到并行任务替换临时测试文件，重新按当前文件执行后通过。

日志位于 `/tmp/teamx-authority-maintenance-*.log`，隔离回执位于 `.local/authority-maintenance-fix-20261211/`。隔离后端已停止。现场房间、日常服务、配置和凭据未由本轮修改，Mac／Linux 日常服务未由本轮升级或重启；原已过期责任不能靠新代码直接续接。
