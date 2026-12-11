# S3b：有限验收简化

日期：2026-12-11。对应[主方案 §5.5—5.6 / §8](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。**S3b 已实施，组件、定向 race、架构和真实模型 author 简写路径验证通过。全平台根 Skill 的既有大小超限失败另行保留。** 本轮保留工作区 S1 / S2a / S2b / S3a 和其他已有改动；没有提交、部署或重启日常服务。S4 综合验收尚未实施。

## 实现

- 普通 author 验收使用 `subject={"stage":"author","review_request_id":"准确成功 Review 操作 ID","commit":"实际受检完整 commit"}`；`merge_result` 使用 `subject={"stage":"merge_result","merge_request_id":"准确成功合入操作 ID","commit":"实际受检完整结果 commit"}`。`delivery_id/delivery_digest`、decision、checks、resolutions、summary 和原 Execution.Revision 继续显式提交。
- Room CLI 和 HTTP 共用局部解码与序列化适配。阶段必须明确，简写与完整 subject 互斥；混入 snapshot/version 的 null、空值和大小写变体也拒绝。author 简写出现 `checks[].target_input=true` 时返回 `acceptance_target_input_requires_subject`、`acceptance.checks.target_input` 和 `not_applied`，引导提交真正检查过的完整 subject。没有清除该标志或自动读取最新 target。
- `internal/app/collaboration/acceptance_inputs.go` 在原 Runner 锁内恢复 subject，随后交原 `Accept`。新 author 请求只从该 Assignment 内准确成功 Review 恢复，并核对原 publication/交付；结果请求只从明确的 applied merge receipt 恢复。原 validateCodeAcceptance / validateResultAcceptance、SameCandidate / SameVersion、独立检查、epoch、revision、远端读取、权限、控制、物理结算及保存路径不变。没有新增持久字段、简写账本、全局索引或状态机。
- 同 ID 请求先找原 Acceptance，优先使用原 subject，再核对准确 Review 请求身份或合入回执；不从当前交付、目标 tip、阶段或 revision 重建历史输入。完整规范化正文、原 reviewer/revision 的最终比较仍由原 Accept 执行。新旧输入可以互相恢复同一原回执，返工和重启后也不生成新结论或重放合入/完成；无法证明引用等价时拒绝，保留完整输入入口。
- 对代码策略下本成员的 `independent_execution`，仅在 executor 缺省时绑定认证 reviewer；显式不同 executor 不会被覆盖。人工 operator、manual / author_report 等外部报告保留真实来源与执行者。作者自验、失败/未完成必需检查、遗漏原始未验证项、错误阶段、原生 checks 不满足仍不能通过。
- author 的目标相关检查保留完整 subject。目标前移时普通作者检查继续按 SameCandidate 判断，`target_input=true` 则按 SameVersion 要求重验；实际新目标快照的完整输入仍可正常保存。合入结果保留独立验收，merge / finish 的明确引用和人类授权不变。
- acceptance / finish 共享的代码帮助、Lead 模板和 Scion `managed-code` topic 同步新合同，普通非代码验收保留原路径。新 Room 的 Lead 采用新模板；已有 Room 的冻结角色、自定义 instructions 和恢复中的 Session 未被覆盖或轮换。新 Session 继续沿现有公共/Workspace 指导装配规则；没有据模板更新声称既有业务 Session 已迁移。

## 验证

私有证据：`.local/acceptance/collaboration-scion-s3b-20261211-01/`。原始模型记录、Session、凭据和构建产物不纳入文档。

| 检查 | 结果与边界 |
| --- | --- |
| 全部协作 owner、Scion 扩展、architecture race | 通过，分别 266.401s / 2.558s / 4.946s；`owner-scion-architecture-race.log`。包含既有真实 Git 工作流和原业务门禁，不是 Hub 验收 |
| 最终有限验收 owner race | 通过，21.352s；`owner-final-locks-race.log`（此前 `owner-final-inputs-race.log` 亦通过，28.114s）。覆盖简写/完整双向互通、原 reviewer/revision、正文/引用/阶段变化拒绝、返工/重启/暂停后原回执、错引用和 unknown、撤权/责任丢失、失败/遗漏检查、目标前移、完整 target subject，以及真实独立 Git clone 下的合入结果验收与原完成路径；不重复合入或完成 |
| 认证 CLI/HTTP 与离线帮助、Session 指导装配 race | 通过，16.763s；`room-scoped-final-race.log`。覆盖成功 author 简写、后端绑定 executor、完整重试、混合形状/非法 stage/target_input 拒绝、作者身份拒绝、非代码隔离；同时验证各子命令离线帮助及实际 OpenSession 指导装配 |
| 选定 Room 回归 race | 92.857s，仅 `TestTaskGuidanceKeepsRecoveryAndReuseContracts` 因全平台根 Skill 超过 64 KiB 失败；`room-race.log`。有限验收、代码输入、Execution、Delivery 等用例未报告失败；最终专属输入与指导批次通过，见上行 |
| 根 Skill 大小基线 | 当前 HEAD `694e083` 的只读 overlay 同样失败，0.491s；`head-guidance-baseline-02.log`。overlay 中的已跟踪文件逐一与当前 HEAD 字节核对；没有提高上限或修改跨平台根 Skill 来掩盖失败 |
| 真实模型 author 简写 | `deepseek-v4.1-flash-1017` 两次通过，52.25s / 最终 32.83s；`real-model-01.log`、`real-model-final-02.log`。真实 DSH、生产 CLI、执行凭据、认证 HTTP、原 Runner；模型实际执行独立目录中的版本与内容 hash 绑定的 sum.cjs 检查，再自行保存 ready_for_review。平台及作者代码版本为可控夹具，真实业务写入为 0 |

真实模型验证是当前公共指南和 Lead 模板进入隔离 DSH Session 后的 author 接口路径，不是业务 Room 的 MemberAgent / 已有 Session 采用验收。模型提交简写 subject，并省略本成员 executor；保存回执包含完整准确 subject 和认证 reviewer。实际合入结果简写已通过组件及真实 Git 检查；本轮未对 merge_result 运行真实模型/Hub 验收，也未重新验收完整平台闭环、浏览器或跨服务采用。相关业务综合证据仍归 S4。

模型原生压缩 Session 日志保留全部调用，按原 tool call ID 去重，统计见 `real-model-audit.json`；没有用 DSH 有界 TurnResult 中被裁剪的单项 input/output 来统计完整字节。最终轨迹为 9 个实际工具调用、1 次成功业务 acceptance、3 次 status、2 次离线帮助；独立核验命令实际执行 3 次。输入/输出分别 4,310 / 30,281 UTF-8 字节，HTTP 拒绝和格式纠正均为 0，私有 Room/配置文件读取工具为 0。存在一次把旧 revision 写进本地比较条件后主动中止的 shell（实际 revision 从 12 前进至 13），模型随后读取当前状态并成功保存；该中止不是 HTTP 拒绝、unknown 或写入重放。

首次模型轨迹同样保存成功，但进行了 6 次 status、2 次离线帮助和 2 次独立核验，其中一个带 acceptance 的 shell 在本地旧 revision 比较处提前退出；实际服务只收到 1 次 acceptance。输入/输出为 8,981 / 33,506 UTF-8 字节，完整原始轨迹和这次中止均保留。没有可比的旧合同同模型轨迹，不报告改善比例或 token 节省，也不把本地中止和重复读取计为理想最短流程。

复验：设置绝对路径 `TEAMX_COLLABORATION_ACCEPTANCE_INPUT_CONFIG` 和全新私有 `TEAMX_COLLABORATION_ACCEPTANCE_INPUT_OUTPUT`，运行 `go test -tags=e2e ./internal/room -run '^TestCollaborationAcceptanceInputsRealDSH$' -count=1 -timeout=7m -v`。

## 首次失败与纠正

- 前两次 owner 定向测试在复用公开重启构造器时，夹具未完整声明 MergeCommit / TargetProtection / MergeCoordinator 等原准入条件，导致 preflight 拒绝及既有夹具 cleanup 的 nil panic。补齐测试夹具的原能力装配，未放宽生产 preflight；失败保存在 `owner-initial.log`、`owner-02.log`，随后 `owner-03.log` 和最终 race 通过。
- 首次复用 S3a 的完整 HEAD overlay 时，新增 S3b 测试文件仍参与编译，但被 overlay 还原的旧请求类型没有新字段，导致基线编译失败；保存在 `head-guidance-baseline.log`。随后仅在新建只读 overlay 中排除新增 S3b Room 文件，并核对保留文件与当前 HEAD 一致，再复现原大小超限。没有修改工作区来运行基线。
- 模型两次都遇到本地硬编码 revision 比较中止，记录如上；未发生服务端拒绝或原生写入，原始失败输出没有被后续成功覆盖。

本轮没有修改运行中的协作、重派真实任务、写入真实 Hub、轮换 Session、提交或部署。Mac / Linux 日常服务均未由本轮升级为新构建。S3b 的代码与相应路径通过，不代表 S4 或整体协作稳定性验收完成。
