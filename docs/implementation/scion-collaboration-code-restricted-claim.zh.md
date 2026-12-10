# 协作代码评审：受限目标凭据与保留原 claim 验证

后续状态：本记录保留当时结论；调整恢复范围后的 P3.8a 继续实施已完成固定隔离组合验证与最小接入，见[最新 P3.8a 记录](scion-collaboration-code-retained-claim-p38a.zh.md)。正式入口仍待 P3.8b，以下“未接入”等表述属于本轮历史状态。

日期：2026-12-10。对应[方案 P3.8a](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#p38a过渡路径验证与最小接入)。基线 HEAD `5a6f561f1c3a9e29c73a80ec30cb843fa1d8d940` 加已有混合工作区，保留其他在途修改。

**按当时完整自动恢复标准，有界真实验证已执行，候选未通过，停止接入。** 当前官方能力能完成直接受限目标合入、保留原 claim、准确结果独立核验及原 fence 关闭 Issue；但关闭响应丢失后，未找到能证明原完成请求／生命周期的只读回执。没有把当前 completed 或同一账号的关闭事件升级成 `CompletionObservation`。P3.8b／P4 仍未通过。

后续用户决策：更强的关闭异常自动恢复留待 Scion 增强，当前按“正常自动闭环、已有成功回执恢复、缺证据异常安全阻塞并提示人工处理”继续，见[主方案第 9.4 节](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#94-当前异常恢复边界与后续增强)。因此本记录的关闭恢复缺口不再单独阻止后续验证；下文保留原探针事实、当时停止结论及 `candidate_eligible=false`，不改写为调整后范围已通过。目标权限、控制／重启、正常成功回执恢复和最小接入仍待实施；本次只调整方案。

## 探针可行性

新增 opt-in 原生探针 `internal/platform/scion/restricted_claim_real_test.go`，入口 `TestNativeRestrictedTargetRetainedClaimRealHub`。复用现有 `taskHubProbe`、固定官方 `scn 0.1.33`、已选账号的临时私有凭据副本和原责任操作；不启动 Agent／Runner，不修改现场仓库设置。写入只针对新建合成分支、Issue、Review 和短期 token。

| 检查项 | 本轮实证 | 边界 |
| --- | --- | --- |
| 合法签发与准确权限 | 原账号可签发同主体 PAT，scope 只有准确仓库和本次 Epic 分支、最高 land、TTL 10 分钟；受限凭据独立 whoami 核对同主体 | 无通配符；不同时允许最终目标。未验证最终集成凭据或生产凭据 owner |
| 直接 retarget 拒绝 | 创建 Review 后把目标 A 改为合成 B，revision／head 保持不变；沿旧快照用受限 token land 被拒，A／B 均未推进 | 只证明请求前 retarget 的直接路径；不计排队／后台／重启保护已通过 |
| 准确目标合入及恢复 | 恢复 A 后用同一受限 token 单次 land 成功；丢弃消费侧响应，新的 CLI 调用仅查原 request-id 的 op-status；核对真实结果、两父提交和实际目标输入，源分支保留、B 未推进 | 直接成功不推出后台授权范围正确；不是 Hub 重启测试 |
| 保留原 claim | 不调用 submit／resume；创建 Review 后和 land 后均沿原 run／fence 续租成功，原任务仍 open、原 claim 仍 owned，无 submission | 原生能力探针；未装配 TeamX 维护循环、正式返工或作者工具结清 |
| 准确结果与关闭 | 新目录 clone 合成目标，准确 head、干净工作区和合成文件核验通过；随后原任务凭据携原 run／fence PATCH completed 成功，claim 被结清 | 不是模型独立核验或本地依赖门禁验收；合入凭据与任务凭据各守原职责，未用宽权限重试 land |
| 关闭丢响应反例 | 消费侧丢弃原 fenced close 响应后只读观察；另一合成任务在原 claim 有效时由同账号外部关闭，未发该任务的原 fenced close，仍得到 completed／closed actor／detail=completed | 两个任务的身份、时间、完整响应不同；相同结果摘要不证明同一次原请求，不能据此恢复成功 |
| 外部 reopen | 原任务 reopen 后，单独负向探针携旧 run／fence 关闭被明确 `409 CLAIM_LOST` 拒绝，任务保持 open；不重新 acquire | 这是旧 fence 的拒绝测试，不是 unknown 写的恢复重放；不能代替关闭回执 |

[官方 scoped token 说明](https://scion.opencsg.com/docs/guide/auth/#scoped-tokens)只作为签发／权限语义参考，具体可用性来自本轮真实调用；不会从文档或 CLI help 推断完整安全门槛通过。

## 关闭恢复缺口与复杂度出口

本轮认证读取官方 main，随后固定到不可变版本 `c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d` 读取源码。`proto/scion/hub/v1/issue.proto` 和 `hub/store/src/issues.rs` 与此前阻塞定位所用版本的字节及 SHA-256 相同，没有将 main 名称当作固定版本。

- `issue.proto:506` 的 `UpdateIssueRequest` 接受准确 Issue、run／fence 和状态等字段；没有原关闭请求 ID、Review／合入结果绑定或相应的完成操作查询。创建 Issue 的幂等协议和 Review 的 op-status 不能移用为关闭回执。
- `issues.rs:2782` 校验 actor／run／fence／有效租约；`issues.rs:3038` 关闭时记录普通 closed 时间线并结束 claim。普通 fenced close 未使用 `landed_review` 路径的准确 Review 关联事件。
- 本轮真实反例中，原 fenced close 和同主体外部关闭都能产生 `closed/completed`、同 actor、`detail=completed` 的摘要。仅有这些事实无法满足 `taskapi.Authority.InspectCompletion` 的原请求／生命周期证明；本地预先保存 intent 或 heartbeat marker 也不能把外部关闭证明成该请求的成功。

这与原生 submit／land 消费 submission 的旧缺口分开记录：**保留 claim 确实解决了本轮直接 land 后没有原编辑句柄的问题，但未证明可恢复的完整完成合同。** 不能因为 PATCH 成功就将 `SafeCodeCompletion` 改为 true。

按当时要求，完整弥补该缺口不属于补一个 Scion 工厂或宿主调用即可完成的小改动。自行增加来源侧完成协议／账本，或让通用 `InspectCompletion` 无证据返回成功，都超出边界，因此该轮停止候选，未建设受限凭据生产 owner、临时 Authority 映射或宿主装配。后续调整仅后置无证据时的自动成功恢复，仍要求 unknown 封闭；实现可沿原 FinishReceipt 对齐正常成功回执及其持久恢复，不新增完成账本或模式选择器。

停止后未执行：排队／后台和 Hub 重启的 retarget 竞争、完整正式返工、错误账号、租约到期／接管、token 到期、暂停／停止、关闭原请求成功恢复、本地依赖门禁、最终目标独立凭据／人类授权组合。它们均为**未验**，不因直接路径部分成功而通过。本轮也不声称已证明后台范围绕过或整个协议不可修复。

原关闭请求自动恢复的后续复验条件：官方提供能证明准确 Task／原 run 代次／完成请求／Review／合入结果的关闭回执与只读查询，或对现有官方接口给出可复现的同等原请求证明，再定向验证关闭丢响应、外部关闭／reopen／接管及错误对象。相同版本／条件下不重复探测这个缺口。

当前继续实施不以上述增强为前置：按调整后的 P3.8a 补剩余真实探针，将关闭丢响应的预期定为 unknown 安全阻塞；另证明正常成功回执持久化后的恢复、当前冲突核对、人工处理指引及不提前解锁。目标权限和其余安全门槛仍须实证，可行且符合复杂度边界才最小装配。若选未来原生交接路径，用该路径自己的证据。

## 验证与清理

真实探针最终运行通过，耗时 37.79s；通过表示准确观察了上述事实和缺口，记录中的 `candidate_eligible=false`，不是完整组合验收通过。复验命令：

```sh
TEAMX_SCION_TEST_RESTRICTED_CLAIM=1 \
TEAMX_SCN_BIN=/absolute/path/to/scn \
TEAMX_SCION_INSTANCE=https://selected-instance.example \
TEAMX_SCION_REPO=org/isolated-test-repository \
TEAMX_SCION_SUBJECT=selected-subject \
TEAMX_SCION_TEST_CREDENTIALS=/absolute/path/to/selected-credentials.json \
TEAMX_SCION_TEST_OUTPUT_DIR=/absolute/path/to/new-private-evidence \
go test -tags=e2e ./internal/platform/scion \
  -run '^TestNativeRestrictedTargetRetainedClaimRealHub$' -count=1 -v -timeout=4m
```

凭据必须有合法签发及合成目标操作权限；输出目录必须全新，basename 为原探针允许的 ASCII 字符。原生句柄只保存在私有证据；token 正文不进入 argv／日志／报告，签发回执去除 token 后保存，私有凭据副本随测试清除。

组件回归通过：

- `go test -race -tags=e2e ./internal/platform/scion -count=1 -timeout=3m`：18.783s；含新探针编译与非 opt-in 跳过，不是第二轮真实 Hub 写入。
- `go test -race ./internal/app/builtinplatforms/scion ./internal/app/platforms ./internal/room -run 'Test(CodeEntry|CollaborationCode|CodePolicy|ScionCode|CodeSources|CodeBindings)' -count=1 -timeout=5m`：Scion 应用适配 4.573s、Room 7.718s；Catalog 包在该过滤下无匹配测试，不记为 Catalog 行为验收。覆盖正式入口继续拒绝及旧流程隔离，未做完整 Room／核心／前端验收。
- `go test -race ./internal/app/platforms ./internal/architecture -count=1 -timeout=3m`：Catalog 整包 1.351s、架构检查 4.460s，通过。
- 新 Go 文件 `gofmt -l`、`git diff --check`：通过。

私有证据：`.local/scion-restricted-claim-20261210-{01,02,03}/`，最终轮为 `03`；每轮有 `cleanup.json`。固定官方源文件、SHA-256 与探针文件摘要保存在 `.local/scion-restricted-claim-20261210-source/summary.json`；日志在 `/tmp/teamx-scion-restricted-claim-{real,real-02,real-03,regression,entry,architecture}.log`。

首轮在 post-land 续租处使用了本地不允许的 checkpoint stage `verify`，写前被 `ErrTaskRequest` 拒绝；这不是 Hub 续租失败。改为已有 `test` 后第二轮通过直接路径，最终第三轮补完关闭反例和 reopen 负例。没有将本地探针错误当作上游失败。三轮临时 token 均已撤销且不在 live 列表，合成分支均已删除，Issue 全部 closed 且无 claim／submission，默认分支与输入一致。Review 保留原生 landed 历史；未完成的合成 Issue 按原清理规则 not_planned 关闭，清理不算业务完成。

## 最小接入与后续证据

最小接入：**未执行**，候选尚未获准入；没有修改生产运行时、通用合同、策略持久格式、来源注册、CLI／UI 或 lock。新增内容是有界原生探针、阶段记录及后续范围调整；原探针不因用户后置增强而自动通过新范围的全部条件。

P3.8b：仍待可闭环组合和正式宿主接通。P4：真实模型／UI／同一归档候选及 Linux 隔离矩阵均未执行，本轮不能替代。

Mac 与 Linux 日常服务均未构建、部署、升级或重启，未采用本轮新增内容。未提交。
