# P4：协作代码闭环综合验收

日期：2026-12-10—2026-12-11。对应[主方案 P4](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#115-p4综合验收)。

状态：**P4.1／P4.2／P4.3 已在固定 macOS arm64 个人部署组合完成。** 非 Scion 合同和同一最终归档的真实模型／Hub／浏览器／重启证据已关联；正常业务闭环、成功证据恢复及异常安全阻塞通过。原始旅程报告仍保留清理控制请求被拒绝的失败状态，最终结论同时依据后续只读结清审计及定向清理回归，详见下文。Mac／Linux 日常服务未更新。

## 本轮实现

- 新增非 Scion 连续合同：独立任务来源、真实 Git bare 远端及独立评审服务，串接原责任返工、同 Review 更新、旧结论拒绝、丢响应只读恢复、真实合入及持久完成。任务 scope、代码仓库与评审空间分别绑定，token 为不透明字符串；没有原生 submission、Scion 凭据或生产来源注册。
- 复用已有归档驱动和 Chromium 检查，增加完整代码策略场景。Go 入口准备隔离配置及账号，随后业务程序始终来自实际解包归档；真实源 Agent 从原会话 CLI plan／launch，worker 开发和测试，Lead 独立核验。驱动只创建合成任务、发送阶段指令、观察和断言，不代写代码、核验报告、Review、合入或完成回执。
- 补齐独立核验工具：只有冻结 Lead 能在自己的干净副本执行 `switch --detach FULL_OBJECT_ID`；Scion 私有适配校验完整版本，worker、普通分支切换、force 和创建分支仍拒绝。核心不解析 Scion argv。
- 部署显式配置的 `TEAMX_SCION_TLS_CA_FILE` 沿原验证、Workspace 和成员工具路径传递；成员声明复用原生环境映射。保留证书及主机名验证，不继承 Agent 的原生 TLS 覆盖；回归实际成员命令，避免仅验证账号探测。
- 修复受限责任维护：向 native heartbeat 只发送进度，不发送本地尚未发布或属于其他代码来源的 checkpoint 分支／版本。原代码报告仍由 Runner 保存，准确代码事实沿受管 publication／Review 核对；普通协作保持原映射。单元及六场景真实续租覆盖此边界。
- 真实入口夹具仅对 `execution_revision_conflict`＋`not_applied` 有界刷新观察，未知写入不重试。修正归档清理驱动，完成后的只读重启不再追加无必要的 control end，并确保清理失败覆盖原先待退出的成功状态。

没有新增执行后端、任务／评审来源、凭据 owner、完成账本或维护循环。

## 最终候选与组合

私有证据根为 `.local/scion-code-p4-20261210/`，不入库。`acceptance-link.json` 关联下列归档、源码清单、程序 hash、后端 provenance、业务／浏览器／重启报告、只读审计及清理记录；`acceptance-fixtures-final.json` 记录测试驱动版本。下文 `/tmp/` 日志另存于此根的 `test-logs/`，摘要见 `test-log-manifest.json`。

| 项目 | 最终值 |
| --- | --- |
| 源码 | `source03/`，由 `source02/` 叠加限定 P4 修正；`source03-manifest.json`／`source03-overlay.json` 保留逐文件依据 |
| 归档 | `packages03/teamx-dev-a900afd870d4-dirty-darwin-arm64-standard.tar.gz` |
| SHA-256 | `758fd34342a2b820a062f4b0e86cc1e2f4eeed3fc3b9be7a7f2c2cade1edd405` |
| 实际解包 | `release03/teamx-dev-a900afd870d4-dirty-darwin-arm64-standard/` |
| 打包／冒烟 | 完整通过，237.75s；其中完整冒烟 142.56s |
| 后端 | 官方 CLI 0.1.33、Core 0.1.35、固定官方源码构建 Hub；`hub04/provenance.json` 的二进制 hash 与 P3.8a／P3.8b 一致 |
| Hub 源码 | `c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d` |
| 环境 | macOS arm64 standard；独立回环端口、PostgreSQL、CA、账号和合成仓库；不使用公共 Hub 或日常仓库 |

源码快照来自含其他在途改动的共享工作区，未替它们提交或部署。第三候选只叠加所列 P4 修正，未继续吸收其他生产改动。其一个无关删除测试误随共享工作区更新，引用了冻结生产源码尚无的方法；通过 `candidate03-test-overlay.json` 恢复第二候选对应测试并增加一行测试夹具状态恢复。该 overlay 仅用于测试编译／清理，不改变任何生产源码或归档字节。首次编译失败日志保留。

## P4.1：非 Scion 解耦

`TestCodeWorkflowIndependentGitContract` 通过公共 NewRunner 恢复完整宿主，准备、发布、包含性及实际目标更新作用于真实 Git；从独立结果副本验收后正式完成。跨重启保持原 Assignment／Membership／Baseline／Review，核对不重认领、不重复 create／merge／complete。

核心回归覆盖准确准备、过期 Review／head／target／token 拒绝、独立核验身份、正式返工、共享目标、最终授权、准确结果验收、提前来源完成、依赖及本地结清门禁。`TestCollaborationTaskSourceSelectedComposition` 检查空选择、仅其他平台和外部工具不能取得 Scion 来源，缺能力组合明确拒绝。架构检查确认核心不依赖原生提供方、DSH、Room 或 Catalog。

| 检查 | 实际结果 |
| --- | --- |
| 核心／CodeAPI／TaskAPI、Catalog、Scion 两层及架构完整 race | 通过；核心 296.822s；`/tmp/teamx-p4-contract-race.log`；最终候选通用核心未变 |
| 最终候选连续 Git 合同 race | 通过，8.234s；`/tmp/teamx-p4-contract-candidate03.log` |
| 最终候选 Catalog／Scion 两层／wrapper／架构 race | 通过；`/tmp/teamx-p4-adapters-candidate03.log` |
| 前端全组 | 1,193 项通过；`/tmp/teamx-p4-web-final.log`；第二、三候选对应前端字节相同 |
| 第一候选 Room 协作相关 race | 通过，530.125s；不冒充最终候选结果 |
| 第二候选 Room 协作相关 race | 598.127s，唯一失败为无关删除测试清理时未恢复夹具状态；其余所选用例通过，无 race 报告；`/tmp/teamx-p4-room-final-race.log` |
| 删除夹具定向复验 | 在冻结生产源码上通过一行测试恢复 overlay 复验，1.701s；`/tmp/teamx-p4-deletion-fixture-overlay02.log` |
| 最终候选 Room 装配／宿主／成员 CA／Usage／删除夹具 | 使用上述 test-only overlay，通过，27.661s；`/tmp/teamx-p4-room-candidate03-focused02.log` |

## P4.2：真实模型、Hub、UI 和归档

`archive04/` 是最终候选的完整实际旅程。真实源 Agent 经认证 CLI 创建并启动完整策略；两个 worker 的原始模型 turn 确实重叠。任务、代码和评审绑定分别提交，最终目标授权在 launch 前给定。

1. worker 在各自原 Workspace 开发、测试、提交，经原受管路径发布和创建 Review；Lead 在自己的副本切到准确作者版本并实际执行测试，产生具名核验报告。
2. Alpha 经正式返工，保留原 Assignment／Membership／Baseline／Review，改为 `ALPHA_V2`。原作者结论再次提交被明确以 `409 acceptance_stale / not_applied` 拒绝，再核验新版本。
3. Lead 分别合入两个叶任务到 Epic，切到每个实际合入结果再次测试，然后 `close_completed`。只有来源完成与本地结清后，依赖集成任务才派发；其准备回执准确包含两个叶任务实际合入版本。
4. 最终 Review 沿原授权合入 `main`，Lead 核验实际结果后正式收尾。独立远端 clone 的 head 与最终回执完全一致，五项 unittest 全通过，包含 Alpha 返工值、Beta 和集成结果。
5. Chromium 核对实际完成 3/3、具名核验、准确目标与结果回执；1440px 桌面和 390px 手机均通过，无横向溢出。截图及 `code-delivery-browser.json` 保留。
6. 停止并重启同一归档，`restart-view.json` 保留原三个完成回执及 `local_settled`，没有重合入或重关闭。

最终实际版本为 `c1f64c572b671636d61a73f31c8c6ca1ad9708118c8ccb51a5b9d527b6e1c90b36`。独立测试日志为 `archive04/independent-final.log`。

这轮采用明确阶段指令和原有成员控制，不宣称全程无人干预：初始暂停恰逢 Lead 的 session/new，导致 `work_blocked`；通过原成员 retry／cancel 控制结清当前 work，随后同一 Lead 身份恢复。未变更 worker 原责任、原 Review 或业务回执；不能把这项操作员恢复称为纯自动恢复。

同一最终候选在全新 `hub04` 另行通过 `TestRetainedClaimManagedAdapterRealHub` 六场景，28.626s。Review create 返回丢失后重建适配器，只 Inspect 原请求，真实 create 次数仍为一；直接／排队 land 丢响应只读恢复、正常关闭成功证据恢复、close 响应／保存丢失 unknown 封闭、正常完成后来源重开冲突均有独立真实证据；全部携带未发布 checkpoint，原责任维护正常。日志 `/tmp/teamx-p4-adapter-candidate03-real.log`。同固定官方后端的队列／Core／Hub 重启、准确目标权限及凭据到期用例串行复验通过，9.812s，日志 `/tmp/teamx-p4-native-real02.log`；其对应 native 生产代码在最终候选未变。这些是真实组件故障证据，不称每种故障都在完整模型旅程注入。

## P4.3：结论依据、失败与清理

最终模型旅程耗时 949.37s，Go 命令返回 PASS，但原 `archive04/report.json` 的 status 是 failed：业务、浏览器及只读重启均完成后，驱动又向刚重启的服务追加 control end，收到 409。该控制操作未成功，原 control 仍 `ended=false`；原驱动 pending `SystemExit(0)` 还掩盖了最后的失败状态。**不把 Go 的退出码或该请求当作成功完成证据。**

在停止隔离后端前，使用原官方 CLI 对原任务、Review、目标和原归档持久状态补做只读审计，记录为 `archive04/completion-audit.json`：三个原生任务均 `closed / completed` 且无 claim／submission，三项 Review 均 landed、输入及实际结果与原回执一致，main tip 等于最终版本，最终准备包含两个准确叶结果，三个本地责任已结清；归档及 DSH 进程为零，复制的账号／模型凭据及 token 均移除。审计没有执行任何业务补写。

因此 P4 业务／浏览器／持久恢复门禁据原回执与独立只读审计收口，额外 control end 的失败状态保留。工作区已修正测试驱动：完成的只读重启后只停止进程，清理失败在 finally 内抛出，覆盖待退出的成功。对修正后的准确 finally 代码做定向回归，模拟进程退出 0／1，确认不新增控制／原生写入且失败不能被掩盖，见 `archive04/driver-teardown-regression.json`；这是清理驱动回归，不是另一轮完整模型旅程，也未替换已验归档。

其他失败轮次均保留，未倒填成功：

- `hub01` 误传官方发行目录而非其中 `scion` 可执行文件；启动器停止自己的 PostgreSQL、移除凭据。一次队列探针与另一夹具 Hub 重启重叠而报 transport error，串行复验通过，未改协议或放宽门禁。
- 第一归档 SHA-256 为 `db9baf42e54dd1471de6d54311f6dbddef35b1cf5becbc2e9758e1ea7fea4adf`。源 Agent 已 launch、两个 worker 已重叠，但成员命令 UnknownIssuer；补齐成员 CA 映射后另建候选。该轮原 control end 和合成 Issue 清理通过，凭据移除见 `archive01/credential-cleanup.json`。
- 第二归档 SHA-256 为 `9e4e6beb2de61e81f6bb60ee35d998ba6ab99a65d684a42b796ed84c57e30653`。`archive02` 完成真实三任务并独立通过四项测试，但夹具误要求恰好三项，故浏览器／重启前中止；改为至少三项且全部通过后复验，不计该轮为完整通过。
- `archive03` 暴露未发布 checkpoint 进入 native heartbeat 的真实维护故障，修复后才建立第三候选。原 report 保持失败；原进程退出、原 claim 过期且无接管后，仅对合成 Issue 做 not_planned 清理，没有重新认领或推定完成，见 `archive03-native-inspection.json`、`archive03-native-cleanup-final.json`。
- 确定性真实入口首次被维护更新 revision 的写前拒绝中止；有界刷新后完整复验 62.111s 通过，首轮 `/tmp/teamx-p4-entry-real.log` 和复验 `/tmp/teamx-p4-entry-real02.log` 均保留。该入口用例由确定性夹具代行模型，不替代 `archive04`。
- 第二候选删除测试状态错误、第三候选无关测试编译错误均按上节限定 test-only overlay 复验，原日志保留，未修改相应生产实现。

`hub02/settled.json` 与最终 `hub04/settled.json` 均确认 Core／Hub 子进程退出、PostgreSQL 停止、私有凭据移除。所有轮次复制的凭据均已清理。没有遗留仍需接管的测试责任。

## 复验入口与采用边界

真实归档入口为 `TestCodeWorkflowArchiveRealHub`（`e2e collaboration_real` tags），须显式设置 `TEAMX_SCION_TEST_CODE_ARCHIVE=1`、独立官方夹具 `TEAMX_SCION_TEST_ISOLATED_CONFIG`、账号配置 `TEAMX_SCION_CONFIG`、实际解包目录 `TEAMX_COLLABORATION_RELEASE` 和私有输出 `TEAMX_DSH_OUTPUT`；`scripts/scion-retained-claim-fixture.py` 启动隔离后端。最终冻结源码的 Go 测试另用 `-overlay .../candidate03-test-overlay.json`，而工作区清理驱动已包含上述后续修正。非 Scion 入口为 `go test -race ./internal/app/collaboration -run '^TestCodeWorkflowIndependentGitContract$' -count=1`。

本轮未提交、推送、部署、替换或重启 Mac／Linux 日常服务。固定 macOS arm64 个人 standard 的证据不覆盖 Linux、其他架构、多用户／SRT、公共 Hub 或其他 backend 组合；Scion 原生交接路径仍未通过。

当前受限组合的边界为正常自动闭环、持久成功证据恢复和缺证据异常安全阻塞。关闭原请求无成功证据时仍 unknown，不重放、不重认领、不把人工核对伪装为成功、不提前解锁依赖；更强自动恢复继续等待 Scion 增强。
