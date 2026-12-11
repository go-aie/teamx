# S2a：Collaboration 消息业务目标

日期：2026-12-11。对应[主方案 §5.1 / §8](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md)。**S2a 已实施，定向组件与真实模型路径验证通过。** 本次在原 S1 工作区上实施消息目标简化；S2b、S3a/S3b 和 S4 不在本次范围。

## 实现

- `collaboration message` 保留关联 `--assignment` 与稳定 `--id`，正文支持 `target={"kind":"lead"}` 或 `target={"kind":"assignment","id":"准确目标 Assignment"}`。Room 从冻结 Lead / 该协作的准确 Assignment 恢复收件 Membership，继续使用原 `AppendDirectedMessage`、消息 key/digest、保存正文和 receipt。没有新增路由账本、缓存或消息持久版本。
- 请求先按原路径认证、验证关联 Assignment 的 caller 权限，再查原消息 receipt。重试从原 directed 正文恢复收件人；正文已经清理时用原 Assignment 的历史身份与 receipt digest 验证。原阶段不再允许新消息时仍可返回相同 receipt；同 ID 换正文、目标、关联任务或实际抄送集合冲突，不能将旧消息改发给新 worker。缺少准确原事实时拒绝。
- 首次发布保留 prepared 阶段、worker 执行准入及 `CanReport` 边界。交付后仍只能按原规则向 Lead 报告，普通消息不能开放编码；全局暂停继续阻断新发送。`shared` 只增加冻结 Lead 抄送，peer 私有正文不因 Lead 身份而自动可见。
- 历史 `target_assignment_id + target_membership_id` 与浏览器/operator 的 `target_membership` 输入保留。新旧 Agent 输入规范化到相同消息合同，可以互查同一 receipt。`target` 与任一旧目标字段混用明确拒绝，包括显式空串/null；诊断指出 `target`、稳定 reason、not_applied 和正确示例。目标不接受昵称或按任务找“最新 worker”。
- 消息解析放在局部 `collaboration_message.go`；问题保存、读取、发布、人类答复及 owner 逻辑沿用原路径。帮助、公共 Agent 指南与新建 Room 的 Lead/worker 模板同步正常短输入，旧形状仅在兼容说明中保留。

## 验证

私有证据目录：`.local/acceptance/collaboration-scion-s2a-20261211-01/`。日志、模型 Session、构建产物和原始账号/Room 数据不纳入文档。

| 检查 | 结果与证据 |
| --- | --- |
| 新目标、旧合同互通、问题回归、生命周期门禁与离线帮助 race | 12 个顶层用例通过，49.869s；`coordination-race.log`。包括 private peer/shared、归档后的原 receipt、同任务新 Membership、正式问题/真实 human reply/晚到答复原 owner，以及 delivery_ready 的原报告门禁 |
| 最终认证 CLI / HTTP、紧凑报告限制与 Session 指导装配 race | 4 个顶层用例通过，21.114s；`guidance-cli-race.log`。验证 `target` 混入显式空旧字段的 HTTP 400/准确诊断；OpenSession 工厂实际收到新公共消息指导，覆盖 legacy / CLI / HTTP 输入合同和内置/历史/自定义角色文字，未覆盖原角色 |
| 启动短路径、stdin help 与 UI/operator 回归 race | 22 个顶层用例通过，48.855s；`launch-ui-receipts-race.log`。包含 launch/launch-status、原卡片恢复及 UI supplement/projection；不是浏览器或真实 Hub 验收 |
| 最终历史恢复 / 新角色冻结 / 原 directed owner race | 6 个顶层用例通过，10.696s；`receipts-roles-final-race.log`。验证同 ID 更换目标 Assignment/关联 Assignment 冲突，新建 Room/worker 冻结当前模板；原 directed 持久故障恢复、清理及正式投递证明继续通过 |
| 架构 race | `go test -race ./internal/architecture` 通过，5.216s；`architecture-race.log` |
| e2e 编译 | `go test -tags=e2e ./internal/room -run '^TestCollaborationMessageRealDSH$' -count=1 -v` 通过，未提供模型 opt-in 时明确 skip；`e2e-compile.log`。随后单独执行下行真实模型路径，不将 skip 当作验收 |
| 真实模型消息路径 | 新增 opt-in `TestCollaborationMessageRealDSH`，使用原 dispatch fixture、生产 CLI、执行凭据、HTTP、消息 owner 和真实 DSH Session；`deepseek-v4.1-flash-1017` 的 worker→Lead、Lead→worker、peer/shared 三场景各一次均通过，48.252s，见 `real-model-01.log`、`real-model-01/*/report.json`、`result.json` 及保留的原生 Session |

真实模型场景使用隔离、可控任务后端和成员 Backend；DSH Session 直接接受当前公共/角色指导及该成员的真实执行凭据，不是运行中业务 Room 的 MemberAgent/Session 采用验收，也不是真实 Hub。每场景实际为 1 次 message 业务 CLI/HTTP（200）、1 次离线 message help、1 次输入文件准备；格式纠正、无效重试、旧目标字段、私有配置诊断读取均为 0。按工具 ID 去重 start/completed 更新后计数，不能把两条更新算成两次调用。细目及 UTF-8 输入/输出字节数见 `real-model-audit.json`；没有可比旧模型轨迹，不报告改善比例或 token 节省。

复验真实模型：设置绝对路径 `TEAMX_COLLABORATION_MESSAGE_MODEL_CONFIG` 和全新私有 `TEAMX_COLLABORATION_MESSAGE_OUTPUT`，运行 `go test -tags=e2e ./internal/room -run '^TestCollaborationMessageRealDSH$' -count=1 -timeout=12m -v`。模型配置、凭据及 Session 仅保存在私有路径；平台任务事实为替身，remote_business_writes=0。

## 首次失败及采用边界

- 第一轮新目标/旧输入互通、peer/shared、认证 CLI 和本地诊断通过（`targeted.log`，16.585s）。补充正文清理与重启场景的 `recovery.log` 首次失败：夹具准备了替换 worker 却没有启动，重启被原 `collaboration_prepared_execution_unavailable` 门禁拒绝。已将这个准备阶段成员按原 owner 归档，再进行重启验证，没有修改或绕过生产启动门禁。后续 coordination race 包含该场景并通过。
- 新建角色模板可使用短目标；已有 Room 的冻结角色和自定义 instructions 没有被覆盖，已有 Session 没有被轮换或迁移。历史完整输入仍须通过原权限和消息 digest 校验；已归档 caller 不因 receipt 恢复而重新获得执行凭据或成员权限。
- 本次没有提交或部署，没有修改业务 Room、重新派发真实任务或操作真实 Hub。Mac / Linux 日常服务均未由本轮升级、替换或重启，源码与隔离验证不能证明日常服务已采用 S2a。完整真实 Hub/模型/浏览器编码闭环及恢复仍归 S4。
