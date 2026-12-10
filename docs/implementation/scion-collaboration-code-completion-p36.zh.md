# P3.6：结果验收、任务收尾与依赖闭环

日期：2026-12-10。对应[代码评审与合并方案 P3.6](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#114-p3代码评审产品三线并行)。基线 HEAD `016d15206385402159c93b06f98e5e800d33c4be` 加既有 P1／P2／P3.1—P3.5 和其他工作区修改；工作区同时推进 P3.7，相关产品改动独立保留。

本项完成通用隔离组件。Scion 两项原生门槛仍未通过，本轮没有新的官方候选，不重探失败合同、不添加 native close／重新 acquire fallback，也不开放完整 launch。没有操作现场 Epic、仓库设置或日常服务。

## 准确结果与独立结论

沿原 `acceptance` 保存 `subject.stage=merge_result`，明确绑定原 merge request、原 Snapshot、准确结果版本以及原作者 delivery ID／digest。检查的 commit 必须是合入结果；核验者为认证 Lead 的准确 Membership 或操作者，不能是作者。accepted 至少需要一项具名、必需、独立执行通过的报告，失败／待验检查、原未验项处置仍按原门禁校验。报告不冒充自动采集的工具执行证明。

作者交付、最初 Baseline、作者评审和结果结论分别保留。旧作者 accepted 不能放行 close_completed；错误合入 ID、结果、Review token／target、作者 commit 或伪造核验者均拒绝。合入后的结果验收沿原可取消 I/O 槽锁外查询原 InspectMerge、真实结果和目标包含性，不要求已经结束的 editing claim 或 open Review。

## 原完成 owner 与恢复

`finish action=close_completed` 仍使用原 FinishReceipt、delivery_id／acceptance_id 和稳定 ID。原 Execution 内增加一个有界 CodeCompletion，保存原 Assignment／三类绑定／账号程序依据、原责任私有引用及准确 MergeResult，先持久化 planned，物理结清作者并复核结果，再保存 pending 后调用所选 `Authority.Complete`。SafeTaskCompletion 未证实时写前拒绝。

正式来源必须证明原请求、准确 Task／Review／合入关系和原责任 generation；不能只返回当前 completed。允许在 land 时提前完成的来源通过正式协议确认原对象，不套旧 ScopeCheck(open)、ReviewID 非空拒绝或 editing claim PATCH。原生句柄已结束也不重认领。Complete 后再次核对准确结果、当前目标、来源 completed 与本地清理；四类事实全部满足才保存 completed、FinishReceipt.Done 和本地结清。

planned 前置失败保留原 finish ID／body 和 failure_stage，可在修正准入后重试原意图。pending／丢响应／完成回执保存失败仅沿原 InspectCompletion 只读核对；同 ID 返回原状态，不重放 Complete，不换 ID 探测，也不重新 merge。来源已确认而 CloseWork 失败时保留 applied 事实，只补原本地清理。错误身份、接管、外部 reopen 或不能证明原 generation 均阻塞；已完成记录恢复时发现 reopen 会撤销当前本地完成判定，保留原历史并阻塞重关。

暂停／停止仍可取消并等待原 I/O；迟到来源事实不启动模型、不抬起暂停、不释放未查清责任。恢复保留暂停，仅核对原事实及结清原本地 owner。准备完成事务前仍按原循环维护合法责任，进入 pending／applied 后不继续对可能已结束的 claim 执行维护写入。合入与维护丢响应竞争时，恢复只读确认原 Task／ClaimRef 的有界执行权观察；允许原责任明确 ended 后清除该维护未决，不重放维护、不放宽其他未知写。

## 依赖与最终目标

`CompletedCodeDependencies` 从原执行记录取得作者 commit、原 Review 与准确合入结果。必须同时具有来源 completed、有效结果 accepted、原正式完成回执、本地 completed 和结清；缺记录或只有 checkpoint 不回退。原 `DependencyVersions` 遇到代码策略记录也沿此门禁，因此来源提前 completed 仍不解锁下游。DependencyVersion.Commit 继续表示作者交付，准备回执的 CodeDependency 单独携带实际结果与 Review，现有准备／Contains 对真实基线检查包含性。

最终集成任务在合入前必须明确覆盖冻结任务范围内的必需叶子任务，来源仍拥有依赖和 ready；不建另一张任务图。最终作者 head、合入结果和当前授权目标都须通过所需成果的真实 Contains，单有对象存在不足以交付最终目标。首批仅支持 merge_commit，Epic 容器不自动关闭。

最终目标默认依旧需要人类授权。复用人类 `control` 的 `authorize_final` 动作，按准确 Assignment、Execution.Revision、稳定 ID 和原来源 Room 的 human source_seq 保存受限回执；服务核对真实原人类消息及调用身份。回执只覆盖该 Assignment／仓库／目标，冻结 Definition 不变；Lead 不能自授权限，人类放行也不替代原生目标保护或技术结论。公开状态只显示有界回执，隐藏私有责任、目录与绑定指纹。

最小进度区分结果待验、已合入待任务收尾、来源已完成待本地结清及 unknown，CLI／HTTP 沿原 acceptance、finish、control 入口，相关 help、Scion tools、Agent guide 和 usage 指导同步。P3.7／P3.8 继续拥有完整产品汇合与生产接通。

## 验证与边界

夹具使用独立任务／评审来源、非整数 token、真实本地 Git bare 远端、作者／合入／独立结果核验 clone，不需要 scn、凭据或原生 submission，不注册生产来源。

覆盖结果身份与独立证据拒绝、来源提前 completed、完成响应／保存丢失、原 Runner 重建、intent 保存失败不发写、前置失败同意图重试、本地清理失败、暂停取消、错误完成回执、接管／reopen、最终授权以及必需成果缺失／对象存在但未合入的包含性反例。CLI／HTTP 检查原调用身份与准确结果 subject，Agent 不能取得最终目标授权。

首轮测试的历史条目数断言和故障注入清理已修正。包含性反例最初引用了未发布 Git 对象，使既有夹具的 Fatal 中断锁外调用；将该对象发布为远端未合入分支后，真实 Contains 返回不包含，拒绝路径通过。没有放宽生产门禁。

最终验证结果见下方；组件、真实 Hub／模型、浏览器、安装归档与日常采用分别记录。本轮不构成 Scion 安全收尾通过、P3.8 或 P4 验收。Mac 与 Linux 日常服务均未构建采用、升级或重启。

已通过的检查：

- 新增结果／完成／最终目标专项 race（57.739s），以及新增最终目标写前叶子门禁 race（3.405s）。
- Room 的 CodeAcceptance／CodeMerge／CodePolicy／CodeAssembly 定向 race（25.702s）。
- Room 的 CLI／HTTP 与原 CollaborationExecution 回归（58.365s）；最新相关 help／UsageSkill／入口回归（45.608s）。
- `internal/architecture`（3.546s）及 Scion 适配组件包（1.215s）。
- `git diff --check`。
- 合入结束执行权与维护丢响应竞争的新增恢复专项 race（10.681s），确认只读消除原维护未决，不重放维护或 Complete。

整包 race 的一轮受修正前包含性夹具影响中断，随后重跑在 5 分钟总时限处超时（300.450s）；当时正在 TestCodeMergePreflightRefusals 的 revoked 子用例创建 Git 夹具，并无断言失败。保留两轮记录，扩大整包总时限重验，不改业务／单操作门禁。TaskAPI 和 CodeAPI 包 race 在该轮分别通过（2.085s、2.239s）。

补充正向依赖旅程 race 通过（6.640s）：前置任务正式完成／本地结清 → 原来源 ready → 提取作者交付与真实合入结果 → 从已包含结果的 Epic head 准备独立下游副本 → 检查实际代码文件。首次正向夹具使用未前移的 Epic，被现有包含性门禁正确拒绝；提供实际包含结果的基线后通过，没有放宽准备条件。

扩大总时限后的协作核心整包 race 已通过（313.451s）：

```sh
go test -race ./internal/app/collaboration -count=1 -timeout=12m
```

结合前述 TaskAPI／CodeAPI race、后补正向依赖专项、Room 入口／原执行回归和架构检查，P3.6 通用隔离组件验证完成。5 分钟超时及夹具失败记录保留；本次结果不改变 Scion 两项原生门槛、完整策略准入和日常服务采用状态。
