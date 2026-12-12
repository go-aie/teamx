# M4：汇合与真实综合验收

日期：2026-12-11。范围依据：[主方案 M4 与第 12 节](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)。

状态：**核心衔接收尾已完成；按用户要求停止继续扩验，M4 综合门禁仍未通过，公开自动启动保持关闭。** 平台批准刷新／Lead 唤醒及交接—作者结论—最终授权衔接已修复，并有核心／Room race 及固定候选两档无额外诊断的真实业务闭环证据。调用审计仍发现一次提前 Epic 基线测试；随后补齐最终正式交付才唤醒 Lead 的边界，最新候选通过相关 race 和完整归档冒烟，最终零调用补验按用户要求停止。DSH 跨服务崩溃恢复保留独立生命周期阻塞。历史失败与最新边界分别见下文，不能将其相加成为 M4 通过。

Mac、Linux 日常服务均未采用本轮构建，未部署、替换或重启。所有平台业务写入仅针对本轮新建的回环 Core／Hub、临时账号及合成仓库。

## 本轮接线与修正

- 在原解包归档驱动中接入 `merge_mode`、`recovery_mode` 两档场景。真实源 Agent 沿正常 CLI 发起原启动卡片，人类浏览器确认；真实 worker 写代码、自测、发布、Review 和交付，真实 Lead 独立检查严格任务与最终集成。驱动不代写 delivery、acceptance、合入或完成。
- 固定官方隔离后端可另建一个临时人类账号 `probe-reviewer`，与作者 `probe-author` 使用不同原生凭据。已有 Epic 分支设真实 `scion/review` required check；观察原会话通知／Review 定位，再沿有权不同账号的原生批准恢复，不使用两个共享作者账号的 Agent 充当独立批准。
- 隔离 HTTPS 传输可在真实 Hub 成功提交后丢失一次合入响应，保存原成功响应与按原请求 ID 统计的实际 land 次数；重复远端合入使验收失败。浏览器授权故障在真实原用户请求成功后丢弃响应，保留原处理动作与授权回执。
- `scripts/collaboration-merge-evidence.py` 只读固定 DSH v4 日志，统计原模型 steps、回复、工具调用、可得 token 用量及角色，并导出需人工核对的 Lead 技术调用。日志中的 provider 内部 HTTP 重试不可见，不冒充精确网络调用总数；没有技术 acceptance 本身也不能证明没有尝试调用模型。
- 归档完整冒烟发现登录页面依赖 `collaboration-links.mjs`，匿名静态资源白名单遗漏它。只补该纯导航模块，沿现有登录依赖遍历和真实归档冒烟验证，其他业务 API 的鉴权不变。
- 汇合后旧 Scion 真实探针仍使用旧 `CompletedCodeDependencies` 签名；其恢复夹具也缺少原交接的 FinishReceipt。接入 Definition 参数，并明确保留 `CodePolicy v1 / Definition v2 / Execution v1` 及相应旧交接回执，使其继续验证历史严格流程，而不是把旧记录升级成自动模式。
- 同步 Scion 指导中仍停留在 M3a.2 的卡片写入说明；授权、原平台批准、只读核对和实际部署采用分别说明。

没有新增 Runner、审批状态机、完成事务、原生协议补丁或会话结清后门。

## 固定候选与证据

私有证据根：`.local/acceptance/collaboration-merge-m4/`，不入库。

| 项目 | 固定值 |
| --- | --- |
| 生产源码基线 | `source01/`；`source01-manifest.json` 与 `candidate02-overlay.json` 记录来源和限定修正；共享工作区 HEAD 不等于全部实现 |
| 归档 | `packages02/teamx-dev-e273167c1001-dirty-darwin-arm64-standard.tar.gz` |
| SHA-256 | `a23d902dfeeb85130fcad4b9010f6e0125be7e03a9299bfcaa8750abe44ea101` |
| 解包程序 | `release02/teamx-dev-e273167c1001-dirty-darwin-arm64-standard/`；所有模型／CLI／HTTP 业务进程均使用其中程序 |
| 部署组合 | macOS arm64、个人版、standard，gitlab／lark／scion 既有默认组装 |
| DSH／Node | `0.2.3-alpha.4`／`26.13.1` |
| Scion | 官方 CLI `0.1.33`、Core `0.1.35`，固定官方源码构建 Hub；精确二进制与源码 hash 见 `hub01/provenance.json` |
| Hub 源码 | `c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d` |
| 账号／后端 | 独立 PostgreSQL、回环端口、TLS CA、作者及不同人类批准账号；不使用公共 Hub 或日常仓库 |

