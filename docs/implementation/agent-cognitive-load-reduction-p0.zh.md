# Agent 认知负担收敛 P0：固定基线与问题样本

日期：2026-12-11。对应[主方案 P0](../AGENT-COGNITIVE-LOAD-REDUCTION-PLAN.zh.md#8-实施阶段与独立出口)。P0 准备已完成：保存源码、现有消费者、真实问题轨迹和计量口径，保留基线检查失败。P1—P4 尚未实施；本轮没有修改业务合同、提示词或测试实现，没有运行新的模型／平台写入，也没有升级 Mac／Linux 日常服务。

## 1. 固定的源码与在途差异

私有产物：`.local/acceptance/agent-cognitive-load-p0-20261211-01/`。源码与测试不能仅凭当前 HEAD 复现，应使用该目录的固定副本。

| 证据 | 内容 |
| --- | --- |
| `source-manifest.json`、`source/` | 初始 HEAD `55ddf6bba224f5d4421302bdbe767e9afb3f63de`；1,495 个相关文件，逐文件字节数／SHA-256／是否跟踪，包含相关未跟踪 Go 源码与方案 |
| `git-status.txt`、`tracked-worktree.patch` | 开始时完整状态与 20 个已跟踪文件的未提交差异；不提交任何原有在途修改 |
| `checkout/`、`checkout-manifest.json` | 从初始 HEAD 的 Git archive 重建完整副本，再覆盖上述固定源码；3,163 个文件，初始 20 个 dirty 路径全部覆盖，用于最终组件检查 |
| `shared-workspace-drift.json` | 检查期间共享 HEAD 前移，且 `code_preparation.go` 继续变化；首次共享工作区检查单独保留，不冒充固定副本结果 |
| `s4-to-p0-source-comparison.json` | 与 S4 `source05` 比较：相关范围内 1,455 个文件相同、40 个不同或当时未收录；不是全仓差异统计 |

初始差异分为三个责任范围，后续实施应分别保留：

- Scion 原生确认与责任：`builtinplatforms/scion/code_authority*`、`code_review*`、`code_retained_real_test.go`、`guidance/managed-code.md`。
- 协作恢复 owner：`collaboration/code_preparation.go`、`code_publication*`、`code_review*`、`execution.go`、`maintenance_revision_test.go`，以及未跟踪的 `code_failure.go`、`codeapi/failure.go`。
- Room／Session 在途改动：`backend_lifecycle.go`、`dsh.go`、`dsh_lifecycle.go`、`model_session.go`、`session_runtime_recovery.go` 和相关未跟踪测试；另有 `collaboration_code_review_help.go` 的恢复帮助改动。

初始源码清单 SHA-256：`6bc2df396326f9ed96d712ced15940514a2b1b295c48d97fd02fb9ac4f7876e3`；原差异 SHA-256：`59b7b10656283aaf8235727dea6d767c11a9934b4bcdb6d24829ce86906de1bc`。P0 文档更新另列，不倒改初始清单。

## 2. 已核对的消费者和后续落点

| 链路 | 当前消费者／合同 | 后续最小落点 |
| --- | --- | --- |
| 验收校验 | `collaboration/acceptance.go:validateAcceptance`；代码验收经 `code_acceptance.go:validateCodeAcceptance` 复用；普通非代码验收也使用原校验 | P1 在原拒绝点说明缺项；不改变 `Accept`／`acceptCode` 的保存、版本及独立验证规则 |
| 诊断运输 | 应用 `Diagnostic` → `room/collaboration_diagnostics.go` → `requestDiagnostic` → `service.go:writeAPIError`／`apiError` → `cli.go:cliClient.request` → `apiError.cliError()` | 目前有 reason／field／outcome／operation ID／hint，没有 missing indices；P1 若增加字段，必须检查整条薄投影和 CLI 保真 |
| 输入适配 | `room/collaboration_acceptance_input.go` 的解析／编码 → `collaboration_execution.go` 的认证、角色、Assignment 检查 → `AcceptReport` → 原 `Accept` | P2 才评估 original 省略；现有 DTO 没有显式区分 index 缺失／null／0，不可直接把零值当省略 |
| 原 ID 恢复 | `acceptance_inputs.go:acceptanceSubject` 优先原结论恢复 subject；`Accept`／`acceptCode` 比较完整请求 | 原结论与交付是恢复依据，不用当前快照替换；P0 未改变此合同 |
| Agent 状态 | `collaboration_cli.go` 只对 Agent 默认成功回执调用 `compactCollaborationExecution`；HTTP／operator／`status --detail` 保留完整视图 | P2 在原局部投影解释已有事实；不能让 CLI 根据环境变量产生身份或权限结论，不依赖全量 overview |
| 结束后消息 | `collaboration_message.go` 先恢复准确历史消息，再检查新消息的 associated Assignment／目标阶段；associated Assignment 非 prepared 返回通用 `ErrBusy` | P1／P2 可在原边界改善说明；保留原消息恢复，不能因为归档就阻断合法同 ID 历史回执 |
| 恢复责任 | Scion `code_review.go` 的有限确认读取；协作 `code_failure.go`、`codeapi/failure.go` 的 stage／reason 和 `applied` 诊断 | 复用原读取预算、原 operator reconcile 和写入只执行一次；不增加 Agent 重试器 |
| 指导装配 | `prompts/agent-guide.md` → `input_stream_guide.go:unifiedAgentGuide` → `dsh.go` 的实际 Instructions；`collaboration_defaults.go` 角色、`collaboration_help.go` 和 managed-code topic | P3 才去重；保持字符串替换锚点、旧／自定义角色和冻结 Session；不能只量公共源文件 |

以上应用路径以 `internal/app/` 为前缀，Room 路径以 `internal/room/` 为前缀。`ProjectProgress`／Room overview 是既有聚合消费者，不是单项调用的新依赖。

## 3. 真实问题样本

复用[原 S4 最终旅程](collaboration-scion-agent-simplification-s4.zh.md)，没有重放它的业务操作。完整压缩 journals、实际 Instructions、原源码／旅程清单及提取结果分别保存在私有目录的 `journals/`、`instructions/`、`s4-provenance/`、`s4-reextract/`；`problem-samples-private.json` 关联准确原 call ID、结果和修正。原配置、凭据及模型／工具正文不加入版本库。

| 样本 | 原始事实 | 后续应观察的行为 |
| --- | --- | --- |
| 结果验收漏项 | 一次 shell 循环实际提交三次相同 `resolutions=[]`，revision 均为 40；三次都返回 `acceptance_checks_incomplete`、`acceptance.resolutions`、`not_applied`；缺少原 index 0，但错误没有给出 index | 单列 3 次拒绝及其中 2 次未修正重试；依准确缺项补真实证据，不能由服务端生成 verified |
| 漏项纠正 | 下一次工具调用补原 index 0／准确 original，首次提交成功；原轨迹使用了新 ID | 这是明确未应用后的纠正，不是 unknown 换 ID 的先例；不能预设新接口一定降低调用数 |
| 结束后消息 | 两个已完成／归档 worker 各收到两次新通知尝试，共 4 次拒绝，包含 2 次同 ID 重试；实际错误只有 `busy: room commit or unread page already pending` | 从原完成回执和阶段识别已结束责任；不能从 busy／HTTP 状态猜 outcome，也不能把拒绝算成消息成功 |
| 合法原 ID 恢复 | 原 ready 验收在返工后，用同 ID／原 revision／保存的完整 subject 恢复成功 | 与未修正拒绝分开统计；不能为降低重试数删除这类必要恢复 |

缺项拒绝的 `validateAcceptance`、wire 输入适配及消息阶段边界与 S4 对应源码一致；当前默认状态投影、部分指导和恢复分类已有变化。因此 S4 可作问题及历史成本基线，不能直接充当当前 P0 合同的成对性能对照。后续模型比较必须固定当前／候选源码、模型、角色快照、Workspace 指令、任务及故障条件；若这些条件不同，重新采集旧侧，或明确只报告正确性。

## 4. 计量基线

原提取器重新运行后的 `summary.json` 与全部 `tools-private.json` 均和原 S4 证据一致。继续使用既有提取器；P0 没有新增仓库脚本、账本或运行时基础设施。

| S4 archive06 范围 | 实测 |
| --- | ---: |
| 业务 Session／去重模型工具调用 | 5／162 |
| 工具参数规范化 JSON／完整工具文本结果 | 140,843／324,919 UTF-8 B |
| 缺失工具结果／tool isError | 0／1 |
| 展开后实际 TeamX CLI | 244 |
| help／发现与 Skill | 32／8 |
| status＋overview／协作业务入口 | 59／62 |
| 非帮助平台命令／公开 send | 80／3 |

237 是提取器的字面 CLI 匹配数，不是实际调用数。沿原审计展开别名／循环、排除两个未执行分支，并为验收循环补计 2 次 status＋2 次 acceptance 后，逐条复算得到 244；`commands-audited-private.json` 保留每条调用及原 journal／call ID。平台命令 80 次是 Agent 通过 TeamX 发出的入口数，不是服务内全部原生子进程或远端写入数。

59 次查询也逐条保留在 `queries-audited-private.json`：范围／完成概况 2、具体 Assignment 证据 16、变更前证据或 revision 33、版本拒绝后重评 1、同一次 shell 内多次读取 4、未修正拒绝循环内读取 3。分类说明目的，不宣称前 56 次全部必要或全部可省；循环后两次读取没有纠正缺项。Agent 自己重定向／裁剪的 subprocess JSON 不在日志时，保持未知，不重造完整响应证明“无新事实”。

### 实际上下文与 usage

`baseline-metrics.json` 保存逐 Session 口径、hash 及汇总：

| 上下文／usage | 实测与边界 |
| --- | --- |
| 保存的实际 Instructions | Lead 37,214 B，三个 worker 各 36,079 B，源助理 36,491 B；合计 181,942 B，仅按五个 Session 各一次计 |
| 实际 Workspace 指令注入文本 | 228,600 B，包含 Instructions、Workspace 指令及包装；不能与上一行相加当总上下文 |
| 新动态 user／runtime-context 文本 | 51,397／5,722 B；不含 agent-instructions，也不是逐请求重传的完整历史 |
| DSH system 文本 | 16,905 B，属于实际 runtime 指导；不混入公共 Agent 指南大小 |
| 工具定义 | 每份 30 个工具、规范化 JSON 25,009 B；6 次 request/header 合计 150,054 B，含 description／schema，非逐模型步骤累乘 |
| 日志 usage | 176 条 assistant/message，按 journal＋message.id 去重；`inputTokens=364817`、`outputTokens=59928`、`cacheReadTokens=9031936`、`totalTokens=9456681`，保持 provider 原字段语义 |

这组字节数不是 wire bytes、模型 token 或计费金额；实际 usage 没有用字节推算，也没有改善比例。原旅程有显式人类阶段指令，不能将其计为无人干预。原失败轮次 archive01—05 仍按 S4 记录保留，本次只复提取最终完整 archive06。

当前 P0 的公共源指南是 25,759 B。实际 Instructions 则由固定副本的 `TestSharedGuidanceInEffectiveSessionInstructions` 记录 legacy／CLI／HTTP、默认助理／Lead／worker／自定义／旧角色共 15 种组合：

| P0 实际 factory Instructions（UTF-8 B） | 默认助理 | Lead | worker | 自定义角色 | 旧角色 |
| --- | ---: | ---: | ---: | ---: | ---: |
| legacy | 30,578 | 30,391 | 29,800 | 27,053 | 27,077 |
| CLI | 33,997 | 33,810 | 33,219 | 30,472 | 30,496 |
| HTTP | 33,882 | 33,695 | 33,104 | 30,357 | 30,381 |

这些是组件 factory 交付字节，不替代新的真实模型采用证据，也不与历史 S4 总量直接计算节省。固定测试身份与普通 group 模式已保存在原夹具，未把身份长度或 transport 差异计成提示词优化收益。

## 5. 基线检查与交付边界

最终固定副本的源码逐文件核对无变化；`verification.json` 保存准确命令、退出码与日志 hash。原共享工作区日志另存，失败不覆盖。覆盖既有验收／输入、诊断运输、Agent 投影、普通非代码隔离、结束后历史消息恢复及 Session 固定指导，不做 P1 功能断言，也不新增镜像测试。

| 固定副本检查 | 结果／日志 |
| --- | --- |
| 协作 owner 定向 race：完整／短验收、原 ID／重启、真实证据门禁、诊断、finish 未知结果、Review 恢复、技术结论与完成分离 | 通过，81.296s；`frozen-owner-baseline-race.log` |
| Room integration 定向 race：认证 HTTP／生产 CLI 诊断、输入适配、非代码隔离、紧凑／detail 状态、离线帮助及 15 种实际指导装配 | 通过，69.376s；`frozen-room-baseline-race.log` |
| 结束／归档后的消息目标、原 ID 恢复及重启合同 | 通过，9.310s；`frozen-ended-message-baseline-race.log`，原 `TestCollaborationCoordinationExactTargetsAndReplay` |
| DSH 冻结 Instructions／新代次及变更拒绝 | 通过，4.912s；`frozen-instructions-baseline-race.log` |
| 真实 S4 journals 复提取 | 与原 summary 及逐条工具记录完全一致；没有运行新模型或业务写入 |

原共享工作区 owner 批次 90.331s 失败：`TestCodeAcceptanceRejectsWrongEvidenceAndIdentity/failed` 报 data race。栈指向 `codeAcceptanceFixture` 在 Runner 已启动后替换 `host.Code.Authority` 并初始化 `codeReviewAuthority`，同时 `maintainCode` 读取／调用该对象；这不能据此直接认定生产部署存在同样竞争。原失败日志为 `owner-baseline-race.log`。固定副本同范围通过不证明该竞争消失。本轮只定位与保留，不跨入夹具或维护链路修改；后续采用门禁必须单列这项，不能报告相关 owner race 全绿。

复提取命令（要求 Python 3.14+；`--output` 必须使用全新目录）：

```sh
python3 internal/room/testdata/collaboration_simplification_evidence.py \
  --journey .local/acceptance/collaboration-scion-s4-20261211-01/archive06 \
  --output .local/acceptance/agent-cognitive-load-p0-20261211-01/s4-reextract
```

后续 P1 可直接使用本记录中的原拒绝点、完整真实样本和固定组件入口；增加 missing indices 及改善 hint 均属于 P1，未由本次 P0 提前实现。P4 的新真实模型、完整原生闭环、其他部署组合及日常服务采用仍未验收。
