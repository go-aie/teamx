# S0：Collaboration / Scion Agent 简化基线

日期：2026-12-11。状态：**S0 完成，可进入 S1。** 对应[主方案 §8](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md#8-开发顺序与阶段完成条件)。S0 仅固定合同和证据，没有实施后续功能或部署。

## 1. 源码和证据位置

基线 HEAD：`694e083f3d7b6ee9755c1aa9c031fd87a68bf09d`（`feat: simplify collaboration startup`）。开始时 `git diff HEAD --stat` 为空，受跟踪源码没有未提交修改。主方案及其他规划/旧实施文档、`internal/room/policy_dsh_real_test.go`、`policy_process_e2e_test.go` 等为已有未跟踪文件，未算作 S0 新增代码。

私有证据根：`.local/acceptance/collaboration-scion-s0-20261211-01/`。

- `source-baseline.json`：HEAD、起始差异及 1,518 个相关文件 hash，包含 Room、共享协作 owner、Scion 两层、工具 Skill、架构测试、启动/P4 记录和 Scion 锁文件。
- `git-status-before.txt`：完整起始工作区清单。
- `original-failures/`、`original-failures-summary.json`：原故障 Room 的四份压缩 Session 原字节副本、来源/hash，以及 33 条相关 tool/call 和对应 tool/result。包含失败、成功纠正和诊断读取，不是 33 次业务失败或完整命令总数。
- `contract_probe_test.go`、`probe-overlay.json`、`contract-probe.log`：离线调用生产 CLI 帮助、CodeArguments 和错误转换的临时探针。未加入长期测试，不锁定旧缺陷。
- `historical-evidence.json`、`mac-runtime-baseline.json`：本次重新读取的历史报告索引/hash及 Mac 日常构建观测。

原始私有正文不写入本文。S0 未修改原 Room、Session、任务、派发、平台写入、Scion 版本、provider 或合入授权。

## 2. 给 S1 的直接交接

| 入口 | 当前实测 / 待处理点 |
| --- | --- |
| `internal/room/collaboration_cli.go`、`collaboration_help.go` | 根 CLI 帮助 22,099 UTF-8 字节；根正文另叠加验收 workflow/code 帮助。28 个子命令中 14 个回退根正文，每项 12,956 字节：prepare-lead、message、question、question_read、publish_question、reply、constraints、checkpoint、start、stop、pause、continue、reconcile、control |
| 同上 | status/delivery/acceptance/request_changes/finish 帮助分别为 11,842 / 12,689 / 11,032 / 10,741 / 10,274 字节，仍叠加其他完整合同。根/plan 附文有「first plan」旧指导；publish/root 还有未按已准入组合更新的 launch gate 描述。launch 专属帮助已对齐直接启动，须保留 |
| `internal/platform/scion/code_arguments.go` | `review ls` 通过此层；带 `--repo` 拒绝。顶层 `op-status ID`、`repo info` 拒绝；`review op-status ID`、`repo show` 通过此层。通过参数层不等于原生命令或 Hub 成功 |
| 同上 | `review create --help` 被拒；`help review create` 通过。探针同时保留 `review create --help --title x`、`help review create --repo OTHER`、实际 `review create` 和 `land` 的拒绝，帮助修复不能放开执行/目标覆盖 |
| `internal/app/builtinplatforms/scion/process.go`、`internal/room/tools.go` | ProcessAdapter 提供 CodeArguments/CodeVerificationArguments；Room 按实际 code policy 和身份选择。原生 argv 知识继续留在 Scion 扩展 |
| `internal/room/tools_builtin.go:toolRuntimeError`、`service.go:writeAPIError` | 当前 managed_code_write_required 是普通 error，没有转为可披露 Diagnostic。探针沿这两个生产函数得到 HTTP 500、code=failed、message=operation failed 和「Outcome may be uncertain」；缺准确 reason/field/not_applied。本地拒绝不能解释为远端断连或写入 unknown |
| `internal/app/builtinplatforms/scion/guidance.go`、`guidance/`、`workspace.go` | 当前只有 Default/Restricted Skill，没有 managed-code topic；普通正文保留 `--repo`、原生写示例。沿既有 topic 机制提供受管入口，保留普通 Room 原生能力及受限模式边界 |
| `internal/room/prompts/agent-guide.md`、`collaboration_defaults.go`、工具 usage Skill | 公共规则、Lead/worker 和 code workflow 重复；S1 按职责去重，参数移至准确子命令帮助。S2/S3 的未来紧凑字段尚不可用，不能提前写成正常调用 |

以上字节数不是 token 数或改善比例。探针共读取根及 28 项子命令帮助，均无认证、离线可读；复现 12 组 Scion 参数，不启动原生子进程、不联系 Hub。错误转换复现是局部生产函数调用，不冒充一次认证工具 HTTP 请求。

### 必须保留的启动行为

已有实现见[启动单一入口](collaboration-launch-entry.zh.md)，对应 `collaboration_launch_input.go`、`collaboration_conversation.go`、`collaboration_launch_output.go`、`collaboration_launch_status.go`：

- 正常 `source_seq + task_url`，无需 plan；`integration_id` 是原任务范围内准确编号字符串；完整引用同时提供必须一致。唯一终点可推导，歧义沿原卡片。
- 账号选择完成继续原 launch ID/输入；创建 Room 前可用 `launch-status --id` 恢复选择。取消、原暂停/结束/删除、unknown 和原身份约束不绕过。
- `dispatch_enabled` 立即 send 原样 room_link 后结束，不 sleep、例行轮询或等 worker。明确 not_applied 且全部 effects=not_started 时报告 blocker 后结束。部分准备/失败保留原 ID 和准确效果，不能类推全未执行。
- CLI 保留紧凑卡片，浏览器仍用完整卡片；不截断正文或恢复强制 plan/code_policy 拼装。

启动 race 本轮执行 19 个顶层用例，包含 link/replay、missing link、link mismatch/empty repository、account continuation、compact confirmation、integration scope、cancel bypass、ambiguous integration、intent 跨 ID/重启和 launch-status。准确测试名见 `launch-race.log` 及 `collaboration_launch_input_test.go`。

覆盖缺项明确保留：同 ID 账号取消测试不单独证明选择过期、换 ID 补账号绕过取消等全部组合；跨 ID intent 测试不能替代这些专门组合。S1 根据改动补齐原用例，不把 S0 当作整个 §9 矩阵通过。

## 3. 原始失败及后续纠正

| 原记录 | 解释和后续事实 |
| --- | --- |
| 失败 worker Session 原 tool/call 97：`review ls --repo …`；129：顶层 op-status / repo info；均收到通用失败/不确定提示 | 与当前本地准入及错误转换复现一致，不能证明 Hub 断连。准确记录和结果在 `original-failures/calls.jsonl` |
| 同 Session 199/206/213/220 的 message 返回 request；Lead 原记录 400 的空目标 Assignment + worker Membership 返回 identity | 当前准确目标合同拒绝，不证明定向消息通道损坏。S2a 才改为业务目标解析 |
| 原 Lead Session 354、另一 worker 97 的无仓库覆盖查询已有成功结果 | 必须保留纠正成功；不能沿用最初失败推定当前不可用 |
| 原 Lead Session 347 的 `timeout` 不存在，脚本随后打印 EXIT 0 | 壳层输出不是原生命令成功证据，不以管道后的零退出码判定成功 |
| 原 Room 配置本次读取 session_max_turns=16；轨迹已有后续诊断及更正 | 字符串长度、idle 或轮换阈值不是任务总回合耗尽。S1 指导与 S3 状态应基于真实 owner 信息 |
| 主方案 §2.1 的 #21 已 published、无 Review/delivery | 是原故障时点，后续轨迹已继续推进并讨论 Review。S0 未把旧快照当当前状态，未重派/补写/接管 |

## 4. 当前合同归属：供后续单元复用

| 命令组 | 当前输入 / 返回 / 唯一 owner |
| --- | --- |
| plan / launch / launch-status | source 身份和原人类请求；只读 preview、紧凑 launch/startup 或原状态回执；原 create/Workspace/选择/控制 owner |
| end / delete | 原作者的新指令、launch_id、完整 target RoomIdentity、独立稳定 ID、首次 control revision；原结清/删除回执；本轮不省 target |
| prepare-lead / overview / status | 原 create ID/Room 或准确 Assignment；准备回执、冻结 scope/progress、完整 ExecutionView；不混同 launch/Assignment ID |
| message | 关联 Assignment、稳定 ID、text、target_assignment_id+target_membership_id、shared；空目标 Assignment 专指冻结 Lead；原 directed receipt/key/digest 先查重再查当前准入 |
| question / question_read / publish_question / reply | 保存原问题仍需 turn_number；读取/发布仍需原 object/unit/question_ref 和必要 question_owner；省略 owner 沿历史 worker 语义。原 followup 存储和 notice receipt 保留作者及实际 human 答复；已公开列表不能代替首次发布解析 |
| checkpoint / publish / review / delivery | 原 worker 和原 Assignment；publish 仍需带 Repository 的完整 ExpectedHead，review 使用 publication_id/title/body；delivery 仍含完整 base/branch/dependencies 和 code-policy ReviewSnapshot。修订需 supersedes_delivery_id；原 Runner/Execution 账本不变 |
| acceptance / request_changes / merge / finish | Lead/operator；delivery ID/digest、准确验收/操作引用、完整 subject 和真实 checks/resolutions；原 acceptance/Review/merge/completion owner。author 的 SameCandidate、target_input 的 SameVersion、合入结果独立检查和最终原生完成/本地结清保持独立 |
| start / stop / pause / continue / reconcile / constraints / control | 原 operator 权限、稳定操作 ID及对应 owner 版本；unknown 只读原意图恢复，技术消息不能解除控制 |

版本归属保持：publish/review/acceptance/request_changes/merge/交付修订用 Execution.Revision；pause/continue/reconcile 用 execution control_revision；普通 control 用协作 control record revision；authorize_final 用 execution revision；constraints、start 分别用 constraints、prepared journal revision。不新增自动刷新/盲重试。

状态复用 `ExecutionView`、`TaskProgress.Reasons/Next`、原 `ProjectProgress` 和 `collaboration_progress.go`，不另建下一步引擎。

指导采用：内置角色创建时冻结进 Room；`runtime_assembly.go`、`memberWorkspaceInstructions`、Scion Workspace 和 `dsh.go:componentOptions` 合成 Session 指导。新 Room 可用新模板；已有 Room 正常新 Session 不覆盖冻结角色；恢复中的 Session 按原冻结/恢复规则；自定义 instructions 不覆盖。S0 仅核对源码，未创建/轮换/恢复业务 Session。新指导及旧调用的实际采用须在对应增量/S4 验证。

## 5. 验证结果和复验入口

| 本轮命令 | 结果 / 私有日志 |
| --- | --- |
| `go test -race ./internal/room -run '^TestCollaborationLaunch' -count=1 -v` | 19 个顶层用例通过，38.207s；`launch-race.log` |
| `go test -race ./internal/platform/scion ./internal/app/builtinplatforms/scion ./internal/architecture` | 三包通过，5.151 / 3.118 / 4.985s，均无 cached 标记；`scion-architecture-race.log` |
| `go test -race ./internal/room -run '^TestCollaboration(Coordination\|StdinHelp\|SourceRoleAndInput\|DefaultCodePolicy)' -count=1 -v` | 10 个顶层用例通过，39.609s；`execution-boundary-race.log` |
| `go test -race ./internal/app/collaboration -run '^Test(CodeWorkflowIndependentGitContract\|CodeAcceptance\|CodeResultAcceptance\|TaskProgress\|FinishPreconditionDiagnostics)' -count=1 -v` | 16 个顶层用例通过，41.166s；`owner-contract-race.log`，含本地真实 Git/独立评审合同 |
| `go test -overlay .local/acceptance/collaboration-scion-s0-20261211-01/probe-overlay.json ./internal/room -run '^TestS0CollaborationContractBaseline$' -count=1 -v` | 通过，0.776s；`contract-probe.log` |

本轮所选测试没有首次失败再重跑成功；预期业务拒绝保留，不称缺陷已修复。未跑全仓库或完整 Room race，未重新执行真实模型/Hub/浏览器/归档旅程。

历史证据本次重新读取、计算 hash，未当作新验收：

- 启动：`.local/acceptance/collaboration-launch-entry-20261211-05/{ok,empty}-{1,2,3}/report.json` 六份均 passed，`deepseek-v4.1-flash-1017`，每份一次 launch；成功 3 次 200、空仓库 3 次 409。原 `TestCollaborationLaunchRealDSH` 断言无 plan、例行 launch-status、sleep/workbench 等待和截断。真实 DSH + 合成 Scion 子进程/HTTP，remote_business_writes=0。
- [P4 完整闭环](scion-collaboration-code-acceptance-p4.zh.md)：固定 macOS arm64 个人 standard 的模型/Hub/UI/重启证据。`archive04/report.json` 仍为 failed；额外清理 control end 被拒。后续 `completion-audit.json` 为 passed/read_only/all_business_gates=true，清理驱动回归为 passed，`acceptance-link.json` 关联原业务回执与只读审计。原失败不抹去；不是当前 HEAD 或未来简化接口的新验收。

后续复用入口：`TestCollaborationLaunchRealDSH`（e2e，显式 model config + 全新 output）；`TestCollaborationAcceptanceRealDSH`（e2e，`TEAMX_COLLABORATION_ACCEPTANCE_REAL=1` 及 config/output，任务后端可控）；`TestCodeEntryRetainedClaimRealHub`（e2e，`TEAMX_SCION_TEST_ISOLATED_CONFIG`，隔离回环官方后端、确定性动作）；完整旅程沿 P4 的 `TestCodeWorkflowArchiveRealHub`（e2e collaboration_real，显式 archive/isolated config/Scion config/release/output）。`TestCollaborationEpicRealCoding` 原场景不覆盖完整合入，不能代替 P4 驱动。

## 6. 部署及结论

本次只读确认 Mac 日常进程 PID 38106 的已加载 `bin/teamx` inode 与磁盘一致；build info 为 `vcs.revision=85c3c46a8d96738dda9c906e40403501bbc11557`、`vcs.modified=true`，hash 见 `mac-runtime-baseline.json`。dirty 构建不能只凭提交字段证明包含或不包含某项改动；未证明其等价于启动 HEAD。Linux 日常构建未连接核查。Mac/Linux 均未由 S0 升级、替换或重启，不宣称已采用后续执行简化。

S0 已固定源码、启动基线、原失败及纠正、执行合同/帮助/错误和所用验收组合。下一步按当前主方案进入 S1；S2a/S2b、S3a/S3b 及 S4 各自验收和实际指导采用仍待完成，不以 S0 通过宣称整体稳定性已提高。
