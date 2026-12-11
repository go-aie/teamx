# Agent 指导、版本与状态输出精简

日期：2026-12-11。范围：根 Skill 可读性、协作 revision、Agent CLI 状态与帮助、飞书本地参数诊断。基于当前工作区，保留此前 S1—S3 与其他并行改动。未提交、部署、重启日常服务或迁移已有 Session。

## 实现

- **根 Skill**：无 provider 的根 setup/configuration 返回共享流程和实际选中平台的准确配置入口；已知 provider 直接读取 `platforms skill --provider PROVIDER --topic configuration`。通知总开关、工具和选择卡 topic 保留直接工作流。未选择平台不出现，部署禁用仍显示原原因；不提高 64 KiB 上限，不截断流程。公共指南、usage、topic 和 CLI 帮助同步这一边界。
- **revision**：成功 scope 验证仅刷新时间，以及同责任、同动作集合/维护模式/源事实的有效授权续期，持久化并更新准入，但不推进 Execution.Revision。过期授权恢复、授权/事实变化、后台失败、控制和业务提交继续推进。维护写入仍先保存原 PendingID，在同一锁下调用原 owner；未知结果保留原意图、不重放。保存失败阻断执行。没有增加业务版本字段、迁移或自动刷新请求版本。
- **状态输出**：仅 Agent CLI 的 execution 回执作展示投影，保留当前交付、有效验收、当前发布/Review/合入、指定原操作及全部未解决操作。历史交付/结论/成功回执按需由 `collaboration status --assignment ID --detail` 恢复。只有确实省略历史时才附 detail 提示，不要求正常路径补读。HTTP、operator 输出、持久记录与业务校验保持完整，旧 Session 仍可通过准确提示读取历史。
- **指导**：公共协作说明去重，角色职责和具体阶段语法继续分属角色/子命令；acceptance 与 finish 各给所需阶段合同。去除强制同 shell 获取/提交 revision 的工作规避。真实业务冲突仍需重新核对受检 delivery，已保存或未知写入仍使用原 ID/body/revision。target_input=true 保留完整实际 subject；独立检查和合入结果验收不省略。用户请求的结果明确通过 send 发布，内部例行进度可保持私有。
- **飞书诊断**：read 的 object/target/scope、未知参数/位置参数、文档 URL 缺失、动作 JSON 缺失/损坏和不支持命令在调用 Host 前返回 field/reason/not_applied/hint。错误不回显输入值；不把真实平台错误、未知结果或撤权改成可安全重发。

## 输出量

同一次修改前后按 UTF-8 字节计量，不推算模型 token。源文件基线及计量在本地 `source-sizes.json`，测量不代表总体可靠性提升。

| 内容 | 修改前 | 修改后 |
| --- | ---: | ---: |
| 统一公共 Agent 指南 | 31,254 B | 28,799 B |
| acceptance 完整帮助 | 12,633 B | 5,700 B |
| finish 完整帮助 | 11,875 B | 3,697 B |
| 全平台根 setup | 原超限、读取失败 | 24,302 B |
| GitLab / 飞书 / Scion 完整 provider setup | 不作为本次收益基线 | 29,826 / 34,268 / 33,002 B |

带十个历史版本和未知操作的隔离状态夹具，完整 JSON 为 33,591 B，默认输出为 5,597 B；原数据逐字节不变，未知 publication/Review/merge/finish、缺失回执/快照的未证实成功、当前证据及指定原操作保留。这是历史较多夹具的展示计量，不能外推普通状态或业务总上下文收益。

## 验证

私有产物：`.local/acceptance/agent-cognitive-load-20261211-1artnr3s/`。原模型消息、配置、凭据、Session 和工具正文不入库。

- 修改前 `TestTaskGuidanceKeepsRecoveryAndReuseContracts` 复现 `guidance exceeds output limit`；修改后根入口、独立 provider 完整流程和恢复合同通过。
- 定向覆盖真实 CLI/认证 HTTP 的紧凑状态与 --detail、HTTP 完整历史、短发布/验收兼容、实际 Session 指导装配及全部协作子命令离线帮助。
- 维护/观察两种 owner 模式覆盖时间刷新、动作收窄、源事实变化、过期授权、未知与保存失败；旧受检版本在成功租约/范围刷新后仍可保存实际结论，业务提交与失败继续推进 revision。
- 飞书参数用例确认未调用 read/document/resolve/execute Host，Call 仍结清；提交值不进入诊断。原未分类平台未知错误边界保留。
- 架构 race 已通过。平台目录、飞书应用与共享工具整包 race 通过；owner 整包与选定 Room integration 首轮的失败和最终定向复验见下文。