为验收尚被公开门禁拒绝的自动启动，仅在隔离源码候选中关闭 `automatic_subtask_merge_unavailable` 这一阶段门禁；其他权限、格式、控制及平台检查保持原实现。**该隔离改动没有复制回工作区，也不构成发布放行。** `candidate01-overlay.json`／`candidate02-overlay.json` 与归档 compiler inputs 保留边界。测试驱动后续修正不改变该归档字节；各旅程使用的驱动 hash 及最终正常旅程的驱动副本单独保留。

## 已完成的回归

| 检查 | 结果／日志 |
| --- | --- |
| 核心／CodeAPI／TaskAPI、Scion／platforms、架构、Web Go 完整 integration／race | 全通过；核心 416.806s；`core-adapters-race.log` |
| Room 协作相关扩大 integration／race | 全通过，868.166s；`room-race.log`；包含旧严格、两档、控制、依赖、通知、授权和原请求恢复 |
| Web 全量 | 1,253 项通过；工作区 `.local/collaboration-merge-m4-web.log` |
| 桌面／390px 组件浏览器 | 启动默认／显式自动／旧卡片、历史 Review 定位、事项展示、通知／授权恢复通过，67.524s；`component-browser.log`；平台及模型为组件夹具 |
| 资源清单／embed | 通过；`resources.log` |
| 全仓 e2e／collaboration_real 编译 | 通过；`e2e-all-compile.log`；仅编译，不是全仓运行回归 |
| 登录依赖修正 race | 通过，2.158s；`login-assets-race.log` |
| 最终隔离归档完整冒烟 | 通过；`package02.log`；其中完整冒烟 146.31s |
| 真实原生适配器及旧严格继续 | 七场景整组通过；`adapter-real-loss-final.log`；正常及 heartbeat／Review／Review 确认回读／land／close 响应丢失、close 本地保存丢失；旧严格实际完成及依赖解锁也通过 |

核心和扩大 Room 回归使用原工作区的公开关闭门禁；隔离归档放开阶段启动以开展真实自动旅程。它们分别说明验证对象，不冒充同一最终放行构建的全量回归。没有执行无条件全仓运行测试。

## 真实恢复结论

`auto05/` 已由真实 worker 交付两项普通子任务、沿后端自动交接，由真实不同账号批准。隔离传输丢失一次 Hub 已提交的 land 响应后，后端保留原 `unknown` 请求并发布原会话核对通知。随后真实服务进程崩溃，所有本实例进程后代按原 PID／启动身份核对后结清，再从同一归档和数据启动。

重启后的原合入 ID 仍在，没有重放或提前完成；但 Room 打开被现有 DSH 恢复门禁拒绝：

```text
DSH original session recovery unavailable; require verified normal shutdown
and matching backend state: old execution has no verified settlement
```

这不是平台无法批准，也不是普通自动合入尚未连接；是 **DSH 0.2.3-alpha.4 + 当前 TeamX 会话恢复规则** 在此次真实崩溃条件下无法证明旧会话结清。`auto05/recovery-diagnostic.png`、`merge-loss-crash-processes.json`、重启 view、原始 DSH 日志和失败报告保留证据。

没有重置／重认领原责任，没有写造 `backend.json`／`settled.json`，也没有把卡片已读、原生 Review 已合入或进程退出当成本地完成。按主方案“M4 不承接积压的功能开发”的边界，修复崩溃后的 DSH 结清／会话恢复应回到原生命周期 owner；在其真实出口补验前，M4 不放行。

