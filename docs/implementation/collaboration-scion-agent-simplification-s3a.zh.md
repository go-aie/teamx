# S3a：发布与交付装配

日期：2026-12-11。对应[主方案 §5.3—5.4 / §5.6 / §8](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。**S3a 已实施，针对性组件、race 与真实模型路径验证通过；全平台根 Skill 的独立 HEAD 基线失败单独记录。** 本轮仅实施 S3a；S3b 的验收简写和 S4 综合验收不在范围内。保留原工作区 S1 / S2a / S2b 改动，未提交或部署。

## 实现

- `publish` 保留 Assignment、稳定操作 ID 和原 execution revision，正常正文为 `{"publish":{"expected_head":"完整实际作者 commit"}}`。`PublishCommit` 在原 Runner 锁内先找同 ID publication intent，已有时恢复它原来的仓库身份；新请求从准确成功准备记录恢复仓库。随后继续原 `Publish` 的完整比较、准备目录/分支检查、作者身份、平台准入、远端调用与结算。没有读取 HEAD 代替作者选版本，也没有更改 `PublishInput`、发布持久结构或平台语法校验。Scion 短 ObjectId、分支名和标签仍在原适配器拒绝。
- `delivery` 正常使用 `publication_id + review_request_id + 实际 commit + 作者改动/检查/未验证项/notes`。`review_request_id` 是原 TeamX Review 操作 ID，不是原生 Review 编号。原 Runner 只在本 Assignment 内解析明确选定的成功 publication / Review，恢复初始 base、准备分支、完整 ReviewSnapshot / ReviewID 及执行保存的依赖版本，继续原 `DeliverRevision`。它仍复读远端分支与 Review、校验准确当前候选、责任、权限、阶段及版本，不选择 latest Review。
- 同 ID 交付先找原 DeliveryVersion，从原交付正文恢复省略的字段，再核对选定 Review 的原请求身份和保存证据；后续快照观测时间、同目标 tip、当前依赖或阶段不能重写原交付。无法证明原引用等价时拒绝，仍可用原完整输入查重。真正的完整正文、作者、revision、supersedes 和结果比较继续交给原 owner。没有新增紧凑请求账本、持久映射或重试状态。
- 修订仍显式提交 `supersedes_delivery_id` 和当前 Execution.Revision；返工需要准确新代码版本，旧验收随原规则失效。旧 publication / delivery 的紧凑与完整重试可互通，历史重试不会回退当前交付。普通 task-branch / 非代码交付保留完整合同。
- CLI / HTTP 共用局部请求 DTO 和解析。紧凑交付与 `base / branch / dependencies / review_id / review_snapshot` 混用拒绝，包括显式空值/null、大小写变体；返回准确 reason、field、not_applied 和帮助入口。内部持久结构及浏览器/operator 完整正文保持原合同。
- 保留原 Review 输入。publish / Review 的新请求 revision 不匹配时，沿既有 Diagnostic 返回 `execution_revision_conflict`、`expected_revision`、expected/actual version；原 intent 查重仍在前面，已保存/unknown 不被降级成新的未执行请求。Review 帮助明确发布会推进 execution revision，下一个新操作使用成功回执或 status 的 revision，不能沿用发布前置版本；服务端没有自动刷新 revision 或重发。
- publish / review / delivery 帮助、worker 模板及 Scion `managed-code` topic 已同步。新建 Room 的 worker 采用新模板；现有 Room 的冻结角色、自定义 instructions 和恢复中的 Session 不被覆盖或轮换。当前公共指导/离线帮助仍按原 Session 装配规则使用；没有批量迁移。

## 验证

私有证据目录：`.local/acceptance/collaboration-scion-s3a-20261211-01/`。原始日志、模型配置/凭据、Session 和构建产物不纳入文档。

| 检查 | 结果与证据 |
| --- | --- |
| 全部协作 owner、Scion 扩展、architecture race | 通过，分别 247.281s / 2.093s / 4.276s；`owner-scion-architecture-race.log`。包含原完整真实 Git 工作流、代码门禁及新引用/依赖装配；不是 Scion Hub 验收 |
| 最终 publication / Review / 紧凑输入 owner race | 通过，53.284s；`owner-final-race.log`。包括紧凑/完整互通、响应丢失、原意图检查恢复、不同身份/版本、原依赖恢复、错引用、远端 head/目标/关闭漂移、unknown、暂停、返工、重启及旧交付重试不回退当前版本 |
| 最终认证 CLI / HTTP / Session 指导 race | 通过，15.971s；`room-inputs-guidance-final-race.log`，包含实际 OpenSession 的 legacy / CLI / HTTP 指导装配和全部子命令离线帮助；先前紧凑输入定向 race 亦通过（11.847s，`inputs-room-final-race.log`）。验证生产 CLI 的成功 publish → Review → delivery、原生调用各一次、旧完整重试、混用拒绝、准确 revision 诊断，以及普通非代码隔离 |
| 最终选定 Room / 指导 race | 选定批次 104.019s，仅 `TestTaskGuidanceKeepsRecoveryAndReuseContracts` 因全平台根 Skill 超过既有 64 KiB 失败；`room-final-race.log`。Code、Execution、Acceptance、Delivery 和实际 Session 指导装配未报告失败；本次路径及指导的定向 race 通过，见上行。原提交只读 overlay 也复现同一失败（0.484s，`head-guidance-baseline.log`），不把这个跨平台基线问题并入 S3a 或提高输出上限 |
| 最终 architecture race | 通过，5.940s；`architecture-final-race.log` |
| e2e 编译 | 通过，未提供显式模型配置时明确 skip；`e2e-compile.log`。下行单独运行真实模型，不把 skip 算作模型验收 |
| 真实模型路径 | `deepseek-v4.1-flash-1017` 最终通过（30.995s），见 `real-model-final-03.log` / `real-model-final-03`；另有一次无拒绝的通过（26.250s，`real-model-02.log`）。使用真实 DSH Session、生产 CLI、执行凭据、认证 Room HTTP 和原 Runner；平台/worker 事实为可控替身，remote_business_writes=0 |

真实模型是当前公共指南和 worker 模板直接进入独立 DSH Session 的该路径检查；不是实际业务 Room 的 MemberAgent / 已有 Session 采用，也不是真实 Hub、浏览器或完整合入/完成验收。作者证据明确标为接口夹具事实，保存了真实代码测试与独立验收不在本次范围的未验证项，没有将其包装成实际代码检查通过。

按工具 ID 去重 start/completed 更新，并将 shell 批处理中的 CLI 命令分别计数。`real-model-02` 为 3 次成功业务 CLI（publish / Review / delivery 各一）、1 次 status、3 次离线帮助；没有格式纠正或无效重试。当前输入/输出 UTF-8 字节和首次失败保存在 `real-model-audit.json`；没有可比的旧接口同模型轨迹，不报告改善比例或 token 节省。最终 `real-model-final-03` 为 3 次成功业务 CLI、1 次明确未执行的 Review revision 拒绝、2 次 status、4 次离线帮助，共 10 条 CLI；一次重读状态后的 revision 纠正，无格式纠正、未变化盲重试或私有配置诊断读取。输入/输出分别 2,486 / 16,222 UTF-8 字节，按完成工具 ID 去重统计。

复验：设置绝对路径 `TEAMX_COLLABORATION_CODE_INPUT_MODEL_CONFIG` 和全新私有 `TEAMX_COLLABORATION_CODE_INPUT_OUTPUT`，运行 `go test -tags=e2e ./internal/room -run '^TestCollaborationCodeInputsRealDSH$' -count=1 -timeout=7m -v`。

## 首次失败与纠正

- 首次编译有未使用 import；初期 Review 帮助删掉了旧用例查找的 `review_snapshot` 字段名，已补回准确的完整合同兼容说明。初期重启测试遗漏原公开构造器所需的 `SafeTaskCompletion` 能力，导致构造失败和清理 panic；仅修正夹具能力声明，未放宽生产 preflight。日志见 `initial.log`、`inputs.log`、`wire-cli.log`。
- 初期认证成功夹具关闭旧 Runner 后未重新挂载已结算成员，触发身份拒绝；按原 `attachCollaborationMember` 恢复该隔离成员后成功。随后首轮选定 Room race 发现夹具直接替换服务首个 Runner 与后台读取有竞态；已保留服务不可变首个 Runner，通过已有同步 execution map 安装另一个隔离测试执行，不修改生产生命周期代码。原失败分别在 `success-cli.log`、`room-race.log`；最终定向 race 已通过。
- 两次中间模型验证已实际完成三步交付，但测试分别过度要求所有 HTTP 都为 200，以及在明确 not_applied 后仍必须保留未接纳操作的旧 ID。已将测试收紧到真正的恢复边界：每个写入口最多一次明确 `execution_revision_conflict / not_applied`，必须先重读 status，保持业务正文，成功写入各一次；未保存的请求可保留原 ID 或使用新稳定 intent ID。其他错误、未变化盲重试、已保存/unknown 下换 ID 都不准入。中间失败日志为 `real-model-final.log`、`real-model-final-02.log`；没有将这些失败记录改写成通过。
- 首次真实模型发布成功后，用发布前的 revision 请求 Review；两次均 409，未保存 Review intent、未交付。模型将泛化 conflict 误读为需人工 reconcile，并重复了未变化的请求，还对 status 做了本地摘要。完整失败保留在 `real-model-01.log` / `real-model-01`。已补充原 owner 的准确 revision 诊断和本命令帮助，没有自动刷新 revision、放宽并发校验或掩盖第一次失败；之后正常短路径通过。

本轮没有修改业务 Room、重派真实任务或写入真实 Hub，没有提交、部署或服务重启。Mac / Linux 日常服务均未由本轮升级为新构建。完整模型/Hub/浏览器、合入/完成及采用证据仍归 S4；S3a 通过不代表 S3b 或整个 S3/S4 完成。
