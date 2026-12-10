# 协作代码评审：Scion 原生合同核验

日期：2026-12-10。对应[代码评审与合并方案 P1.2](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#112-p1确认能力与边界)。核对起点为 HEAD `ae042e788106b5061764c7d1d66538a44c4e50dc` 加当前工作区；结束时并行输入恢复提交使 HEAD 前移至 `4d9513fdd55c9c0848e9f5c5ed733bbc35951c49`，该提交未修改本次 Scion 包或探针。并行 P1.1 和其他修改独立保留。

**P1.2 的隔离探针、真实核验和能力／阻塞清单已完成；结论是当前目标 Hub 不足以放行方案的新合入与完成流程。** 本记录保留 P1.2 时点的观察；后续 [P1.3 已冻结消费者边界](scion-collaboration-boundary-freeze.zh.md)，两项原生门槛仍未通过，不能把探针成功或单次原生 land 成功当成生产闭环通过。

## 核验方法与边界

[原生探针](../../internal/platform/scion/review_contract_real_test.go)复用已有 `taskHubProbe` 的固定程序校验、指定 origin 凭据快照、有界进程执行、私有回执和原生认领适配。使用官方 `scn 0.1.33`，darwin/arm64 二进制 SHA-256 与 [lock](../../tools/scion/scn.lock.json) 一致；未升级 CLI、替换 Hub 或修改上游源码。

所有写入限定在本轮新建的分支、合成文件、Epic／Issue 和 Review；从默认分支的准确 head 创建独立目标，目标前移与 retarget 复现也只发生在这些分支。未操作现场 Epic、旧任务或工作副本，未修改仓库规则、自动关闭设置、账号和服务配置。最终从独立副本核对真实合入版本及文件内容。

丢响应注入发生在消费端：真实 native 写只执行一次，随后丢弃返回值并给消费者 unknown，再用原 request ID 查询 `review op-status`、Review、分支和包含性。原始响应仅供私有诊断与清理，不参与恢复判断。这证明当前成功写的只读恢复路径，不模拟 Hub 崩溃、实际网络断流、24 小时期满或跨系统事务原子性。

原始 JSON／错误及 native fencing 句柄留在权限受限的 `.local/scion-review-contract-20261210-*`，不提交为夹具。这里使用通用对象名；原始目标及编号以本地回执为准。

## 已证实的能力

| 项目 | 真实观察 | 消费约束 |
| --- | --- | --- |
| 准确准备 | `switch -c --base` 从指定不可变版本建分支；现有副本位于更新 tip 时仍可准确检出旧 base，移除仅在更新版本存在的合成文件 | clone 初始版本不能代替准确准备回执；核对 origin／repo、HEAD、干净状态、无 pending／conflict 和完整检出 |
| 包含性 | `merge-base(descendant, ancestor).bases` 的正反例通过：版本存在但不是祖先时不判为包含 | 不能以 rev-parse 成功或文件碰巧相同替代祖先证明 |
| 创建／更新恢复 | `create_review`／`push_revision` 的 `op-status` 返回 succeeded、原 Review、准确 head／revision；不存在的 request ID 返回 unknown | 不重发写、不换 ID；unknown 不能证明未写入。帮助声明的 24 小时保留仍是恢复边界，未实测等待期满 |
| 原责任返工 | submit 保留 open Issue，冻结 Review head／revision并交出编辑 claim；resume 返回新的编辑句柄，fencing 前移；更新同一个 Review 后再次 submit | 原 submission 在 resume 后执行 land 返回结构化 `CLAIM_LOST`；不能沿用旧编辑或交接责任 |
| Review 版本前提 | 更新 head 后 revision 增加；旧 revision／head 的 land 分别被 `REVIEW_REVISION_MISMATCH`／`REVIEW_HEAD_MISMATCH` 拒绝，目标 head／version 不变 | 版本结论必须失效；不能只刷新本地 revision 就沿用旧验收 |
| 保留历史合入 | `merge_commit --no-delete-branch` 真实生成双亲结果，结果包含作者 head 和实际目标输入，保留源分支 | `landed_tip`、Review.landed、目标分支和双亲／包含性共同核对，不以 exit 0 代替合入事实 |
| 合入恢复与结果 | land 丢响应后，原 `land_review` 状态与实际结果一致；独立完整 clone 复现准确结果，三个合成文件内容一致 | 恢复只读，不再次合入；合入结果与作者 head 分开保存，结果检查仍独立进行 |
| 独立批准边界 | 作者 approve 自己的 Review 被拒绝 | 未使用第二个有权限账号证明真实独立批准；本轮没有更改 required checks／批准规则，也没有把 native 可合入等同于 TeamX 独立核验 |

## 阻塞一：Review revision／head 不保护目标

真实 retarget 将 Review 从隔离目标 A 改为 B，**revision 和 head 均未变化**。随后使用修改前的 `--expected-revision`／`--expected-head` 执行 land，Hub 接受并推进 B，A 保持不变。这直接复现了“后端预检后，外部客户端修改 target”的窗口。request ID 和 Issue fencing 都不包含已冻结的目标授权范围；不能把它们称为目标 CAS。

另一条探针在 Review head／revision 不变时推进隔离目标的 head；land 仍成功，合并结果包含新的目标输入。`review show.update_state` 在该轮目标已经前移时仍显示 current，不能单独据此证明候选包含最新目标。

因此必须分别处理：

- **目标分支身份**：当前 native land 无已验证的 expected-target 身份约束；客户端重读、进程内目标锁和人工放行都不能关闭外部 retarget 竞争。在官方原子目标约束或可证明的原生 target 不可变机制通过前，新策略的受管合入应明确 unsupported。
- **目标输入版本**：当前前提未锁定某个目标 tip，也未证明预先测试的候选与最终落地原子绑定。不能声明“严格验证后的自动合入”可用。允许目标前移后对真实结果补验的人工策略，也仍须先满足上一项目标身份保护。

不通过自动切换 merge 策略、先读后写 Git 分支、修改 Scion 或隐藏窗口来补成保证。

## 阻塞二：land 后原责任消失，Issue 尚未完成

目标仓库只读设置为 `auto_close_issues_on_land=false`。真实 submit 后的带 Issue fencing land 成功，**Issue 保持 open，而 claim／submission 均已不存在**。随后：

1. 原 submission 的 resume 返回结构化 `SUBMISSION_LOST`。现有 TaskClient 尚未分类该 reason，保守返回 `scion_task_outcome_unknown`；本轮仅记录，未扩大修改生产错误映射。
2. 通过现有同凭据、固定 Issue 的官方 PATCH，携原 run ID／fencing token 请求 completed，返回 HTTP 409／`CLAIM_LOST`；没有关闭任务。

这证明“合入成功后直接套 editing claim PATCH”不可用。本轮未证明另一个可以安全完成原任务的正式协议，未开启仓库自动关闭、重新 acquire、无句柄 close 或把 release 当成业务完成。

本地保存的上游源码快照中可见依赖仓库设置和 landed Review 关联的自动收尾逻辑，但这只是后续探针线索，没有据此宣称当前配置已经支持，也没有把自动关闭描述为与目标推进的同一原子事务。若后续采用该路径，必须在独立授权的目标上验证精确关联、配置准入、失败恢复及早于结果验收的本地依赖门禁。

测试清理在确认合成 Issue 无占用后将其关闭为 **not_planned**；这是隔离资源清理，不是完成协议通过。Epic 容器同样只作清理，不伪称产品交付成功。

## 对 P1.1／P1.3 的反馈

P1.1 的三个独立绑定和中性引用仍保持草案，不为适配当前缺口降低合同：

- `ReviewSnapshot` 必须保留 target 分支和目标输入；Scion revision 只覆盖代码版本，不能充当完整快照 token。即使组合 target／head 形成等值标识，客户端组合也不会生成远端原子校验能力。
- `Reviews.Merge` 要求的目标保护当前不能由已测 native land 完整兑现，能力预检须拒绝；人工最终放行不是该缺口的替代品。
- `Authority.FinishTask` 必须有正式原责任收尾或已完成事实；不能因 land 清除 submission 就返回任务 completed。`SUBMISSION_LOST` 的适配分类属于后续最小私有映射，不能转成自动恢复编辑或重认领许可。
- `InspectWrite`／`InspectMerge` 可消费原 request ID 的有界只读状态，仍需核对准确对象和结果；期限外、unknown、queued 与身份不明继续阻塞。

P1.3 可据此冻结中性边界和明确 unsupported 的能力，但不得宣称当前 Scion 完整合入／完成合同已通过。P2／P3 的后续准入按主方案硬依赖处理；本轮没有修改 Definition／Execution、Runner、Room、生产 CLI／HTTP、UI 或 guidance。

## 验证、失败轮次与采用状态

最终复验命令使用显式环境输入；`TEAMX_SCION_TEST_OUTPUT_DIR` 必须是从未使用的新绝对目录，不可复用失败目录。账号／程序／仓库输入沿用 [C0b 探针说明](scion-collaboration-c0b.zh.md)，凭据只从指定文件读取，不放进命令行或日志：

```sh
TEAMX_SCION_TEST_REVIEW_CONTRACT=1 go test -tags=e2e ./internal/platform/scion \
  -run '^TestNativeReviewContractRealHub$' -count=1 -v -timeout=8m
go test ./internal/platform/scion
go test -race -tags=e2e ./internal/platform/scion -count=1 -timeout=3m
```

本地证据：只读 preflight 通过；`04` 完整合同探针通过（56.07 秒），证明阻塞能被稳定观察；最终 `05` 扩展复验通过（62.98 秒），补准确旧 base、未知 request ID、自批准拒绝及清理汇总。最终隔离分支全部删除，默认分支 head／version 未变，Issue 已无占用并按上述清理规则关闭，Review 保留 landed／closed 历史。组件测试和 e2e／race 检查通过；无显式 opt-in 的 e2e／race 检查不会写 Hub，不能算又一次真实核验。各轮输入／输出和最终探针源码的 SHA-256 保存在 `.local/scion-review-contract-20261210-summary.json`；早期失败轮次不冒充最终源码通过。

保留此前失败：`01` 预期 operation 为 create，实际为 create_review；其测试清理误用已取消 context，后按原 request ID／准确分支版本单独核对并清理。`02` 错误预期 land 会完成 Issue，真实暴露 open＋无责任；`03` 预期 resume reason 为 CLAIM_LOST，真实为 SUBMISSION_LOST，现有适配返回 unknown。后两轮原生资源清理完成，失败证据未删除，也未补记成业务完成。

这里只验证本机 darwin/arm64、固定 CLI 与当前真实 Hub 的合成合同；没有真实模型、浏览器、生产适配接通、发行归档或 Linux 编码验收。Mac 和 Linux 日常服务均未升级或采用，未提交／push。