正常 SIGTERM 则沿已有服务关闭语义停止并释放未完成任务，不能把它当成“保留所有运行中责任的进程崩溃”。`auto03/auto04` 的测试驱动误用已保留为失败；没有放宽原停止或 unknown 规则。正常业务完成后的正常关闭与只读重启单独验收。

## 失败轮次与清理

- 第一候选在真实登录资源冒烟遇到 401；修复后重新归档，未计第一候选通过。
- `auto01` 的浏览器记录遗漏 Space 前缀；`auto02` 过早保护尚未创建的 Epic 分支。均修正夹具后使用新合成对象，未改写旧失败报告。
- `auto03` 错误要求未决原操作的关闭必须退出 0；`auto04` 使用正常关闭模拟运行中崩溃；`auto05` 改为真实崩溃后，暴露上述原会话结清门禁。明确区分驱动问题与实际恢复阻塞。
- `lead_review03` 真实完成两项严格子任务，其中 Alpha 同责任／同 Review 返工，真实 Lead 已生成最终任务的技术结论和最终授权事项；浏览器丢响应回调未完成即退出导致本轮失败，不当作最终授权／最终结果成功。后续驱动显式等待原授权响应被丢弃，再核对真实 Lead 自动继续。
- 原生适配器首轮 e2e 编译接口未对齐，补齐后正常夹具缺失旧 FinishReceipt；定向修正后整组七场景复验通过，首轮失败日志保留。
- 失败的 `auto03/04/05` 先只读检查原 land request 的原生成功回执，再确认原归档进程已停止，仅按原账号／原 worker／原 run／fencing token 释放残留测试 claim，将未完成的合成任务关闭为 `not_planned`。没有合入重放、来源 completed 或重新 acquire。对应 `native-inspection.json`／`native-cleanup.json` 不替代原失败报告。

## 正常旅程暴露的衔接门禁

`auto-normal01` 与 `lead_review-normal01` 使用相同归档、相同两叶任务＋最终集成需求、真实模型和不同原生批准账号；恢复模式为完成后的正常关闭。没有在这些场景注入 land 丢响应。原始失败现场先保存，再通过原用户的真实浏览器输入补充诊断指令；技术报告与合入／完成仍由原模型和后端生成。

1. **严格平台批准后未刷新并唤醒。** 不同账号已真实批准原 Review，Lead 已结束等待，但原循环只更新任务来源事实；`advanceCollaborationAutomatic` 跳过严格 Runner，M3b 的通知恢复只消费已保存的 Review 观察。当前平台事实没有被接回该观察，卡片陈旧／等待，Lead 未收到继续处理事件。额外人工观察提示后，原 Lead 才继续并完成叶任务。这项应回到 M3b 的原循环事实接线补验，不算自动恢复通过。
2. **最终技术结论与授权诊断脱节。** 真实 Lead 保存 `ready_for_review` 并完成 handoff 后，直接尝试最终合入；`mergeCode` 在核对技术依据前返回 `code_merge_not_authorized`。Lead 因此等待用户卡片，但投影仍要求先有 handoff 后的 `accepted` 作者结论，授权事项尚不能出现。通过人工澄清补齐该真实结论后，原卡片才出现。实际权限没有被越过，但不能算正确的无人额外提示交互；应回到 M0／M2a 的 next、诊断优先级和 Lead 指导接点。
3. **效率出口不能仅看 acceptance 数量。** 自动叶任务的技术 acceptance 为 0，且后端完成，但本例存在作者 `expected_head` 指向另一任务版本的发布异常，Lead 进行了额外诊断和两次交付后叶任务测试。`leaf-lead-test-audit.json` 保留准确调用 ID 和交付时间对照；该混合正常／异常旅程不能证明纯正常自动路径的 Lead 验收／测试／合入模型调用为 0。异常、最终集中验证及正常路径必须分开，不能把作者报告和自动完成当成零调用证据。

`diagnostic-manual-intervention.json`／`diagnostic-final-intervention.json` 保存额外人类输入和实际浏览器请求。即使原始 Go 驱动最终返回 PASS，也只表示带诊断干预的业务、浏览器和持久结果闭环；独立 `acceptance-audit.json` 与总关联记录仍判 M4 未通过。后续驱动已将此类诊断干预显式纳入失败出口。没有把这些提示写成 acceptance、代替模型执行或扩大冻结权限。

