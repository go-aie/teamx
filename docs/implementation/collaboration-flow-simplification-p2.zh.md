# Collaboration 流程收敛 P2：一次提交交付

日期：2026-12-12。对应[主方案 §5](../COLLABORATION-FLOW-SIMPLIFICATION-PLAN.zh.md#5-p2把发布review-和交付组合为一个步骤)。P2 实现及定向验收完成；首批到此停止，P1b、P3a 及后续阶段未实施。

## 实现与边界

新增 `collaboration submit_delivery --assignment EXACT_ASSIGNMENT --id STABLE_DELIVERY_ID --revision EXECUTION_REVISION --input FILE|-`。CLI 输入为作者报告本身：准确 commit、实际 changes／author_checks／verification_refs／unverified、Review title/body，返工另带准确 supersedes_delivery_id。HTTP 使用同一类型的 `submission` 字段。仓库、账号、分支、基线、依赖及中间引用由服务恢复。

HTTP 保存意图后返回；Agent 默认结果只含 Assignment 引用、submission ID、处理状态／已保存 delivery ID、当前原操作及责任方／诊断。`processing` 不表示正式交付。worker 结束回合，原 dispatcher 在 Room 控制及原公平预算内，每轮至多推进一个子步骤。Lead 通知继续由原正式输入 owner 发布；交付保存后丢失通知响应，可幂等补发。

| 判断 | 最终调用与消费者 |
| --- | --- |
| 新增最小持久意图 | 原 Execution 中增加最多 32 条 DeliverySubmission，保留完整作者身份、首次 revision、规范化报告、技术请求／替代关系及确定性子 ID；不新增文件、Actor、通用账本或持久步骤状态 |
| 复用 P1a 边界 | Runner 内直接 `PublishCommit → Publish`、`Review`、`DeliverReferences → DeliverRevision`；不用三次外层 CLI／HTTP，也不复制原平台写入／回执实现 |
| 复用原步骤恢复 | 子 ID 由 Assignment、submission ID、固定动作派生。首次实际 revision 由原 publication／Review 请求或 DeliveryVersion 保存；已保存子请求不刷新版本重放；已成功步骤只取准确原回执 |
| 删除正常模型串联 | 新 worker 不再逐项 publish／review／delivery 或搬运 publication_id／review_request_id。角色、公共指南、独立帮助、Scion managed-code／tools／诊断以及模型夹具已同步 |
| 保留旧消费者 | 原三入口保留给旧执行、冻结／自定义角色和原请求恢复；共用同一底层步骤。非代码流程、Lead acceptance／显式 merge／finish 不变 |
| 补齐投影 | 当前／未决 submission 保留在默认 status，完整历史在 `--detail`；Progress 和人类界面识别“正在提交交付”，不误报交付成功 |

P1a 的起始源码修改和工作区既有文档／未跟踪文件均保留。实施期间另有并行的启动卡片 UI 修改，未覆盖或归入 P2。HEAD 仍为 `1cb30c54a5c930ed6ba877e58af9430f545b39fd`；最终内部源码清单及 SHA-256 保存在私有证据目录的 `source-manifest-final.json`。

## 准入、结清与故障

- 只有原 worker 完整身份和新执行格式可接纳；同 ID 改正文、commit、替代关系或首次 revision 均拒绝。静态报告、checks、supersedes、子 ID 冲突及历史数量先检查，原 journal 容量限制继续生效。
- 活动 submission 关闭新的编码／原生工具准入，拒绝交错的新 publish／review／delivery 及技术推进；原 ID 回执读取、控制和合法恢复保留。内部步骤使用包内 capability，不重新启用整个 worker。
- 实际推进前，宿主检查原 worker 回合结束、Session／正式输入恢复屏障及在途平台工具；不在提交工具里同步 Settle 等待自身。每个原步骤仍使用原可取消 I/O 槽；持锁时不等待 Session／网络。工作副本必须干净且与保存 commit 一致。
- TurnFinished 不把已接纳交付判作“无进展”；活动意图的 continue／来源读取恢复不会重新启动 worker。pause／stop 继续取消并 join 原 I/O。
- publication／Review unknown 只沿原 operator 的只读 inspect 恢复，不发第二次写入、不换 ID、不选择 latest。恢复原事实后，尚未发生的下一步重新检查控制、权限和技术请求。
- 明确 not_applied 由原失败回执结束该 submission，并通过原 attention owner 告知 Lead。纠正前置条件后可在原权限／控制下给出新的明确意图；拒绝回执不被覆盖，未知结果不能走此路径。补验可保留 commit，代码返工须新版本并更新同一原 Review。
- 保存前失败不发远端写入；回执保存失败保留原 unknown／blocked 恢复合同。delivery 保存成功、通知失败不删除交付，后台重试原幂等正式通知。未持久成功的内存记录不作为提交重试成功依据。

真实 Hub 验收暴露了 Lead acceptance 与后台只读检查争用原 I/O 槽的通用 conflict。现在在保存任何 acceptance 前明确返回 `execution_operation_in_progress / not_applied`，指明原检查仍在进行；验收夹具只对这一准确拒绝有界等待，保留原 ID／正文／revision。未放宽独立验证或授权规则。

## 格式与兼容

新创建、采用当前 CodePolicy 的执行写 Execution v4。ValidateFormat 检查 submission 原身份、输入、子 ID、子请求与交付关联、冲突及容量；clone／加载／idUsed／完整与紧凑投影均覆盖。提醒保存不会将 v4 降为 v3。原 v1—v3 不推断或补写 submission，新入口明确拒绝，原三入口仍可用；旧程序的版本上限会拒绝 v4。

Definition v3／CodePolicy v2 保持；没有提前启用 P3a 的新语义。旧角色和已恢复 Session 不重写、不强制轮换；没有迁移现有协作或切换日常服务。

## 验证与证据

证据根：`.local/acceptance/collaboration-flow-p2-20261212-01/`，不入库。`verification.json` 保存准确命令、退出结果、节点数和日志 SHA-256。集合有重叠，不将下表节点相加作为独立样本数。

| 验证 | 结果与覆盖 |
| --- | --- |
| `core-focused-race.log` | 52 项顶层测试、234 个含子测试节点通过：原 publication／Review／delivery、准确回执、auto、scope recovery 与 P2 组合 |
| `submission-final-race.log` | 最终 13 项、65 节点通过：正常分步、响应丢失与重启、原 ID 不可变、并发／交错、工具结清、脏工作副本、各保存边界、unknown 只读恢复、pause／stop join、补验／代码返工、auto 下游闭环、通知恢复、v4 提醒兼容 |
| `room-focused-race.log` | 19 项、47 节点通过：认证 CLI／HTTP、旧命令隔离、原 retained dispatcher／公平预算、指引／紧凑投影及新提交 |
| `room-submission-final-02-race.log` | 最终认证提交与独立帮助复核；HTTP／查询不代替后台推进，默认结果不搬运中间记录 |
| `scion-architecture-race.log` | Scion 11 项／80 节点及架构 1 项／5 节点通过 |
| `web-presentation.log` | 原人类进度展示 16 项通过 |
| `model-final-02.log`、`model-final-02/` | 真实 DSH／生产 CLI／认证 HTTP／Runner，平台及 Room worker 事实受控；新角色仅一次 submit_delivery，未另调 publish／review／delivery，提交后结束，再由 dispatcher 完成交付 |
| `hub-final.log`、`hub-01/entry-evidence-*/result.json` | 官方隔离 Core／Hub／Scion，受控作者／独立验证动作；两项 strict 任务，其中一次原 Review 返工，接回 Lead ready→finish submit→accepted→显式 merge→真实结果检查→finish close_completed，最后服务重建不重放 merge／close |

真实模型与真实平台是两份分别声明的证据，不合称单条真实模型加 Hub 全旅程。Hub 组合沿用已核对 hash 的官方 Core v0.1.35、固定 Hub 来源及 Scion CLI；准确 hash／来源见隔离 `provenance.json`。另一模式由受影响共享协议、原自动推进和新 submission→auto 完整组件闭环覆盖；P2 未改变模式特有的合入／验收准入。

首次模型尝试的受控 worker gate 缺失，后台先于测试断言完成；修正后曾取得两次模型工具调用、一次提交的轨迹（`model-02/`）。冻结复验 `model-final/` 又将全 c 的 Assignment 当占位符，探查 Inbox 和私有 Session 文件，已判失败。夹具改用真实随机 ID、原生产 handoff 文本，并将私有 Session 放在 Workspace 外；`model-final-02/` 满足交付协议。最后轨迹实际有 6 次模型工具调用，展开 shell 后为 1 次离线交付帮助、1 次提交前 status、1 次 submit_delivery，另有仓库探索／临时文件整理，均保留在 `model-metrics.json` 和原工具轨迹中；不将额外探索忽略为零成本。首次两次 Hub 尝试在上述只读 I/O 争用处停止，失败证据保留，后续使用全新仓库／任务。较宽的 core／Room 回归分别耗尽 8／10 分钟总预算；没有计为通过。随后采用上述受影响定向集合完成验证，未继续扩展广泛矩阵。

收益只确认正常 worker 的业务写操作从三项串联变为一次意图提交，平台三个原步骤仍各自发生。无同任务／同模型配对成本样本，不宣称 token、耗时或成功率改善；模型适配结果未提供完整 provider usage，不用字节估算 token。

真实平台、受控模型、组件及人类展示分别声明。未执行浏览器、安装包、Linux／多用户或运行中 DSH 崩溃原 Session 恢复验收；没有伪造 settled 证据。隔离后端由原 fixture 停止并记录物理结清、删除临时凭据；现有 Mac／Linux 日常服务未升级、重启或切换。