真实模型 author 路径采用既有生产 CLI、认证 HTTP 和原 Runner：`deepseek-v4.1-flash-1017` 通过，平台为受控夹具，真实远端业务写入 0。模型实际执行版本绑定的独立检查，保存 1 次 acceptance，读取 2 次 status，HTTP 拒绝/revision 纠正均为 0。按原生完整日志 callId 去重共 9 次工具调用，输入/输出 4,154 / 23,233 B，完整输出均存在；两次 read 和一次 write 均在隔离输出目录。该路径包含 2 次离线帮助，不作为理想最短流程。没有相同旧合同的成对模型基线，不报告可靠性改善比例。

真实模型发布/Review/交付路径亦通过（32.88s）：1 次 status，publish、review、delivery 各成功一次，HTTP 拒绝和 revision 纠正为 0，真实远端业务写入 0。平台及作者事实为受控夹具；不据此报告真实代码测试或 Hub 验收。它验证默认状态投影仍能提供后续操作所需准确引用和版本。完整轨迹按 callId 去重为 7 次工具调用，输入/输出 1,842 / 19,543 B，包含 4 次离线帮助；没有将 shell 批处理的多条 CLI 隐藏为单个业务调用。

首次 owner 整包 race（337.779s）仅 `TestCodePreparationMaintainsAuthorityWithoutHoldingLocks` 失败：旧断言以 revision 增长证明维护成功。修改为核对实际 ObservedAt/DueAt 前进、责任引用不变、PendingID 清除、准备期间准入仍关闭；保留最终准备不得覆盖并发授权的原断言。没有修改生产实现迎合旧版本计数。该用例与新 revision/诊断用例的最终定向 race 通过（3.723s，`final-maintenance-race.log`）。其余 owner 首轮用例未报告失败；未将首轮失败改写为整包通过。

Room 选定 collaboration/code-policy/指导 integration race 首轮运行 605.002s，仅 `TestPlatformSkillTopicHelpNeedsNoService` 失败：帮助改写漏掉了仍有效的省略 topic 用法。补回准确说明（带 provider 省略 topic 返回该 provider 完整指导，两者都省略返回共享流程和平台路由），并定向复验。没有改变参数准入、提高上限或删除这一断言。首轮亦保留 discarded Session cleanup 诊断输出；没有据此更改业务 Session 或清理逻辑。

最终历史/未知证据与根指导定向 race 通过（7.558s，`final-history-proof-race.log`）；包含新增缺失成功证据的保留检查。最后的帮助/状态/Session 装配综合定向 race 通过（9.165s，`final-guidance-status-race.log`）。这与上述首轮批次分别记录，不报告全仓测试通过。 飞书认证 CLI/HTTP 的准确参数诊断、动作原回执/账号与慢读取撤权结清检查亦通过（13.635s，`final-lark-transport-race.log`）。

原 S4 综合协作仍按其独立验收记录判断。本轮不据局部模型通过宣称真实 Hub、完整编码闭环或已有 Room 已采用。Mac/Linux 日常服务未由本轮升级或重启。

复验命令（均为本地组件/受控集成，无真实 Hub 业务写入）：

```sh
go test -race ./internal/architecture ./internal/app/platforms ./internal/app/builtinplatforms/lark ./internal/platform/tool -count=1
go test -race ./internal/app/collaboration -run '^(TestCodePreparationMaintainsAuthorityWithoutHoldingLocks|TestCodeMaintenancePreservesOnlyUnchangedGrantRevision|TestLeaseAndScopeRefreshDoNotInvalidateAcceptance|TestAcceptanceDiagnostic.*|TestFinishDiagnostic.*)$' -count=1
go test -race -tags=integration ./internal/room -run '^(TestCollaborationAgent.*|TestPlatformSkillTopicHelpNeedsNoService|TestTaskGuidanceKeepsRecoveryAndReuseContracts|TestPlatformSetupProviderRoutesRemainCompleteAndBounded|TestSharedGuidanceInEffectiveSessionInstructions|TestToolLocalDiagnosticKeepsOutcomeAndUnknownBoundary)$' -count=1
go test -race -tags=integration ./internal/room -run '^(TestPlatformEntriesLarkIndependentProfilesAndBuiltinDispatch|TestPlatformEntryBuiltinActionExecutionRetainsReceiptAndAccount|TestPlatformEntryBuiltinSlowReaderRevocationSettles)$' -count=1
```

模型复验沿用 `TestCollaborationAcceptanceInputsRealDSH` / `TestCollaborationCodeInputsRealDSH`，必须提供它们各自声明的绝对配置路径与全新私有输出目录。运行真实模型会访问配置的模型服务，平台仍由受控夹具提供。

恢复核对：本轮业务实现与保存的源码清单一致；并行工作另给 Lead 模板增加了复用原人类已保存准确目标授权、避免重复索要授权的说明。该新增说明保留，先前两次模型轨迹不作为其采用证据。当前模板的 Session 指导装配定向 race 复验已通过（`recovery-guidance-race.log`）。