最终业务结果、模型计数及总清理结果在下文关联；不存在以夹具或带人工诊断的闭环代替未通过的 M4 门禁。


## 业务闭环、效率计数与最终处置

最终两档业务场景为 `auto-normal01/` 和 `lead_review-normal01/`，驱动副本固定在 `fixtures08/`，hash 见 `journey08-manifest.json`。归档的 1,045 项 compiler inputs 再核对无差异，见 `candidate02-compiler-input-audit.json`；后续诊断驱动修改没有改变业务程序。

在上述人工诊断继续后，两档均完成：

- 三项原生任务 `closed / completed`、无 claim／submission，三项 Review landed；独立原生回读的 main 与最终回执一致。普通自动子任务保留 `automatic` 依据，技术 acceptance 为 0；严格子任务及两档最终集成保留真实独立结论。严格 Alpha 在同责任／同 Review 返工并更新版本。
- 依赖准备包含两个准确叶 merge 结果，来源交付版本也与原叶 delivery 一致。最终远端独立 clone 各通过 4 项 unittest。
- 浏览器桌面／390px 完成原启动选项、human mention、平台 Review 内部准确定位、暂不授权、刷新、键盘授权与旧按钮禁用。真实授权响应成功后被丢弃；没有再发“继续”，真实 Lead 沿原 human_update 完成最终合入、结果复验和收尾。
- 完成后沿正常服务关闭重启同一归档，原授权、三个交付与 merge 请求 ID、完成和 local_settled 保持。每档实际 native land 为 3 个原请求、每个 1 次。`native-completion-audit.json` 和 `acceptance-audit.json` 与原始报告分开保存。

原始 Go 结果：自动场景 884.351s、严格场景 1138.929s，均 PASS；这些退出码不能消除已记录的人工干预与正常流程停滞。总关联 `acceptance-link.json` 的 status 为 blocked，两档独立验收审计也均为 blocked。

模型计数来自已关闭的真实 DSH v4 日志；表中 steps 含失败尝试，回复单列。Token 为原日志可得累计 `totalTokens`，包含 cacheReadTokens，不是价格或独立净输入估算；不包含 Room 旅程外的管理模型校验探针。

| 两叶＋最终集成 | 模型 steps／回复 | Lead steps／回复 | 可得累计 token | 业务段秒数 |
| --- | --- | --- | --- | --- |
| 自动（含发布异常及人工诊断） | 161／160 | 88／87 | 6,820,355 | 866.695 |
| 评审（含真实返工及人工诊断） | 176／175 | 107／106 | 9,140,193 | 1121.176 |

时间包含等待、浏览器与人工诊断，两个场景的异常／返工不同，不能据此计算稳定节省比例。自动场景实际有两次交付后的 Lead 叶任务测试；另有最终集成检查和发布异常处理。精确调用 ID、时间及全量 Lead 工具审计见 `model-evidence.json`、`lead-tool-calls-private.json`、`leaf-lead-test-audit.json`；本轮没有通过纯正常零调用出口。

真实原生排队／丢响应后的 Core＋Hub 重启单独通过：`adapter-real-queue-restart.log`（10.918s），确认原候选及原请求身份保持；没有在仍运行模型旅程时重启后端。它证明固定原生适配器的恢复能力，不证明 DSH 原会话崩溃恢复。

`cleanup-final.json` 最终确认：八轮复制的模型／平台凭据及管理员 token 均移除，额外批准账号凭据移除，Core／Hub 子进程退出、PostgreSQL 停止，匹配本实例的遗留进程为 0。失败适配器余留的一项合成任务确认无 claim／submission 后关闭为 `not_planned`；所有原失败状态仍保留。

后续放行必须分别回到上述三个业务接点补齐，并用同一最终构建补验未经额外人类诊断的两档、真实崩溃恢复和可分离的正常零调用证据。当前不开放自动启动、不把 native 探针或阶段组件通过等同于 M4 通过；不覆盖公共 Hub、Linux、多用户／SRT 或其他组合。

