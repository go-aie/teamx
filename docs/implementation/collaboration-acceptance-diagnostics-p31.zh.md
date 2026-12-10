# P3.1：验收诊断与 Agent 纠错

日期：2026-12-10。范围对应[主方案第 5.5 节](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)。本次只实施 P3.1，P4 拓扑和 P5 组合验收另行推进。已通过本地回归与真实 Lead＋受控平台专项验收，结果见下文。

## 实现

- 协作应用层在 `acceptance`、`finish`、`request_changes` 和交付修订的实际拒绝处返回可由 `errors.As` 识别的 `Diagnostic`。保留原错误链、HTTP 状态与权限边界，不解析远端错误正文。
- Room 将其映射到原 `requestDiagnostic`。HTTP 在转换基础错误码之前保留包装诊断，包括原先会提前返回的任务错误分支；真实 CLI 保留 reason、outcome、原操作 ID、字段、版本及 hint。
- 先执行原身份／权限检查。执行暂停、停止、待处理控制、在途操作和未知原生写入优先于验收／版本参数提示；已保存的成功回执仍可按原 ID／正文读取。
- 只在 owner 确认本次拒绝发生于业务保存／原生调用之前时返回 `not_applied`。已经保存的完成尝试保留原 `finish_receipts`、`failure_stage`、`native_started` 和结清依据；未知写入只给原操作员核对入口。
- 补充核验时工具撤权明确指向原 worker 的准确 agent_id／membership_id，不再误指向 Lead。该门禁同样用于已保存请求的接续，因此不在配置回调中擅自标记整个请求未应用。
- 缺失验收不再被解释成执行权冲突。hint 明确 Lead 可在原权限内读取 status、核验准确 commit、保存正式结论、检查回执并 finish，无需笼统请求人类继续或 reconcile。
- 结构化检查指明实际失败字段。特别区分 `delivery.unverified`、作者 `verification_refs` 和 `notes`：未验项为空或省略时必须使用空 resolutions，不能从作者说明补造要求。
- 专属 help、顶层 CLI help、公共 Agent guide、默认 Lead 指引和 usage 示例同步完整操作顺序、结论复用、稳定 ID、有界纠错及真实未知写入的处理规则。核验耗时后应重新读取当前 Execution.Revision 再保存。

没有新增持久状态、恢复流程或工具授权，没有降低正式验收、原生评审、原生关闭和物理结清门禁。

## 诊断合同

| reason | 处理 |
| --- | --- |
| `acceptance_missing`／`acceptance_not_found` | 读取当前 status，保存真实正式结论，再引用返回 ID 完成 |
| `acceptance_stale`／`acceptance_decision_mismatch` | 按准确交付与真实证据重判，不自动升级为 accepted |
| `delivery_mismatch`／`execution_revision_conflict` | 核对当前交付、digest、执行 revision，保留已有原意图 |
| `acceptance_checks_incomplete` | 根据准确 check／resolution 字段补真实证据、补充核验或返工 |
| `execution_paused`／`execution_stopped`／`execution_control_pending` | 操作员沿原控制处理，技术写入不能解除 |
| `worker_tool_*` | 操作员修复原 worker 的准确成员平台配置，保留撤权和原技术请求回执 |
| `execution_operation_in_progress`／`operation_conflict` | 查看原操作及结清结果，已有 finish 不被新 ID 替换 |
| `finish_prewrite_failed`／`execution_settlement_pending` | `attempt_saved`：本地尝试已保存；查看原 failure_stage／native_started，不声称整个请求未应用 |
| `native_write_unknown` | `unknown`：保留原引用，仅由操作员核对，禁止重放 close 或换 ID 试探 |

更正正文／版本属于新意图，只有明确 `not_applied` 后才可在读取并判断当前状态后使用新稳定 ID。响应丢失或接续已保存尝试仍使用原 ID、正文与引用。相同原因、相同依据不得重复调用；未知 reason 不被推断为可重试。

## 已有 Session

冻结 Room 角色和原 Session 正文不被静默覆写。新建 Session 加载更新后的公共 guide；已有 Session 通过当前生产 CLI 的 scoped help 和实际工具错误获得完整下一步。恢复继续服从既有指纹、冻结指令、原输入、动作结果、暂停与结清门禁，不为更新指引强制重建房间或重放旧工具。

真实模型专项的已有 Session 场景先用缺少本阶段新增公共段落的旧指引运行并完成一个真实回合，再在同一个原生 Session 中处理交付。实际 `finish` 返回缺少验收的诊断后，模型自行核验、保存结论并完成。记录包括实际 Instructions、回合输入、HTTP 调用和压缩原生 Session 工具结果；原 Room 配置字节与原生 Session 均保持。

