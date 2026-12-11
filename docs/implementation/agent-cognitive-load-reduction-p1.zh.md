# Agent 认知负担收敛 P1：准确缺项与恢复诊断

日期：2026-12-11。对应[主方案 P1](../AGENT-COGNITIVE-LOAD-REDUCTION-PLAN.zh.md#8-实施阶段与独立出口)。P1 诊断实施完成；验收使用本地组件、隔离 Git／平台夹具及生产 CLI。没有新模型／真实平台写入、P4 原生联合旅程或成本改善证明；Mac／Linux 日常服务均未升级，未创建提交。

## 1. 代码基线与范围

实施开始时保留了工作区原有的 Scion／协作恢复修改；共享 HEAD 随后前移至 `86584b959b5ea6b0ff65290f3f7bfe4cd60c2a1f`，原有相关修改已在该 HEAD 内。P1 仅在这些实现上增加诊断，不将既有恢复修复计为本次交付。[P0](agent-cognitive-load-reduction-p0.zh.md) 的固定副本、真实问题轨迹和历史 race 失败继续保留。

私有验证目录：`.local/acceptance/agent-cognitive-load-p1-20261211-01/`。保留每次测试日志及最终源码／日志清单；日志中的失败不覆盖。该目录不含新的模型旅程或成本比较。

## 2. 实际合同

- `validateAcceptance` 原漏项拒绝点返回准确、升序的零基 `missing_indices`，只计算当前已绑定 delivery 的原 `unverified` 位置。同文不同位置仍独立，不读取 notes／verification_refs，不生成验证证据或更改原业务准入。
- `missing_indices` 最多 64 项，与有效 delivery 的原上限一致；若历史异常快照超限且缺项超过 64，hint 明确说明列表不完整并指向原交付。不会返回完整要求正文或新的恢复对象。
- 越界项说明具体 resolutions 字段及合法范围；重复项和错 original 指明原 `delivery.unverified[N]`。没有原项目时继续要求空 resolutions。
- 普通验收、代码作者验收与合入结果验收保留相同拒绝语义；补齐后两条路径校验诊断的本次 `operation_id`。漏项拒绝仍为 `not_applied`，不保存新意图；Reviewer 可按真实证据修正同 ID 请求。
- 应用 `Diagnostic` → Room 薄投影 → `apiError` → CLI 只运输该字段。CLI 在原文本错误中增加 `missing_indices=[...]`，保留 reason／field／原操作／outcome／hint、非零退出、空成功 stdout 和成功 JSON stdout。没有全面改写错误格式或增加新的错误出口。
- 关联 Assignment／收件 Assignment 已不处于 prepared 时，在原消息拒绝点解释确切 Assignment、成员和 phase，提示停止新通知并由原 Lead/operator 处理保存结果／控制。保留原 `ErrBusy`／`ErrIdentity` 哨兵及权限顺序；同 ID/body 历史回执仍先于新消息阶段检查恢复，不能改目标或转发给替代 worker。
- acceptance／message 离线帮助同步说明新诊断。P2 的 guidance、original 省略及 P3 提示词去重均未实施。

恢复继续使用原 owner 分类：参数或版本拒绝只允许基于事实修正；已保存意图保留原 ID/body/revision；unknown 由原 operator 只读 reconcile；已确认结果保持 applied，不因后续责任受阻退回 unknown/not_applied。未增加重试器、全量 Progress 查询、远端读取、持久字段或授权能力。

## 3. 验证与保留失败

| 检查 | 结果／日志 |
| --- | --- |
| 新增缺项、准确字段与输出上限 owner 定向测试 | 通过，0.764s；`owner-targeted.log` |
| 认证 HTTP／生产 CLI 纠正缺项、原诊断与历史消息回执 | 通过，41.576s；`room-targeted.log` |
| owner race：验收、原 ID／重启、技术请求、finish、Review 确认／unknown／责任和权限 | 通过，128.720s；`owner-race.log` |
| 补充代码作者／合入结果验收及 completion race | 通过，53.404s；`code-result-race.log` |
| 最终 Room integration race：生产 CLI、缺项与恢复运输、权限、输入、普通非代码隔离、紧凑／detail、离线帮助及归档回执 | 通过，54.766s；`room-race-final.log` |
| 最终帮助文本的离线合同检查 | 通过，0.482s；`help-final.log` |

新增断言覆盖稀疏缺项 `[0,2]`、相同原文的不同位置、准确错项字段、0／64／超上限输出、拒绝前后状态不变、同 ID 补实际证据成功、未授权 worker 不获取缺项、保存技术结论不触发 finish。生产 CLI 的错误只输出到 stderr 并非零退出，纠正后返回可解析 JSON 及准确 acceptance ID。

第一次 Room race 批次失败，55.181s，日志 `room-race.log`：新增测试错误地预期停止后的 worker 能进入消息诊断，实际被原身份门禁先拒绝为 `snapshot identity mismatch`。已修正测试以保留身份优先级，并移除无充分公开入口证据的 worker-admission 诊断扩展，仅保留原关联／目标 Assignment 阶段拒绝点。没有放宽身份或角色校验。

P0 历史 owner race 失败不因本轮通过而消除；当前 HEAD 和当时固定源码不同，本次不宣称修复或否定历史竞争。没有人类介入新的业务流程；组件测试修正由开发者完成。P4 的真实模型行为、不再连续提交未修正请求、调用数及 token 收益仍未验证。

最终采用范围限于当前源码的 P1 组件合同；不据此宣称任意模型、Scion 后端／版本或部署组合通过完整闭环。后续按方案独立推进 P2—P4。