## 复验入口

保留原 `TestCodeWorkflowArchiveRealHub`（`e2e collaboration_real` tags），新增如下显式输入；沿原脚本创建**新目录**的回环官方夹具，并加 `--reviewer-subject probe-reviewer`。停止后的 `hub01` 不能直接当成仍运行的服务使用。

```sh
TEAMX_SCION_TEST_CODE_ARCHIVE=1 \
TEAMX_SCION_TEST_ISOLATED_CONFIG=/ABS/fresh-fixture/config.json \
TEAMX_SCION_CONFIG=/ABS/model-config.toml \
TEAMX_COLLABORATION_RELEASE=/ABS/extracted-isolated-candidate \
TEAMX_COLLABORATION_M4_MODE=auto \
TEAMX_COLLABORATION_M4_RECOVERY=normal \
TEAMX_DSH_OUTPUT=/ABS/fresh-private-output \
NODE_PATH=/ABS/teamx/packaging/verifier/node_modules \
go test -tags='e2e collaboration_real' ./internal/room \
  -run '^TestCodeWorkflowArchiveRealHub$' -count=1 -timeout=35m -v

python3 scripts/collaboration-merge-evidence.py /ABS/completed-private-output
```

`M4_MODE` 另一个合法值为 `lead_review`；`M4_RECOVERY=crash` 执行真实服务崩溃及原合入响应丢失，`normal` 只在业务完成后正常关闭并核对原授权／完成恢复。自动模式的归档须明确是上述隔离候选；工作区公开门禁仍会拒绝，不能把原普通发布构建当成已放行候选。模型／账号初始化、真实人类按钮和原请求写入仍由原入口负责，不接受驱动代写技术结论或合入回执。


## 有界收尾复验（2026-12-11 至 12）

本节承接上文失败出口，保持原失败报告和原始候选，不将诊断继续后的完成改写为正常通过。公开自动启动仍关闭，Mac／Linux 日常服务均未采用本轮构建。

### 收尾接点

- 原 Room 循环复用 Runner 的有界只读观察，为评审子任务及最终集成刷新原 Review；原人工事项据真实平台观察解决，并沿原持久事件唤醒 Lead。自动子任务仍由后端推进；浏览器查询不获取平台事实，暂停和未决原操作继续优先。
- `ready_for_review` 后的 next／guidance 明确要求原 `finish action=submit`，该交接不依赖最终目标权限。交接后仍需真实 `accepted` 作者结论；完成这些前置条件后才出现最终授权事项。
- 受管合入先诊断缺交接、未结清和缺少当前作者结论，再诊断缺最终权限；所有门禁均在保存合入意图、预留目标或执行平台 I/O 前校验。没有放宽独立验收或目标权限。
- 评审／最终任务误用 `automatic_delivery_id` 时返回字段级 `not_applied`，说明应保存真实技术结论并引用 `acceptance_id`／原问题；不再把本地模式错误混同为需要操作员核对的未知写入。普通自动子任务的准入条件保持原样。
- Agent guide、Scion managed-code、usage Skill、合入帮助和状态指导同步区分原始 `approved=false`／可选 checks 与真正 required 原生门禁。受管 next 允许合入时，由原受管入口重新核对真实要求，不从原始字段发明第二项批准。
- 真实浏览器夹具修正「查看任务」定位断言：它进入既有任务详情；Review／核验链接仍定位独立查看器。新合成仓库的 Epic 与已有 main 均真实配置 `scion/review` required check，最终平台批准和 TeamX 原用户目标授权分别验收。

### 固定收尾候选

