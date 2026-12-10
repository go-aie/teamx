# 协作代码评审：最小边界冻结

日期：2026-12-10。对应[方案 P1.3](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#112-p1确认能力与边界)。核对基线为 HEAD `ea33aebca42d8d84ec88b402cb8dadfe18e35525` 加工作区，保留其他在途修改。

**P1 消费者边界已冻结；Scion 目标保护未通过；Scion 安全收尾未通过。** 可继续 P2，尚不能启动完整新代码策略。此次只修改纯合同、测试和记录，没有接入 Runner／Room、生产平台能力、CLI／HTTP 或 UI，也没有更改服务或远端业务对象。

后续方案修订：主方案新增 [P3.8a 过渡路径验证与最小接入](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#p38a过渡路径验证与最小接入)，允许实测准确目标受限凭据＋保留原 claim 的组合能否满足相同安全目标。候选尚未验证，不改写本记录的原生能力结论或历史证据；若组合成立，先补充私有映射及受影响夹具，再按该组合接入，不要求上游 submit／resume 路径同时补齐。

再次修订：P3.8a 后续已实测直接受限合入及保留 claim 收尾，但缺关闭原请求恢复证据，详见[历史探针记录](scion-collaboration-code-restricted-claim.zh.md)。用户随后决定当前交付正常自动闭环、已有成功回执恢复及 unknown 安全阻塞／人工处理，更强的关闭异常自动恢复留待 Scion 增强，见[主方案第 9.4 节](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#94-当前异常恢复边界与后续增强)。以下冻结合同保留原阶段语义；后续落地须沿原完成 owner 对齐正常成功回执的持久恢复与相关夹具，无证据的 `InspectCompletion` 仍不得返回成功。此处方案调整不修改现有合同代码或追认候选准入。

## 冻结的消费者边界

沿用 [P1.1](scion-collaboration-code-contracts.zh.md) 的独立 task／repository／review 绑定、中性引用、准确准备／发布／包含性和原责任观察；依据 [P1.2](scion-collaboration-native-review-contract.zh.md) 修正如下。

| 合同 | 冻结语义 | 后续接入位置 |
| --- | --- | --- |
| `ReviewSnapshot.SameVersion` | 完整快照等值，包括观察到的目标输入；观察时间不参与身份 | 目标输入相关检查、原请求准确恢复 |
| `ReviewSnapshot.SameCandidate` | 同一 Review、准确作者 head、不透明 token、目标分支身份及状态等值；只允许同一分支 tip 前移 | 作者版本结论和首批合入前提，不能替代平台检查与合入授权 |
| `Reviews.Merge` | 原子固定授权目标分支、Review 候选和必要原生检查；允许同一目标 tip 前移；保留源分支与 merge commit 历史 | P3.5；只有评审适配推进目标 |
| `MergeResult` | 原请求／候选快照、作者 head、**真实**目标输入 `TargetBefore`、准确结果 `Result` 分开保存；pending／unknown 均不是合入 | P3.5 的原意图恢复；不能从预检旧 tip 填实际输入 |
| `VerificationSubject` | `author` 对应准确作者版本；`merge_result` 对应准确结果和原合入请求。两种 subject 不互换 | P3 在既有 Acceptance 中绑定，不建第二套 verdict owner |
| `Authority.Complete`／`InspectCompletion` | 正式收尾从 Transition 独立出来，输入准确 Task、原请求、原私有责任引用及真实 MergeResult；成功只报告来源 completed | P3.6 复用 FinishReceipt 分步收尾，不要求已失效编辑准入仍有效 |
| `ClosureGates.Check` | 分别拒绝缺少目标保护／安全收尾；两项不足同时返回；已知 unsupported 与远端 unknown 分开 | P2 在所有启动写之前接入，当前只是可执行纯合同检查 |

`FinishTask` 草案动作已移除，避免在已被 land 消费的原生责任上强求一次业务 Transition。`CompletionRequest.ClaimRef` 仍指向原服务私有责任及生命周期代次，不能因其原生句柄已失效就改绑新 claim。该引用和 Transition 的引用均不进入 JSON；原生 run、token、submission 不进入公共类型。

这些合同没有发布持久格式；Definition／Execution 版本、装配和准入必须由 P2 接入。`ClosureGates` 只表达本方案的两项收口门槛，不是完整能力预检、动态能力框架或来源注册。准备、发布、评审交接、权限、目录及其他固定流程能力仍须在 P2 分别预检，不能因两个布尔值为 true 就认为组合全部可用。

P3.4 补充任务消费者的 `Authority.InspectTransition`：只读核对原请求 ID、动作、原责任代次和准确 Review 候选；当前 edit／review grant 本身不证明某次丢响应转换成功。未知不重写、不重新 acquire。此项用于通用隔离组件，Scion 生产 Authority 贡献仍关闭，见[P3.4 记录](scion-collaboration-code-verification-p34.zh.md)。

## 快照变化、验收与重新决策

| 变化 | 作者版本结论 | 后续行为 |
| --- | --- | --- |
| 仅观察时间变化 | 保留 | 重新检查新鲜度、控制、授权和原生事实 |
| 同一目标 tip 前移，候选不变 | 纯作者检查可保留 | `SameVersion` 不匹配，原目标输入检查失效；刷新必要 checks／批准，保存实际合入输入，合入后独立验收准确结果 |
| head／token、Review 身份／来源／仓库或目标分支变化 | 失效 | 阻止沿旧结论合入，按正式补验／返工或重新授权处理；预检后的 retarget 也须被来源原子拒绝 |
| Review 关闭／外部合入、责任失效、用户 pause／stop | 不产生新准入 | 原 owner 核对事实与结清；不自动重认领或重放模型 |
| 合入结果改变，或使用另一合入请求 | 原作者结论不变为结果结论 | 原结果 subject 不匹配，必须针对准确结果重新验收 |

token 只作等值匹配；候选 token 不包含独立观察到的目标 tip。Scion 可在私有适配中组合 revision／head／target 身份形成本地比较值，但这种组合不能生成远端原子保护。若某来源采用更强的目标 tip CAS，可在目标前移时拒绝并重新决策；首批不要求所有来源提供该更强合同，也不承诺严格预验证后的自动合入。

Acceptance 仍由现有 owner 保存 delivery ID／digest、独立核验者 Membership、subject、检查、未验项处置及历史。subject 只是准确版本绑定，不能证明命令已执行。作者 subject 的目标输入相关检查仍须比较完整 Snapshot；结果 subject 必须来自已核对的 MergeApplied 回执，不能取后来目标 tip 或只用作者 head 代替。生产接入须分别校验两段有效结论与必要 checks，夹具只证明引用与失效语义。

## 正式分步收尾与恢复

顺序固定为：核对原合入事实 → 独立验收准确结果 → 正式来源完成／确认 → 本地物理结清 → 本地完成及依赖门禁。来源可能提前 completed，但本地依赖仍需结果验收、本地责任完成与准确准备包含性，不能仅依据来源 ready 解锁。

`CompletionRequest` 必须持久化原请求和参数，`Complete` 不执行合入。结果尚未通过时不调用主动完成；已合入但完成失败时保留原合入回执，后续只补完成步骤。完成丢响应或重启后只调用原请求的 `InspectCompletion`；不能再 merge、换 ID 探测、重新 acquire 或无句柄关闭。

完成适配必须证明 Task／Review／原责任生命周期／合入结果的准确关联。成功观察的 `Fact.Ref` 等于请求 Task，状态为 completed，附原完成请求、合入请求和观察时间。外部 reopen、接管、错误账号或错误生命周期不能被旧完成请求覆盖；仅看到当前 completed 也不足以证明原请求成功。原生自动完成路径同样需要证明关联、授权与恢复，不能把 submission 消失解释为 completed。

## Scion 私有映射及能力对应

原生 argv、REST 字段、账号和句柄只留在 Scion 适配／私有桥，沿既有 Workspace／Account Call 执行；Room 和核心消费上述中性合同。

| 消费能力／错误 | 原生依据或映射 | 当前结论与限制 |
| --- | --- | --- |
| 准确准备、发布、包含性 | 固定程序／账号；`switch -c --base`、任务分支发布、准确 head／树／祖先观察 | P1.2 的准备与包含性正反例已证实；并不等于 P3 受管准备／发布已接入 |
| 创建／更新与恢复 | 原 `request-id`、`create_review`／`push_revision`、原对象／准确版本，有限期 op-status | P1.2 已证实；unknown、过期或无法证明原参数时继续阻塞，不能换 ID |
| 进入评审／原责任返工 | submit → 私有 submission；resume → 新编辑句柄，服务私有责任引用保留 | P1.2 已证实；不能继续沿用退休的 editing token |
| Review 候选冲突 | `REVIEW_REVISION_MISMATCH`／`REVIEW_HEAD_MISMATCH` | 已知前提冲突，失效旧结论；不自动刷新前提后重写 |
| 原生责任丢失 | `CLAIM_LOST`／`SUBMISSION_LOST` | 私有映射为责任丢失并关闭新业务准入；消失不证明完成、不许可自动 resume／acquire。后续[阻塞定位与修复](scion-collaboration-code-blocker-diagnosis.zh.md)已补齐旧适配的 SUBMISSION_LOST 结构化分类，原生安全收尾门槛仍未通过 |
| 目标身份保护 | 当前 land 只有 expected revision／head 和 Issue guard；retarget 不增加 revision | **未通过**；客户端复合 token、人工授权、本机锁、直接 Core 写或换 REST 入口均不能补齐 |
| 合入事实与恢复 | 原 `land_review` 状态、landed tip、Review、真实目标输入／双亲与包含性 | P1.2 已证实观察路径；queued／pending／响应成功不自动等于 MergeApplied，不能据此开放目标保护不足的 Merge |
| 安全完成 | 正式原责任收尾，或已证明且授权的原生提前 completed | **未通过**；当前 auto-close=false 时 land 消费 submission 后仍 open，旧句柄 PATCH completed 被拒。release／claim complete 都不等于 Issue completed |

网络／取消发生在写入之后、结果和身份无法确认时保留 unknown；权限错误不静默切账号。已知缺能力属于写前 unsupported。两项门槛的默认值均为未通过，不能从版本号、帮助文本或夹具推断通过；P2 装配必须在创建成员、认领任务、创建 Epic 分支之前拒绝完整 launch，plan 可只读报告两项缺失。当前未注册新策略，不能声称生产 launch 已接入这项检查。

## 本轮有界官方核对

只读核对官方有限 API／约束，再查新版；没有重跑 P1.2 失败写入，没有变更现场仓库策略、业务对象、lock 或日常程序。

1. [官方写保护合同](https://scion.opencsg.com/docs/design/agent-write-guards/)声明的 REST land 与原生 LandReview 共用 expected revision／head 和 Issue guard，并非独立的目标身份 CAS。官方 Review 可改 target，现有声明不足以证明禁止漂移。
2. 通过固定官方 origin 的只读 release API 查询，列表前三项为 v0.1.35／v0.1.34／v0.1.33，最新仍为 [v0.1.35](https://scion.opencsg.com/OpenCSG/scion-team/scion/releases/v0.1.35)。随后用本地已有官方 0.1.35 CLI 的只读 `cat`，读取 **v0.1.35 tag** 的 review.proto、issue.proto、issue-claims.md 及当前 main 的 review.proto；未沿用目录名称作为版本证明。归档摘要与已有 SHA256SUMS 核对，没有安装或编译候选。
3. v0.1.35 与当前 main 的 `LandReviewRequest` 均未包含 expected target 身份字段；v0.1.35 Issue API 没有 land 后按原 submission 完成 Issue 的独立操作。[官方责任合同](https://scion.opencsg.com/docs/design/issue-claims/)区分 claim、submission 和 Issue 状态，与 P1.2 阻塞一致。接口字段检查不能证明所有官方约束均不存在，但本轮未找到可证明保护 target 的官方替代路径。
4. [原生自动关闭](https://scion.opencsg.com/docs/guide/hub/)依赖仓库 opt-in、closing link 及默认分支。它可作限定配置下的后续研究线索，未证明本方案“任务先合入专属非默认 Epic 分支”的安全收尾，不能作为当前完整组合候选；本轮没有开启设置或执行探针。

结论：**当前无已证明可放行两项门槛的官方路径，等待明确官方变化；无需在相同版本／条件下循环重探。** v0.1.35 不是已解决缺口的候选，不因版本较新就更换生产 lock。若只提供配置受限的自动关闭候选，必须先说明它如何覆盖专属 Epic 分支，并在获得隔离目标的明确授权后验证。

私有证据位于 `.local/scion-code-contract-freeze-20261210/`：release 响应、四份新读源文件、程序／归档摘要和核对汇总；不包含凭据。release 枚举首次无认证请求被拒，随后仅对固定官方 API 使用已有选中 origin 的凭据进行只读查询，凭据临时副本已清理。GitHub 镜像查询返回 404，未把镜像不可读当作无新版依据。

## 最小上游需求与复验触发条件

| 门槛 | 最小官方合同 | 定向复验与退出条件 |
| --- | --- | --- |
| 目标保护 | 在持久合入意图及执行中原子绑定 expected target 分支身份、准确 Review revision／head 和必要 checks；或有可验证的原生规则阻止 target 改变。绑定须进入原请求幂等指纹／只读恢复，排队路径也保持；允许同一目标 tip 前移并返回真实输入及结果 | 官方明确新增参数／约束及支持它的 CLI／Hub 组合后，在隔离目标复现“预检后 retarget”；必须拒绝且两目标均无错误推进，再验准确候选、merge commit／源分支、实际输入／结果和丢响应恢复。任一不满足仍为未通过 |
| 安全收尾 | 合入后保留可按原 Issue／责任／Review／生命周期完成的正式能力，或对专属 Epic 分支也可用且已授权的原生自动完成；必须拒绝错误身份、接管和外部 reopen，有原完成意图的只读恢复依据 | 官方明确协议或能覆盖本方案的配置路径后，只复验准确任务完成、错误身份／接管／reopen 拒绝、响应丢失／重启恢复、一次合入，以及提前 completed 不解锁本地依赖。任一不满足仍为未通过 |

不要求严格预验证候选的 target-tip CAS，也不私改 scn、不绕到无句柄人工关闭，不自动发送上游消息。若有新证据改变冻结语义，先更新合同、相关夹具与本记录，再继续接入。

## 验证与阶段出口

合同夹具保持三类不同来源、不透明非整数 token、无 Scion submission 的原责任。覆盖 retarget 拒绝且零合入写、同一目标前移与真实 TargetBefore、作者／结果 subject 不互换、结果／合入请求变化使结论失效、任务完成失败与丢响应不重合入、原身份／结果替换和外部 reopen 拒绝，以及两项门槛的四种组合和私有引用不泄露。

这些是合同用例，不是实际 Git／Scion CAS、排他责任、原生安全收尾或生产 launch 准入证明。真实合同事实沿用 P1.2，新增官方能力核对只读；本轮没有模型、浏览器或发行安装验收。

验证结果：

- `go test ./internal/app/collaboration/... ./internal/architecture -count=1 -timeout=3m`：通过。
- `go test -race ./internal/app/collaboration/... -count=1 -timeout=3m`：通过；最后补充接管后恢复拒绝用例后，对 codeapi／taskapi 再执行定向 race，通过。
- `go test ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/platform/scion -count=1 -timeout=3m`：通过。
- 本轮合同文件格式与 `git diff --check`：通过。首次架构检查发现错误信息格式化引入了纯合同包不允许的 strings 依赖；已去掉该依赖，未放宽架构规则，随后复验通过。

P1 边界冻结、Scion 目标保护、安全收尾分别记录；后两项保持未通过。下一步为 P2.1，随后 P2.2／P2.3。Mac 和 Linux 日常服务均未采用本次修改；未提交或部署。
