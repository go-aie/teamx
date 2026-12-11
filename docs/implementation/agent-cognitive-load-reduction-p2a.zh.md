# Agent 认知负担收敛 P2a：单项局部指引

日期：2026-12-11。对应[主方案第 5 节及 P2a](../AGENT-COGNITIVE-LOAD-REDUCTION-PLAN.zh.md#5-局部操作指引只覆盖已有事实足够的分支)。P2a 实施完成，组件及分支定向模型验证见下文；不代表 P4 原生联合验收或稳定收益。本子项仅实施局部指引；P2b 的 original 省略、P3 指导去重及 P4 联合验收保持独立。

## 1. 代码基线与合同

基线 HEAD `86584b959b5ea6b0ff65290f3f7bfe4cd60c2a1f`。保留工作区已有 P1 诊断及协作恢复修改；共享工作区另有 Scion authority 修改，不属于本子项。P0 的固定基线、历史失败与 P1 记录继续保留。

`ExecutionView` 新增可选、非持久 `guidance`，仅有 `owner`、可选 `operation_id` 和短 `hint`。Room 在原 caller／Assignment 访问校验后，将原执行快照与本地控制记录用于返回投影。单项 status 与已有执行的直接相关操作成功返回使用同一投影；原错误仍走 P1 diagnostic，不重复生成错误对象。人类离线 status 继续可读保存回执；start 不要求新增指引。

- 原 pending／unknown、缺确认回执的 publication／Review／merge、pending authority transition／completion 指向原 operation 和 operator 只读恢复。停止中的未决操作使用原 stop 路径，不转普通 continue／reconcile 来重开 worker。
- 暂停、停止、结束和已结束作者尝试阻止继续工作提示；不再建议向 worker 发新通知。submitted 只说明作者尝试结束，不等同业务完成。原 finish 回执已 done 时明确使用本次已返回的回执，不新建 finish；已结束并物理结清时 owner=none，不凭空产生新责任。单项 completed 不宣称整个协作已完成；未物理结清时明确保留原责任。
- 当前有效且允许完成的技术验收指向 Lead 的原 finish 入口。代码作者 ready_for_review 不获得 merge-result 完成指引。已确认 native completion 与 finish／结清分开；原 prewrite-failed finish 保留 Lead 修正方向，尚在 finalizing 的原操作不产生替代 finish。
- 已确认结果及后续阻塞均保留原回执 state／证据，不根据 timeout、Error 或 Failure.reason 重算 outcome；Error 文本单独存在也不证明当前受阻。一个短提示不会裁剪其他未决操作。
- 本地控制记录不可读时省略 guidance，保留原 status 回执；无 guidance 不证明可写。普通运行、单纯交付等未覆盖分支可无 guidance。

不修改持久 Execution、Runner 准入／写入／重试、ProjectProgress、角色快照或 Session 指纹。没有远端读取、工具准备、全量 ProgressInput、peer 私有材料读取或新的自动推进。CLI 不从环境变量计算角色或指引；原紧凑视图因嵌入 ExecutionView 保留服务 guidance，`--detail`、HTTP 和 operator 同样保留。status 离线帮助解释字段和适用边界，不增加固定 status／help 前置。

## 2. 验证与证据

私有证据目录：`.local/acceptance/agent-cognitive-load-p2a-20261211-01/`。最终结果及源码／日志摘要同步保留在该目录。

| 验证 | 结果 | 日志 |
| --- | --- | --- |
| 新增局部指引定向组件／认证 HTTP／生产 CLI | 通过，33.134s | `room-targeted.log` |
| Room integration race：原权限、P1 诊断、输入隔离、紧凑／detail、历史及归档恢复、离线帮助 | 通过，158.710s | `room-race.log` |
| owner race：技术验收、prewrite finish、代码作者／结果证据、unknown completion／Review、已确认写入和原 stop 恢复 | 定向集通过，63.981s | `owner-race-focused.log` |
| 最终 P2a Room integration race：新增的全部指引测试，含终态收紧、Error 文本不推导阻塞、author 结论不触发 result finish | 通过，25.915s | `room-guidance-race-05.log` |
| 真实 DSH＋受控任务后端：accepted／ended | 单场景分别通过，37.95s／29.66s；整个 model-03 批次仍失败 | `model-03.log` |
| 真实 DSH＋受控任务后端：收紧后的 unknown | 定向测试完整通过，51.952s | `model-04.log` |

共享工作区在本轮持续增加独立的恢复／Progress／UI 修改；较早的 owner 回归对应当时源码，不冒领后续共享修改的验收。最终 P2a 源码和最终 Room 定向 race 单列，完整共享恢复变更仍由其原交付核验。开发者修正夹具与指引，没有人类介入这些模拟业务任务。

保留失败与修正：

1. 首次编译因新函数与已有角色文本常量同名、测试未使用变量而失败，修正后重跑；该次未运行测试，说明在 `build-initial.log`。
2. 较大的 owner race 批次达到 300s 总时限，刚进入 `TestCodeStopReconcilesOriginalAuthority/maintain/held` 时超时，不能称为整个批次通过。保留 `owner-race.log`，另跑与本子项直接相关的验收／finish／代码结果／completion／Review／stop 原 ID 恢复定向集，`owner-race-focused.log` 通过，63.981s。
3. `model-01` 在 DSH 启动前因把保留的执行凭据变量放入 ToolEnv 而失败，尚未运行模型；unknown 夹具另有未结清清理错误。改用原 ExecutionToken 绑定并补测试 owner 的只读清理，不修改产品权限或恢复路径。
4. `model-02` 的 accepted-finish 通过。ended-attempt 中模型收到旧的 ended 提示后仍提交新 ID finish，被原 owner 409 拒绝，再恢复原 ID/body 的历史回执；后一次是合法回执恢复，不计为新 native 写入，但不能掩盖前一次无效请求。依据此失败收紧产品提示，明确原 done 回执已在返回中、不要再提交 finish，已结清时不再指定新行动责任。unknown-native 的模型行为为 1 次 status、0 次 finish，保留原未决 ID；测试清理由于混用 agent ServiceEpoch 和 human ServiceEpoch 而 403，整个批次失败。已修正测试清理身份并使报告在清理后生成；原产品身份门禁保持不变。
5. `model-03` 的 accepted-finish、ended-attempt 通过；后者 2 次 status、0 次 finish／worker 通知。unknown-native 再次尝试新 ID finish，被原 native_write_unknown 409 拒绝，未产生 native 写入；不能用上一次模型成功代替这次失败。局部提示进一步明确“不要调用 finish、不要发起新写入或替换 ID，直接报告阻塞”，只定向复验该分支，不修改模型角色文本或权限。
6. `model-03` 测试清理另触发共享恢复改动中的 panic：`collaborationWorkerPause` 在 service 尚未构造时捕获 nil `svc`，随后 `pause()` 访问该指针。日志保留在 `model-03.log`；这不是本子项引入的指引逻辑，也未计为 P2a 修复。共享源码随后已将 service 获取改为回调，该修正由原变更单独交付／核验。P2a 夹具清理使用已保留原 Runner 的 `Recover` 只读接口，在模型与工具关闭后观察原 intent，不将清理当作 operator Control 链路验收。
7. `model-04` 只复验收紧后的 unknown-native 分支，完整测试通过，51.952s（模型子场景 26.88s）：1 次 status、0 次 finish／新写入；原只读清理成功。没有将失败样本删除或重复整套模型旅程直到取得一次整批成功。

实际模型为 `deepseek-v4.1-flash-1017`，DSH 使用本机配置固定的 runtime。已通过的分支来自不同源码时点的定向复验；收紧 unknown 提示不改变 `model-03` 已验证的 accepted／ended 分支。每个分支只有一个采用样本，不称为整个组合稳定通过：

| 采用样本 | 模型工具调用（按 ID 去重） | 成功 HTTP status | HTTP finish | 结果 |
| --- | ---: | ---: | ---: | --- |
| `model-03/accepted-finish` | 9 | 1 | 1 | 复用已有验收，完成并物理结清；本地命令与文件纠错另计 |
| `model-03/ended-attempt` | 5 | 2 | 0 | 使用已 done 回执，不新增 finish 或通知 worker；保留额外 detail 补读 |
| `model-04/unknown-native` | 2 | 1 | 0 | 报告原阻塞，保留原 ID/body/revision，不发起新写入 |

真实模型入口为 `TestCollaborationGuidanceRealDSH`，使用明确模型配置、全新输出目录及 `e2e` 标签。任务后端与 Room 成员模型活动受控；实际 DSH／模型通过生产 CLI、认证 HTTP 和原 Runner 读取 guidance。场景为已有有效验收后完成、已结束尝试、原 native finish 响应丢失；保留请求、响应、工具结果、Session 与失败。它不代表真实 Scion Hub、实际 Room Lead MemberAgent 或完整 P4 联合旅程。

样本中的成本问题没有隐去：`model-03/accepted-finish` 除成功的 1 次 HTTP status＋1 次 finish 外，还有本地 status 参数错误、临时文件定位错误及 help／文件纠正；9 个模型工具调用不能只按 2 次 HTTP 请求报告。ended-attempt 的 5 个模型工具调用含额外 help 探索和一次没有新业务事实的 detail 补读；不把它解释为调用成本改善。每个工具的原始参数、输出和展开的 CLI 命令均在 result／原生 Session 中，不由字节数推算 token 或费用。

## 3. 交付边界

本子项未提交、未升级 Mac／Linux 日常服务。真实平台原生闭环、浏览器及部署组合、三次重复样本、与固定 P0 的成本对照仍属 P4；不把本地组件或单次定向模型行为称为成本改善或统计稳定性证明。