| 项目 | 固定值 |
| --- | --- |
| 源码 | `source06/`；沿既有固定候选的限定修正，见 `candidate08-overlay.json`；不含并行的协作 Room 通知去向调整，也不是共享工作区全部改动的快照 |
| 归档 | `packages08/teamx-dev-e273167c1001-dirty-darwin-arm64-standard.tar.gz` |
| SHA-256 | `af091798769f301a4dfc70b3871bca1a69e049137a7e9ef4f2146fb0b912138f` |
| 解包 | `release08/teamx-dev-e273167c1001-dirty-darwin-arm64-standard/` |
| 构建核对 | 主程序 1,036 项、含 helper 的源码输入 1,045 项；`candidate08-compiler-input-audit.json` 无漂移 |
| 运行组合 | macOS arm64／个人版／standard；DSH `0.2.3-alpha.4`，Scion CLI `0.1.33`、Core `0.1.35`、同一固定官方 Hub 源码 |
| 最终夹具 | `hub05/` 新回环后端、全新模型数据目录和合成仓库；不同原生作者／批准账号，Epic 与 main 均 required |
| 驱动 | 固定编译的 `m4-followup.test` 只做原 bootstrap／HTTPS 传输；实际业务使用解包程序。哈希见 `followup-driver.json`，Python／浏览器版本见 `journey-final-driver-manifest.json` |

自动启动例外仍只在上述隔离候选的阶段门禁内；没有复制回公开源码。真实旅程串行执行，避免重复编译和回归负载干扰正常路径。

### 回归与失败轮次

| 检查 | 结果 |
| --- | --- |
| 首批完整核心／CodeAPI／TaskAPI integration＋race | 全通过；核心 711.108s，`followup-core-race.log` |
| 扩大 Room 协作 integration＋race | 1,050.185s 通过，`followup-room-race02.log`；在交接补充修正前完成 |
| 交接／next／合入补充后的代码核心 race | 478.005s 通过，`followup-final-code-race.log` |
| 同轮受影响 Room 扩大 race | 235.978s 通过，`followup-final-room-race.log` |
| 最后返工字段诊断及原返工／自动边界 race | 32.884s 通过，`followup-rework-diagnostics-race.log` |
| 最后状态指导／原批准唤醒／实际 CLI race | 39.712s 通过，`followup-final-guidance-race.log` |
| Scion 原生 required／optional 门禁分类 race | 1.322s 通过，`followup-native-gates-race.log` |
| DSH 恢复拒绝／正常关闭／结清边界 race | 5.879s 通过，`followup-dsh-boundary-race.log`；证明安全拒绝，不是崩溃恢复成功 |
| 资源清单／embed | 52.157s 通过，`followup-resources.log`；最后指导内容另由最终归档的输入核对与完整冒烟覆盖 |
| 最终归档完整冒烟 | 84.39s 通过，打包总计 175.54s，`package08.log` |

以上完整回归、后续补充后的受影响回归和真实归档出口分别记账，不把较早完整回归冒充最后每一行改动后的整组重跑。本轮未改 Web 业务模块，没有再次把前轮 1,253 项 Web 历史结果计作新增真实证据。

首轮扩大 Room 回归含启动示例旧断言及磁盘写满；失败日志保留在 `followup-room-race.log`，工作区启动示例更新后扩大补跑通过。并行重复编译也导致自动驱动未进入业务；之后固定并复用已编译驱动。仅清理过期且无运行引用的 Go 临时构建和旧打包依赖，保留原归档、日志和失败证据；范围见两个 `followup-*-cleanup.json`。

中间真实失败均不计通过：

- `lead_review-normal02` 两个严格子任务已自行完成，其中 Alpha 在原责任／同 Review 返工；最终集成停在 `ready_for_review`，未交接时合入只得到通用冲突。它暴露交接前诊断遗漏，原现场保存在 `bounded-stop-view.json`，没有补发诊断继续。
- `auto-normal04` 无故障注入仍遇到一次合入响应超时；原请求保持 `unknown` 且未重放。原卡片只读核对仍无法证明结果，保留阻塞，最终停止该异常样本。此轮含 worker 自动恢复和操作员卡片动作，不是纯正常零调用证据；原归档进程已结清，未把未知结果写成完成。
- `auto-normal05` 正常完成两个自动子任务，最终交接、作者结论和目标授权也已保存，真实 Lead 收到授权事件。Lead 随后把 main 未配置为 required 的原始 `approved=false`／pending 检查误作必需批准，浏览器等待超时；这不是授权未保存或 Lead 未被唤醒。原生分类事实已是 `merge_allowed=true`，模型误判和本轮失败保留。后续同步指导，并在最终夹具明确配置 main required，单独验收平台批准与用户授权。
- `lead_review-normal03` 在评审模式误用自动模式返工字段，多次收到通用冲突后停止等待人工。没有代写技术结论；据实际字段补齐明确 `not_applied` 诊断后，以新合成对象复验。

