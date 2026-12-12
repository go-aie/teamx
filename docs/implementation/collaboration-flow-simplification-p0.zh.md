# Collaboration 流程收敛 P0：固定短基线

日期：2026-12-12。对应[主方案 P0／§9.1](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#91-p0-固定内容)。**P0 已完成；P1a、P2、P1b、P3a 及以后阶段未实施。** 本轮固定源码、权限、正常调用链、历史真实失败与比较口径，不改变业务合同、角色、提示词或持久格式。

私有产物：`.local/acceptance/collaboration-flow-p0-20261212-01/`。完整 Instructions、journal、模型／工具文本留在该忽略目录，不进入版本库。未运行新的真实模型或平台写入，未部署、重启或切换 Mac／Linux 日常服务。

## 1. 源码与差异

实际固定 HEAD 为 `1cb30c54a5c930ed6ba877e58af9430f545b39fd`（`fix: streamline collaboration notifications`）。方案起草时的 `154ff16` 已不是当前基线；人工提醒、Lead 沟通和原合入只读观察已进入上述提交。

| 产物 | 固定内容 |
| --- | --- |
| `checkout/`、`source-manifest.json` | 3,322 个文件、32,711,830 B，逐文件 SHA-256／大小／跟踪状态；已跟踪文件的实际工作区字节及相关未跟踪文档、源码、夹具。不复制忽略的运行配置、凭据和缓存 |
| `git-head.txt`、`git-status.txt`、`tracked-worktree.patch` | 起始 HEAD、完整状态、相对 HEAD 的已跟踪差异；既有三份文档修改及未跟踪方案／测试独立保留，不覆盖并行工作 |
| `environment.json` | Go 1.27.1、Python 3.14.3、Darwin arm64；组件检查在固定副本执行 |
| `historical-source-comparison.json` | 当前 313 个相关文件与 S4 source05／P4 followup candidate 比较：180／213 个相同，133／100 个不同或历史清单缺失。范围为 collaboration core、Room 协作入口／指导装配、DSH 与 Scion 适配，不是全仓差异统计 |
| `history/`、`historical-evidence-manifest.json` | 319 份历史证据及发生变化的相关旧源码，逐文件记录来源与 hash；S4 五个完整 journal／Instructions、隔离后端 provenance、archive05 失败报告、旧 P0 race 日志，以及 P4 followup 全部 36 个 Session 的 journal／Instructions 与提取记录均保留 |

初始源码清单 SHA-256：`54e32ff775fcd8fb48933b10c27419433343b6fa913c6eb83a3e0ba3b8a8bfcc`；初始 diff SHA-256：`2bcb4f04382200efe428b4a525f9bac8fdb4ce4176bcc87a98d93095fe87721d`。本 P0 记录及方案状态更新在初始快照之后产生，不回写初始清单。后续实施须核对固定字节及新的差异，不能仅用 HEAD 重现当前工作区。

## 2. 当前流程与权限 owner

下列应用路径以 `internal/app/collaboration/` 为前缀，Room 路径以 `internal/room/` 为前缀；描述的是当前实现。

| 边界 | 当前链路与事实 | 后续移动／删除／保留 |
| --- | --- | --- |
| Room 调度 | `collaboration_dispatch.go:dispatchCollaboration` 维护任务图、派发／退役；`advanceCollaborationAutomatic` 轮转 Runner，仍区分 auto 的 `AdvanceAutomatic` 与 strict 的 `RefreshCodeReview` | P1a 仅明确交付接缝；P1b 才移出宿主的单项模式／步骤选择。保留图、容量、公平预算与控制重验 |
| 单项自动推进 | `code_advance.go:AdvanceAutomatic` 先识别控制、原未决操作和原 finish，再经 `CodeReviewNext` 选择 submit／merge／finish；每次最多一个业务副作用步骤 | P1b 归入单一显式主线并删除旧分派判断；不复制准入或增加持久 WorkflowPhase |
| worker 提交 | 生产 CLI → 认证 HTTP／`collaboration_execution.go` → `PublishCommit/Publish` → `Review` → `DeliverReferences/DeliverRevision`；模型目前分别发起三项操作并搬运 publication／Review 引用 | P1a 整理原边界，P2 才组合提交；原子回执唯一，不能靠外层命令串调用冒充完成 |
| auto 普通子任务 | 有效 delivery／author_checks → 服务 `SubmitAutomatic`／作者结清 → 原授权及 native gates 下合入 → `FinishAutomatic` 核对准确结果／包含事实、完成并结清 | 保留无需 Lead 常规验收的语义；准确结果事实不冒充独立测试 |
| strict／最终集成 | Lead 独立检查作者版本，保存 ready → finish submit；保存有效作者 accepted → 明确 merge；独立检查实际 merge result → 结果 accepted → finish close_completed | P3a 才移走两次机械 finish；真实验证、显式 merge 和最终授权保留。最终任务在 auto 策略下也走此链 |
| 返工 | request_changes 绑定准确当前交付及技术依据，沿原 Assignment／Membership／基线／Review 继续；新 delivery 显式 supersedes，补验可同 commit，代码返工须新版本 | P2 不自行选 latest、替换成员或修改旧请求 revision；保留原恢复合同 |
| 原请求观察 | `code_merge.go:ObservePendingMerge` 只核对已发出的 pending／unknown 合入，可观察已暂停责任的原结果，但不解除暂停、不改控制代次、不新发合入或完成 | 保留原只读 owner；其他 unknown 写入仍走原 operator 恢复，不新增第二个 land 入口 |
| 人工提醒 | 原通知 → 同类事实事件给 Lead → 对仍需人的事项公开说明；两分钟后一次有界兜底。unknown 合入有一分钟原请求观察窗口，重启不延长 | 保留 notice／消息引用、授权与 grace；不退回所有 unknown 立即催人 |
| 只读投影 | CodeReviewNext、ProjectProgress、guidance、compact view 和 UI 解释原事实；HTTP／operator／status --detail 保留完整回执，Agent 保留当前及全部未决记录 | P1b 整理重复解释，写入仍重验；查询不推进、不授予写权限 |
| 运行时结清 | TurnFinished、publishCodeAdmission、ExecutionHost 的输入／Session／工具结清及 CanArchive 决定责任结束和名额释放 | P2 才识别活动 submission，避免工具等待自身或回合结束重启 worker；不新增运行时 owner |

预算同时固定：Room tick 10s、单轮 45s；原自动推进批次最多 20s，每个 Runner 步骤 5s。权限继续来自冻结 Definition／CodePolicy、原发起人及匹配的 final authorization、准确成员、工具／账号授权、执行责任、控制代次和 native gates。CodeNext、角色文字、普通聊天及技术结论不替代这些依据。task_branch／non_code 保留原流程。

## 3. P1a 三项交付边界与消费者

| 原入口 | 锁／I/O／回执事实 | P1a／P2 必须保持 |
| --- | --- | --- |
| `code_inputs.go:PublishCommit` → `code_publication.go:Publish` | 短引用适配先锁内恢复原 repository，解锁后调用 Publish；Publish 锁内比原 ID／revision／完整 head、准入并先保存 pending；`publicationIO` 消耗锁，释放锁后在原可取消槽进行 I/O | 不持 mu 再调用公开加锁方法；不读 HEAD；保存请求后只能原 InspectPublication 恢复，未知不重新 Publish |
| `code_review.go:Review` → `reviewIO` | 锁内比较原 ID／revision／完整 Input，绑定准确成功 publication，更新保留第一次原 Review；先保存原请求，再沿与 publication 共用的 preparationCancel／preparationDone 槽执行 I/O | 不将新组合意图替代原子回执，不重发未知 Review；pause／stop 取消并物理 join 原槽，控制代次变化重验 |
| `code_inputs.go:DeliverReferences` → `acceptance.go:DeliverRevision` | 锁内按准确引用或历史 delivery 恢复完整输入，解锁后进入原校验；`inspectCodeDelivery` 复用原 I/O 槽核对 branch／Review／依赖／责任；随后 DeliverRevision 取得 controlMu 和 mu，再验准入并保存 | 原 receipt 比较优先；远端读取仍必要。组合不得以 latest 代替固定引用，不得递归占用原 I/O 槽或持 controlMu 调用再次获取该锁的入口 |

P1a 不需要先改自动合入、CodeReviewNext 的全部阶段或 transition／completion。P2 的交付推进应接入原 retained dispatcher／Runner，在原预算内处理活动 submission；接纳 HTTP 保存意图后唤醒原 owner，不能在 worker 提交工具返回前同步等待其 Session／工具结清。上述是后续接缝约束，本轮未新增空 planner、后台写入或 submission。

三项原命令仍有默认 worker、旧冻结／自定义角色、原请求恢复、CLI／HTTP、Scion managed-code 和模型夹具消费者。后续须同步 `collaboration_cli.go`、相关 help／code input、`collaboration_agent_view.go`、`collaboration_defaults.go`、公共 guide 与 managed-code。旧入口只在无旧请求／活跃角色消费者后才能移除，不以压低命令数破坏恢复。

## 4. 当前格式与后续版本分配

当前 `CodeDefinitionVersion=3`、`CodePolicyVersion=2`；Definition v2／Policy v1 保留旧 strict 语义，无 CodePolicy 的 Definition 为 v0。`Execution.ValidateFormat` 接受 v1—v3；新代码执行建 v2，通知扩展可升 v3，不能把 v3 当作新流程语义。

在本基线上分配后续版本，**本轮未启用**：

| 阶段 | 版本与兼容决策 |
| --- | --- |
| P1a／P1b | 不改变格式；P1b 也不改变届时已实现的 P2 步骤语义 |
| P2 | 新代码执行使用 Execution v4 承载 submission；旧 v1—v3 不推断／补写 submission，继续原入口。Definition 保持 v3，不提前授予 reviewed 后台交接／完成语义；旧程序明确拒绝 v4 |
| P3a | 新协作使用 Definition v4 冻结服务交接／收尾语义，Execution v5 承载真实 service actor／reviewed basis 扩展；Policy v2 的模式选择与人类授权含义保留。Definition v2／v3、Execution v1—v4 继续旧合同 |

若实施前另有格式变更占用版本，先核对再更新分配；不能以缺字段默认启用新语义。P3a 必须调整 `validateCodePolicyFormat` 当前对 Definition v3 的精确判断及加载／启动消费者，不能只改常量。

P2 格式消费者已定位：`execution.go` 的 Execution／ExecutionView、JSON clone、加载和 TurnFinished；`execution_format.go`；`acceptance.go:idUsed`／`executionCapacity`；`code_inputs.go` 的历史引用恢复；Room `collaboration_execution.go` 的新建／保存／通知与 `collaboration_agent_view.go`；`code_preparation.go:publishCodeAdmission` 及宿主运行时准入。`operation_notice.go` 当前新增通知时直接赋值 Version=3，P2 必须同步防止新格式被降回 v3。原容量总额为 `(8 MiB - 64 KiB)`，已有 delivery／merge 各 32、transition 128、finish 64 上限；新历史须纳入原预算，不裁掉未决记录。冻结角色和恢复 Session 不重写、不强制轮换。

## 5. 模型、工具与实际 Instructions

历史 [S4 完整旅程](collaboration-scion-agent-simplification-s4.zh.md)：真实 DSH／`deepseek-v4.1-flash-1017`，五个业务 Session，官方 Scion CLI 0.1.33／Core 0.1.35／隔离 Hub；归档组合 gitlab／lark／scion、file-dsh/v1、legacy-full/v1。实际每份工具定义 30 项、25,009 B；原 `acceptance-link.json` 关联固定源码、程序和后端 provenance，不是当前新构建、公共 Hub 或日常服务证据。

历史 [P4 定向补验收](agent-cognitive-load-reduction-p4-followup.zh.md)：同名真实模型，但为受控任务平台、生产认证 CLI／HTTP／Runner；每份 23 个工具、定义 20,887 B、schema 12,385 B。两侧各 18 个 Session，完整门禁 11/18 → 14/18，包含失败，不是统计成功率；不与 S4 混作配对成本对照。原配置指纹、完整 journal、实际 Instructions、contexts／usage 与工具记录均已固定。

当前 Instructions 由固定副本现有 `TestSharedGuidanceInEffectiveSessionInstructions` 记录。一次性 Go test overlay 仅在原 factory 收到 Options.Instructions 时保存全文，不修改角色、公共指南、测试身份或装配路径；overlay 与映射留存。3 种 transport × 6 种角色全部通过：

| 角色／实际 Instructions UTF-8 B | legacy | CLI | HTTP |
| --- | ---: | ---: | ---: |
| 默认助理 | 33,565 | 36,984 | 36,869 |
| 当前 Lead | 31,981 | 35,400 | 35,285 |
| 当前 worker | 32,019 | 35,438 | 35,323 |
| 自定义角色 | 30,040 | 33,459 | 33,344 |
| 冻结旧 Lead | 33,378 | 36,797 | 36,682 |
| 冻结旧 worker | 32,787 | 36,206 | 36,091 |

全文／hash 见 `instructions/`、`instructions-manifest.json`，日志为 `instructions-race.log`。这是当前 factory 交付证据，不证明真实模型或日常 Session 已采用；未来配对须固定同角色、身份及 transport，不能只比较公共 guide 长度。

## 6. 正常调用链与具名失败

S4 一条正常 worker publish／review／delivery 分别定位 `call_00_6m5ckjslshmjyngm8pd5ra4t`、`call_00_jjsx7iyl0fnkc5898l0jf83w`、`call_00_fwcyo9e0tj9kqyx5jbgmaq4z`；完整 shell／结果及 Lead 的 ready、submit、accepted、merge、结果验收、close 在 `normal-chain-private.json` 和原工具记录中。当前 auto 的正常链由本轮确定性测试证明，不用旧 strict 旅程代替其真实模型样本。

| 样本 | 原轨迹与后续比较边界 |
| --- | --- |
| P4 候选 missing 02：错误 Assignment | `call_00_gyp156s0t4l3r9udraevrrvc` 将交付 ID 用作 Assignment，被原身份校验拒绝，样本未保存结论；不能放宽身份或将较早退出计成节省 |
| P4 对照 ended-attempt 03：结束后新 finish | `call_00_pijc0ihq9nw1ijgngaxadda9` 新建 close，返回 operation_conflict 并指向已完成的原 finish；P3a 观察机械 finish 是否减少，不能将不同请求静默当成功 |
| P4 对照 JSON 03：坏输入纠正 | `call_00_sftldvsce81tv2gt2hgpdgyw` 本地解析拒绝后修正输入提交；失败、修正、help、解析全部计入，不归因为平台不可用，不由夹具代写输入 |
| P4 对照 receipt-loss 03：合法恢复及重复检查 | `call_00_2f6ky23shhjwhd2qq10pxak5` EOF，`call_00_ok20nnu6kl2vqrrj67gx79r5` 原请求取回回执；完整场景仍因重复检查失败。合法恢复与无效重试分开计，最终业务保存不抹去失败 |
| S4：未修正漏项循环 | `call_00_ybzansfuv582sbqrd39nhtbt` 内三次提交相同缺项均 not_applied，随后补原 index／original 才成功；循环按三次计，不能隐藏两次无效重试，也不声称当前诊断仍缺 index |
| S4：已有最终授权仍索取 | archive05 未使用已保存 bounded grant 而超时，原报告 failed；archive06 补齐指导及原授权交接后完成。保留失败及显式阶段干预，不称全程无人干预 |

前四项原调用在 `problem-samples-private.json`；S4 样本沿 `history/s4/problem-samples-private.json`、原阶段记录及 journal 定位。P4 的环境／私有状态探索、额外 overview 等其余失败亦留在全部 36 份证据中，没有只保留成功子集。

## 7. 比较口径、验证与出口

S4 五个 journal 使用当前冻结提取器重新离线提取，162 条完整工具记录在忽略复制后的 journal 路径时逐条一致：参数 140,843 B、完整结果 324,919 B，缺失结果 0、tool isError 1。字面 CLI 匹配 237；原逐调用审计展开别名／循环、排除未执行分支后，实际 CLI 244，含 help 32、发现／Skill 8、status／overview 59。字节不是 token 或费用，237 不能代替实际调用数。

后续比较固定口径：

1. 两侧同任务、模型／工具定义、角色／Instructions、transport、初始版本、约束、验证强度及故障条件。auto 不增加 Lead 常规验收；strict／最终任务不删独立作者及结果验证。
2. journal＋callId 去重模型工具，展开 shell、别名、分支、循环统计实际命令；帮助、查询、坏输入、拒绝、失败、原请求恢复和阶段干预全计入。
3. 保存完整参数／结果及 provider 原始 input／output／cacheRead／total usage，按原 message ID 去重。Instructions 每 Session 一次；动态文本和 schema 分列，不与重复包装相加，不按字节推 token。
4. 先核对完整功能／安全门禁，再比较成本；失败提前结束不算收益。历史轨迹只作归因，源码差异已记录；无配对证据仍写“成本收益未证明”。

本轮只做定向组件检查，不重跑广泛历史矩阵或新建模型采样。42 个顶层测试、含子测试的 183 个测试节点全部通过；`verification-final.json` 保存准确命令、退出码、实际命中测试数和日志 hash：

| 固定副本检查 | 覆盖与结果 |
| --- | --- |
| `owner-race.log` | 12 项：auto 步骤预算／依赖、控制优先／等待、重启／原请求恢复、拒绝与补验、结果失败、strict／final 限制、CodeNext 和格式；通过 |
| `room-race.log` | 14 项：保留调度 owner、唤醒／公平预算、持久控制、strict guidance、只读 Progress／操作投影、Lead 提醒／兜底及原操作核对；通过 |
| `merge-observation-race.log` | 原合入丢响应后只读确认、仍 unknown、暂停、恢复拒绝、错误证明；不重合入、不解除暂停、不完成或归档；通过 |
| `instructions-race.log` | 18 组实际 factory Instructions 及全部既有断言；通过 |
| `frozen-session-race.log` | 恢复冻结 Instructions／新代次、变更合同或无效证据拒绝；两项通过 |
| `architecture-race.log` | 现有 Collaboration 分层边界；通过 |
| `delivery-boundary-race.log`、`delivery-wire-race.log` | 8＋3 项：三项原操作的真实本地 Git／绑定、丢响应与保存失败只读恢复、I/O 暂停、delivery 原回执／准确引用／返工重启及认证 CLI／HTTP／旧路径隔离；全部通过 |
| `s4-reextract.json` | 原五个 journal 与 162 条完整工具记录复核一致；仅离线提取 |

既有失败不改写：S4 平台根 Skill 64 KiB 检查失败、P4 followup 候选 14/18 未过采用门禁、旧 P0 在 `codeAcceptanceFixture` 运行后替换 Authority 的 race 记录继续保留；本轮定向通过不证明这些全局问题消失，不为此扩建或修复无关范围。

最终 `source-integrity-final.json` 核对固定副本与共享工作区的初始 3,322 个路径，本轮两份 P0 文档单列。P0 出口是可复现的流程／权限／失败基线和比较口径，下一阶段为 P1a；P1b／P3a 不是首批前置。模型收益、真实 Scion 联合旅程、浏览器、安装包、Linux／多用户及日常服务采用均未由本轮验收。
