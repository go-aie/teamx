# 协作 Review 确认与恢复修复

日期：2026-12-11。

现场已只读确认原创建请求成功，但 TeamX 留在 Review unknown。第一次确认读取失败的底层原因未被原适配器保留，本次不将当前读取成功推断为当时没有故障。

## 修复

- Scion 的确认读取在原 Account Call 预算内最多尝试三次，等待 100ms／200ms。明确的权限、身份、执行权、CLI、输出限制、取消、超时和响应格式失败不重试；所有 native 写入仍只调用一次。
- Review 操作保存有界的失败阶段和原因，通过 `status.code_reviews[].failure` 提供。发布记录同样保留失败分类；恢复失败通过 `status.recovery_failure` 持久化，原显式核对成功后清除。原生错误正文和私有责任句柄不进入这些字段。
- 已核实的发布／Review 结果与继续执行的准入分开。结果确认之后的责任丢失、暂停或停止不会将成功证据变成 unknown；返回 `outcome=applied` 并保留执行阻塞。独立技术验收、交付、合入、完成和依赖放行继续走原入口。
- 只读恢复先核对原发布和 Review，再检查继续执行所需的原责任。已有停止意图只能核对和结清已结束的原责任，不重认领、不重放 release、不运行模型；剩余停止动作仍属于原 Stop owner。
- 阻塞任务完成物理结清后，不在每个维护 tick 重复暂停和保存。重复的来源读取失败不覆盖原具体错误，也不持续推进 revision。
- 同步 Review CLI help 和 managed-code 指引；保留原 ID／body／revision 及未知写入的操作方核对边界。没有新增后台恢复器或调整正常任务派发规则。

## 验证

- 协作应用全包、codeapi／taskapi、Scion 适配器和架构包 race 回归通过；最后相关修改再次通过 Review、preparation、publication、stop 和维护路径的定向 race。
- Room 定向回归、integration 标签下的原账号 Call／CLI 帮助／状态视图／来源停止与重启路径 race，以及 e2e 标签编译通过。选定协作／Scion 包 `go vet`、`git diff --check` 通过。
- 全新回环 Core／Hub／PostgreSQL，使用与 S4 证据匹配的官方二进制：Core 0.1.35、CLI 0.1.33、Hub 固定源码版本。真实适配器七场景通过，其中新增连续丢失两次 op-status 读取结果，第三次确认恢复，Review 只创建一次，并完成后续受管流程。
- 单独覆盖责任丢失仍保留成功回执、故障修复后清除旧恢复提示，以及停止／待核对维护／责任结束叠加后从持久记录重建；断言不重复创建、不重新认领、不启动模型、不提前放行执行。

日志：`/tmp/teamx-review-recovery-*.log`。隔离后端与原生回执位于 `.local/review-confirmation-fix-20261211/`，测试结束后已停止。

未执行全仓回归、真实模型／浏览器旅程或 Linux 多用户验收。Mac／Linux 日常服务均未由本轮升级或重启；未修改现场房间状态、提交或推送。
