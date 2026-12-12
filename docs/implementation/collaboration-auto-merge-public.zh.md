# 自动合入公网菱形图验收

对应 [可靠性方案 R4](../COLLABORATION-AUTO-MERGE-RELIABILITY-PLAN.zh.md#72-公网验收必须从用户入口开始)。**第六轮已按原始四边菱形图完整通过一次。** 第五轮有驱动干预，不计作连续通过。详见文末第六轮结果。

## 入口与边界

`TestCollaborationAutoMergePublicDiamond`（`collaboration_real` 标签）复用归档入口的独立端口、数据目录、凭据副本与运行时配置，使用固定的解包候选。测试名、驱动和环境变量按行为命名。

仅启用 `TEAMX_COLLABORATION_PUBLIC_DIAMOND=1` 才运行。必须提供本轮人工批准的 JSON 文件 `TEAMX_COLLABORATION_PUBLIC_DIAMOND_APPROVAL`，包含 `Origin`、`Repository`、`Subject`、`RunID`、`Target`、`Approved`。批准值必须与既有的 `TEAMX_SCION_ORIGIN`、`TEAMX_SCION_REPO`、`TEAMX_SCION_SUBJECT` 完全相同。运行目录必须为新建的 `diamond-YYYYMMDD-NN`，目标固定为 `acceptance/<RunID>`，不得复用旧轮授权。

其余配置沿用 `TEAMX_COLLABORATION_RELEASE`（绝对解包目录）、`TEAMX_SCION_CONFIG`、`TEAMX_SCION_TEST_CREDENTIALS` 和 `TEAMX_DSH_OUTPUT`（新的绝对运行目录）。无需设置任何回环 Hub 或故障注入开关。

```sh
go test -tags collaboration_real -count=1 -timeout 45m \
  -run '^TestCollaborationAutoMergePublicDiamond$' ./internal/room
```

## 该轮批准的写入

在已存在的测试仓库从 main 创建独立目标分支；创建一个 Epic、四个任务、四条依赖。T4 只直连 T2/T3。通过一次私聊自然语言需求生成启动卡，浏览器确认自动合入、并发 2；Agent 按正常指导交付。普通任务合入专属 Epic 分支；最终合入只有原卡授权后才允许写独立目标分支。不会建仓、改保护规则、替 Agent 验收、补提示、改依赖或手工完成任务。

遇到平台审批或操作员核对，保存原操作并结束该轮，分别报告外部条件和业务阻塞。失败后不自动关闭 Issue、父 Epic 或结束 Room；保留停止前投影与原始持久状态。独立进程正常关服仍会按产品既有规则释放活动责任，停止前后要分别判断。

## 取证与判定

驱动保存候选摘要、版本、真实运行采样、操作 ID/回执、首次 Worker 运行和结清时间、授权前状态、原生任务和 Epic 状态。浏览器保存启动及最终授权回执和截图。只凭分配时间或 Worker 预留不判并发。

完成时核对四个任务原生 completed、四个执行结清、普通任务无 Lead 技术验收、最终作者与实际结果各自独立结论、原始直接依赖及精确版本不变。独立克隆目标，执行全量测试，对照基线核对恰好八个新增文件；验证每个作者提交与实际合入结果均可达，main 未变。父 Epic 和 Room 状态单列。

服务停止后执行 `python3 scripts/collaboration-merge-evidence.py <运行目录> --all-tools` 取得原模型工具记录。私有工具参数和输出只留本地，不提交。必须审阅 Lead 工具记录，确认普通任务没有尝试额外技术验收。

意图数、模型工具调用数、确认的原生回执数分别统计。没有服务端审计时不能从回执推断真实请求次数，也不能声称已经证明无重复实际写入。独立两轮必须使用同一候选；修复换构建后重新计数。任何额外人工介入均记录，不能标为无人干预通过。

## 本次准备

拟使用 `https://scion.opencsg.com` 的 `user/csgship/teamx-demo`，账号 `csgship`，第一轮运行标识 `diamond-20261212-01`，目标 `acceptance/diamond-20261212-01`。该轮已获用户授权并执行，入口受阻，结果见下文。Mac/Linux 日常服务不升级、不重启。候选与检查证据保存在 `.local/acceptance/auto-merge-public/`，不随 Git 提交。

### 本地验证记录（2026-12-12）

- 取证断言 7 项、Web 41 项、公网入口编译及默认跳过检查通过；方案列出的竞态回归通过。
- 完整回归中 collaboration、Scion 包通过；Room 包发现 4 个合入模式测试仍使用带外部前置的单叶夹具。仅在该组合法启动场景中移除外部前置，严格图校验及其他负例保持不变。修复后全部合入模式专项复测通过；未重复运行整个 Room 包。
- 在独立源码快照上打包，归档一致性和应用检查通过。最终归档 SHA-256：`78ae75b2ab6805c52a10a49e3609a0b5c5b88725ea1c5b54ffbda6bafb307459`。DSH `0.2.3-alpha.4`，scn `0.1.33`。
- Mac/Linux 日常服务未切换候选。首轮公网入口受阻，通过次数仍为零。


### 首轮公网结果（diamond-20261212-01）

用户已明确授权。本轮使用上述归档和真实 Scion、模型 `deepseek-v4.1-flash-1017`（响应模型 `deepseek-v4-1-flash-261017`）。创建 Epic #98、任务 #99–#102、原始四条依赖及目标 `acceptance/diamond-20261212-01`。

**判定：启动入口受阻，未进入自动合入验收。** 初始自然语言请求只有仓库与 Epic 编号，未提供完整任务链接。模型读取 launch 帮助后，把 task_url 写成帮助示例主机 `https://scion.example/csgship/teamx-demo/issues/98`，同时遗漏仓库的 `user/` 前缀，进入账号选择；启动卡没有生成。未补提示、代填启动参数或继续该错误请求。

平台只读复核确认五个 Issue 均 open、无认领或交接，main 与独立目标均等于本轮基线。没有协作 Room、Worker 或代码合入。隔离进程正常退出（0），原任务和目标分支保留。不能据此判断自动合入或最终传递依赖是否通过。

本地证据在 `.local/acceptance/diamond-20261212-01/`：`acceptance-summary.json`、`report.json`、`blocked-audit.json`、`source-blocker.png`、原始 DSH journal 和 `all-tool-calls-private.json`。私有工具记录不提交 Git。

驱动已改为在首条自然语言需求中提供完整真实 Epic URL，并在协作 Room 尚未创建时也导出源会话证据。该修正不改变服务二进制；后续仍可使用同一候选。

### 第二轮公网结果（diamond-20261212-02）

用户已独立授权；沿用同一服务候选。创建 Epic #103、任务 #104–#107、四条原始依赖和目标 `acceptance/diamond-20261212-02`。完整真实 Epic URL 已让源 Agent 正常生成启动卡；浏览器确认了自动合入、并发 2 和指定目标，并创建协作 Room `9e7813c0b97629d4ecf7d50d7c72cdaa`。

**判定：验收驱动误停，不能计为无人干预通过。** 请求监听只匹配 `/v1/...`，遗漏实际的 `/s/<space-id>/v1/...`，因此在启动已经成功后把请求数误记为零并触发断言。隔离进程正常关服时尚未派发 Worker。曾在同一数据和原授权范围内恢复进程、尝试打开已有 Room，现有准入返回 `collaboration_prepared_execution_unavailable`；未绕过检查、改写执行文件、补提示或重新派工。恢复进程也正常退出。

平台只读复核确认五个 Issue 均 open、无认领或交接，main 与独立目标仍等于原基线。Epic 分支和 Lead 准备已创建，但无 Worker、正式代码发布或合入；自动合入与传递依赖仍未经过公网验证。不能把这次由驱动引起的恢复拒绝泛化为正常协作无法恢复。

驱动现已按真实 Space URL 规范匹配请求；新增 2 项回归覆盖默认及显式 Space 的启动/最终授权路径，以及应排除的观察路由。原 7 项取证断言也通过。失败时会保存请求记录与截图，若启动已创建 Room，会先保存 Room 身份和只读投影再退出。

本轮证据在 `.local/acceptance/diamond-20261212-02/` 的 `acceptance-summary.json`、`report.json`、`blocked-audit.json`、`startup-1440.png`、原始 DSH journal、模型工具记录，以及本地恢复记录。日常 Mac/Linux 服务不变。

### 第三轮公网结果（diamond-20261212-03）

本轮已获独立授权，使用原服务候选。Epic #108，任务 #109–#112；启动卡成功，自动合入、并发 2、最终任务 #112 和目标 `acceptance/diamond-20261212-03` 均经浏览器验证。没有补提示、改依赖或人工核对。

**判定：在首个任务的正式交付核验阻塞，自动合入尚未开始。** T1 #109 完成作者代码与测试，原发布 `8d20ea4396b48308302c4cc824d6908c` 已确认，原 PR #22 已保存；随后执行 revision 持续为 14，正式交付保持 processing。只读观察出现 `branch_read: timeout` 和 `task_source_unavailable`。T2/T3 未派发，最终传递依赖与最终验收未到达。

定位到 `CodeStepBudget` 将 publication/Review 均完成后的 DeliverReferences 步骤划为 5 秒短步骤。但引用装配随后会进入 DeliverRevision，依次核验工作区、远端分支、PR、任务范围和执行权。它不是纯本地装配。新增行为回归 `TestCodeAdvanceDeliveryProofHasCompleteWindow`，在已发布和已创建 PR 的原操作上注入 6 秒分支读取；旧实现因未让出不完整窗口而超时，复现失败。

最小修正将该原交付步骤纳入既有 20 秒长预算及 18 秒准入，不延长短观察，不改变写入许可、原操作 ID、候选或写入结果核对规则。回归同时检查窗口不足时未启动核验、下一轮能完成原交付、发布和 PR 各只写一次。

保留卡住时的执行投影后结束隔离测试；正常关服退出 0，原生任务仍 open 且无认领/交接，PR #22 open，main 与最终目标均保持基线。停止前后状态分别留证，不能把关服释放算作业务完成。证据在 `.local/acceptance/diamond-20261212-03/`，包括原模型工具记录、原候选预算代码、停滞快照、只读诊断观察和关服后平台核对。本轮通过次数为零。

交付预算修正后的本地验证：`CodeAdvance|CodeSubmission|CodeDelivery` 的竞态回归通过（约 150 秒），Room 慢同伴、预算及取消相关竞态回归通过。没有重复跑不受影响的整个 Room 包。观察器的 2 项路径检查和 7 项取证断言仍通过。

修复候选已在独立源码快照重新打包并校验，归档 SHA-256 为 `c8e2bf60c815b9d03d67866958b8d257ba83ba2bbea2358ab24d4233a259c044`。第四轮已独立获准，运行标识 `diamond-20261212-04`，同一测试仓库，新建 Epic、四个任务和四条原始依赖，最终目标仅 `acceptance/diamond-20261212-04`。Mac/Linux 日常服务未切换构建。

### 第四轮公网结果（diamond-20261212-04）

在 Epic #113 下创建 #114–#117，保持四条原始依赖。浏览器只发出一次启动确认，普通任务自动合入、并发 2、最终任务 #117 和目标分支均匹配。#114 越过原先停滞的 revision 14，完成正式交付、自动合入和结清。#115 与 #116 在 #114 结清后开工，第 198.8 秒起多次观察到两个 Worker 同时运行。

#114、#116 对应的 PR #23、#24 在 Scion 均为 landed，作者版本、合入结果和 Epic 目标逐项匹配，原生任务均以 completed 关闭。运行中只读核对时，#115 仍由原 Worker 认领，#117 尚未派发，main 与本轮目标均保持基线。

#115 的作者测试通过。第一次提交将测试输出的空行作为独立 evidence 条目，返回 author_checks_invalid。第二次去掉空行时也删掉必填的 verification_refs，只收到 invalid room request。原 Worker 回合结束后进入 needs_attention。Lead 自主发送了关联消息，原 Worker 第二回合仍未保存交付，向 Lead 报告阻塞。上述过程没有人工补提示。

本地新增 TestCodeSubmissionEvidenceCorrections，依次验证空白证据、缺少核验引用两种请求均返回精确字段和 not_applied，执行版本与提交记录不变，修正后可按原版本提交。旧实现未通过字段断言。修正只细化错误和 CLI 帮助，保留原校验要求。CodeSubmission、AuthorCheck 和协作帮助相关竞态回归通过。该修改未用于第四轮运行中的候选。

**判定为未通过。** Lead 后续的纠错消息目标为 lead 自身，原 Worker 没有再次启动。所有 Agent 回合结束时，#115 仍在 revision 10，无正式交付，#117 未派发。停止观察后隔离服务正常退出 0，验收测试失败。关服释放了 #115 的认领，#113、#115、#117 仍 open，Room 未执行结束操作，未出现最终授权卡。正常关服不计入业务结清。

本轮证据在 `.local/acceptance/diamond-20261212-04/`。时间线、调度变化、停止前投影与关服前后原生核对分别留存。共导出 120 次模型工具调用，Lead 读取过验收与返工帮助，没有执行普通任务的技术验收或合入写入。两次自动合入意图均有对应原生结果，未取得服务端实际请求次数。尚未验证最终传递依赖、两次独立验收、最终授权与目标克隆测试。

字段诊断修正后的独立候选已通过 standard 离线快速打包与归档校验，SHA-256 为 `389ca64bbe7d5547fee4e1c05cfe98e0cc28a476f58a339d34de6e77062e5a0b`。该候选用于第五轮。Mac/Linux 日常服务未切换构建。

### 第五轮公网结果（diamond-20261212-05）

**判定为干预后完成，无人干预通过次数仍为零。** 本轮单独获准。Epic #118，普通任务 #119–#121，最终任务 #122，目标 `acceptance/diamond-20261212-05`。启动卡确认一次，自动合入、并发 2。#119 结清后两个中间 Worker 开工，第 199.6 秒观察到真实重叠。二者均结清后才启动 #122。直接依赖及各自精确作者、合入版本检查通过。普通任务 PR #25–#27 自动合入 Epic 分支，无 Lead 技术验收。

Lead 在独立工作区分别切换到 PR #28 的作者版本和实际合入版本，两个版本均运行 5 项测试并通过。作者验收后、授权前，最终目标仍为基线。授权后 Lead 发起原受管合入并保存结果验收，服务完成收尾。原始工具记录共 123 次调用，核对到 Lead 的三次技术结论和一次合入只针对 #122。四个合入意图对应四个 landed 结果，未取得服务端请求次数审计。

本轮有两处取证驱动问题。

- 原脚本在消息里等待内嵌授权卡超时，发出零次授权请求。浏览器经协作任务页打开同一操作 ID 的原卡，核对任务、目标，保存桌面及移动截图，授权一次并观察到 resolved。暂停旧观察脚本以免提前关服，另行只读采集结清投影，再恢复原脚本退出。服务未重启，未改 Agent、依赖、执行或平台状态，未补消息。原 Go 测试保留失败结果。
- 独立基线克隆把版本传给了只接受分支的 scn clone --ref。改为克隆 main 并断言检出版本等于启动前基线，再执行完整的独立核对。两处修正均已写回驱动，7 项取证和 2 项浏览器路径测试通过。服务候选不变。

最终版本 `c1c3184c73f4981c2237319e1fb18ecb6903a4cfc444b1fca0fb587d3bd8be4b3a`。独立克隆运行 5 项测试全部通过，恰好新增预期 8 个文件，四个作者版本及四个合入结果全部可达。四个原生任务均 completed、无悬挂认领或交接，本地执行均结清，无待答问题。main 未变，父 Epic open，Room 未结束。隔离进程退出 0，Mac/Linux 日常服务未切换。

本地证据目录为 `.local/acceptance/diamond-20261212-05/`。原始失败见 report.json 和 authorize-browser.log。另见 acceptance-summary.json、authorize-task-browser.json、task-view.json、independent-checks.json、independent-final.log、原生任务及 PR 快照和模型工具记录。

### 第六轮公网结果（diamond-20261212-06）

**通过一次。** 用户独立授权后，使用第五轮同一 standard 服务归档（SHA-256 `389ca64bbe7d5547fee4e1c05cfe98e0cc28a476f58a339d34de6e77062e5a0b`），运行前核对四个程序和修正后驱动的摘要。原始 Go 验收测试通过，耗时 733.612 秒，业务及独立检查耗时 723.734 秒。浏览器启动、最终授权各一次，全程没有补提示、改图、重派、临时替换、操作员核对或手工完成。

Epic #123，目标 `acceptance/diamond-20261212-06`。下表为相对场景开始的首次采样时间。

| 任务 | 直接前置 | Worker 运行 | 完成且结清 | PR | 合入依据 |
| --- | --- | ---: | ---: | --- | --- |
| #124 | 无 | 55.2 秒 | 191.3 秒 | #29 | 自动 |
| #125 | #124 | 208.6 秒 | 417.1 秒 | #31 | 自动 |
| #126 | #124 | 224.0 秒 | 397.0 秒 | #30 | 自动 |
| #127 | #125、#126 | 434.8 秒 | 714.3 秒 | #32 | Lead 验收及原用户授权 |

第 224.0 秒同时采到两个中间 Worker 运行。四条直接依赖及精确版本校验通过。授权前目标仍为基线，无最终合入记录。任务页原卡的操作 ID、Assignment 和通知序号匹配，授权后 resolved。模型共调用工具 131 次，Lead 的三次技术结论与一次受管合入均针对 #127。Lead 曾在临时目录运行测试时遇到导入错误，随后在独立工作区按模块复验。原始工具输出确认作者版本与实际合入版本各通过 1 + 1 + 1 + 2 项测试。服务完成收尾。末次投影保留一次 code_capability_unavailable 调度观察，之后执行已到 completed，runtime_complete 为 true，无待处理授权或未答问题。

独立克隆 HEAD 为 `c1837339a61430d02b00767372085223bc82e247688006067b626e2eed93eaa571`。5 项测试全部通过，变更恰好为预期 8 个文件。四个作者版本及四个合入结果均可达。四个原生任务均以 completed 关闭，无悬挂认领或交接，四个本地执行均结清。main 未变，父 Epic open，Room 未结束，隔离服务退出 0。四个意图对应四个确认的 landed 结果，未取得服务端实际请求次数审计。Mac/Linux 日常服务未升级。

本地证据在 `.local/acceptance/diamond-20261212-06/`，包含 acceptance-summary.json、report.json、timeline.json、浏览器截图与回执、原生快照、独立克隆及测试日志、模型工具记录。候选与运行日志在 `.local/acceptance/auto-merge-public/`。原始私有证据不进入 Git。