### 独立的 DSH 生命周期阻塞

本轮没有实现跨服务启动的崩溃接管。当前 DSH 适配器明确只接受正常关闭与匹配状态的原会话恢复；运行中 owner 掌握进程／后代归属并在物理结清后落盘。服务被强杀后，仅知道 PID 退出或原平台已经合入，仍不足以补出原会话结清证明。`ExecutionIdentity` 的运行时指纹也不是跨启动的物理进程归属证明。

解决该项需要原生命周期模块独立完成跨启动归属与结清证据、受支持的会话恢复合同及原业务回执恢复，再按真实崩溃出口复验；不是放宽 `CheckResume`／`CheckReset`、补写 `settled.json` 或重放旧调用。原 `auto05` 失败仍有效，正常完成后的关闭／重启不替代它。该依赖保持 M4 综合门禁关闭，不覆盖公共 Hub、Linux／多用户／SRT 或其他组合。

### 真实业务闭环与停止点

`candidate06`（SHA-256 `c14f52845eaa286a80f1020b912d265f00527fcdece80d17652a57b69e2a1191`）上的 `lead_review-normal04` 与 `auto-normal07` 均通过原业务、真实模型／平台和桌面／390px 浏览器旅程，分别耗时 644.93s 和 237.16s。两档均无额外诊断消息；三个 Review 由不同原生账号真实批准，原用户完成最终授权。授权响应成功后丢失，Lead 自动继续，最终三个任务完成并结清；完成后正常重启保留原授权、交付及合入回执。严格 Alpha 保留原责任／同 Review 返工，最终 clone 独立复验通过。此处正常关闭／重启仍不证明服务崩溃恢复。

`auto-normal07` 的业务 PASS 没有通过零调用出口：全量 Lead 工具审计发现 `call_00_vtv61c6819noigstl7bygk05` 在最终 worker 正式交付之前，对 Epic 合并头运行了组合 unittest。不能把它归入已交付最终候选的集中验证，也不能用普通子任务 acceptance 数量为 0 替代调用审计。`leaf-lead-test-audit.json` 明确判 blocked。

据此补齐最后的原宿主接点：最终任务刚派发时，只向 worker 发送原 `assignment_ready`；移除派发时对 Lead 的提前“集成就绪”提醒。最终 worker 正式交付后的原 `delivery_ready` 仍去重唤醒 Lead。正常自动路径指导明确等待正式最终交付后，只验证最终作者候选及实际合入结果；已记录的异常继续沿原处理入口。

最新 `candidate08` 的上述通知时机、最终等待／异常分界和原自动控制相关 race 通过（68.018s，`followup-final-delivery-boundary-race02.log`），完整归档冒烟通过，编译输入无漂移。前一轮测试断言混入其他 Assignment 的 attention 已修正；最新定向通知测试另通过（10.443s），失败日志仍保留。

2026-12-12 用户明确“核心功能差不多验收完了，就可以停了”后，立即停止后续调度，并沿原驱动 finally 正常关闭正在运行的 `auto-normal08`；该服务退出 0、原责任结清，临时对象清理成功，记录为**用户取消，未计验收通过**。`lead_review-normal05` 未启动。没有补发诊断继续、强行写完成或放宽门禁。

因此本轮停在：核心衔接和有关回归通过、较早固定候选两档真实业务闭环通过；最新最终交付唤醒修复的完整真实矩阵及严格零调用证据未补完，DSH 跨服务崩溃恢复亦未完成。公开自动启动保持关闭，Mac／Linux 日常服务未更新。并行的协作 Room 通知收敛按其独立记录验收，不将本轮旧路由固定候选算作该变更的汇合验收。