## 验证入口与证据范围

确定性回归覆盖缺失／伪造／失效结论、错误 decision、交付／digest／revision 变化、真实未验项、虚构 resolution、暂停／停止／未知写入优先级、越权、持久记录不变、稳定回执及错误链。HTTP JSON 和真实生产 CLI 验证诊断字段、下一动作与隐私边界。

```sh
go test -race ./internal/app/collaboration/... -count=1 -timeout=3m

go test -race ./internal/room \
  -run '^TestCollaborationAcceptance|^TestCollaborationStdinHelp|^TestAgent.*Diagnostic|^TestAgentCommandHelp|^TestScopedHelp|^TestUsageSkill|^TestSessionRecovery' \
  -count=1 -timeout=4m
```

真实模型专项独立 opt-in，要求当前绝对配置路径和不存在的私有输出目录：

```sh
TEAMX_COLLABORATION_ACCEPTANCE_REAL=1 \
TEAMX_COLLABORATION_ACCEPTANCE_CONFIG=/absolute/config.toml \
TEAMX_COLLABORATION_ACCEPTANCE_OUTPUT=/absolute/new-private-output \
go test -tags=e2e ./internal/room \
  -run '^TestCollaborationAcceptanceRealDSH$' -count=1 -timeout=16m -v
```

每个场景使用原 Lead MemberAgent、真实 DSH／模型、生产 CLI、绑定执行凭据、HTTP 和原 Runner。worker 与任务来源为受控夹具，不调用真实 Scion。模型独立运行准确版本的本地核验命令；测试程序不替模型写纠错场景的验收记录。单回合上限 2 分钟，每场景等待上限 4 分钟、成员最多 6 回合、模型输出上限 8192 tokens，并检查验收请求次数有界。

| 专项场景 | 必须观察的结果 |
| --- | --- |
| 已有 Session 漏验收 | 第一次 finish 真实拒绝；模型自行读取／核验／保存 acceptance／完成；保持同一 Session |
| 正常路径 | 无故意制造的 finish 错误，按正式结论完成 |
| 复用有效结论 | 读取并引用已有结论，模型不例行新增 acceptance |
| 旧结论失效 | 先拒绝准确旧引用，再由模型核验当前交付并保存新结论完成 |
| 原生结果未知 | 只观察到一次被拒绝的模型 finish，无新验收、无第二次 close、无越权 reconcile |

原生结果未知由隔离后端在实际应用关闭后丢失响应产生。模型观察结果保持 unknown；测试结束后由测试操作员按原 reconcile 做清理，二者分别记录。复用与失效场景的前置结论由夹具建立，不能算作模型独立验收证据。

另复用 `TestWorkContinuationRealRuntimeFailure/instructions-upgrade` 检查当前真实 DSH 的既有 Session 恢复合同。该用例使用受控本地模型上游，分别报告，不计为真实外部模型验收。

初轮真实模型暴露了把作者验证说明误当未验项、重复提交无效 resolution 的诊断缺口；补充了准确字段和空未验项提示后重新验收。私有运行记录保留于 `.local/collaboration-acceptance-p31-20261210-*`，不将早期失败标为通过。

本轮结果：

- 应用层完整 race 回归、Room 验收／诊断／帮助／Session 恢复定向 race 回归通过；撤权后拒绝技术请求并准确指出原 worker 的专项通过。
- 真实模型为 `deepseek-v4.1-flash-1017`。最终完整运行 `.local/collaboration-acceptance-p31-20261210-03/` 的五个场景全部通过，用时约 153 秒；每个场景保留一个真实原生 Session 的压缩工具轨迹。已有 Session 场景只有首次缺验收拒绝和纠正后的成功 finish，未知写入场景只有一次模型 finish，没有替代 close 或越权 reconcile。
- 结论复用场景没有新的模型 acceptance；失效结论场景由模型保存当前交付的新结论。lease 维护可能改变 Execution.Revision，模型按明确拒绝读取新状态后纠正；不放宽 revision 门禁，也不把未应用的新意图与已保存尝试混为一谈。
- `TestWorkContinuationRealRuntimeFailure/instructions-upgrade` 通过，保留既有恢复合同。这里使用真实 DSH／受控模型上游；不把它计入上面的真实外部模型专项。

本次不升级 Mac／Linux 日常服务，不操作现场房间或真实远端任务。此专项不替代 P5 的真实 Scion／浏览器组合验收。
