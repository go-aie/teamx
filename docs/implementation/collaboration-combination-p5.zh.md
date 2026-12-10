# 协作执行闭环 P5：组合验收

日期：2026-12-10。对应[主方案](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)第 13、14 节。状态：已实施，在本机 darwin/arm64 代表性范围通过分层验收；证据与边界见下。

## 验收实现

复用 `TestCollaborationEpicRealCoding`，新增 `TEAMX_SCION_TEST_EPIC_LEAD=1` 组合。它使用产品通用 Lead／worker 指引，自动 ready 派发两个并行开发任务和一个依赖二者的集成任务，保留原 worker 问题、浏览器人类答复、定向输入隔离、暂停／服务重建、准确依赖及 main 不变断言。

Lead 起初暂停；重启后操作员通过原工具绑定入口为准确 Lead 配置所选 Scion 工具并继续。随后由实际 Lead 模型在自己的 Workspace 克隆交付、核对准确 commit、独立运行 unittest、保存正式 acceptance 并通过原 finish 完成任务。测试程序另外独立克隆／运行测试作为复核，不将该结果提供给 Lead，也不代写这一路径的技术结论或完成请求。测试检查正式结论的完整 reviewer、交付依据及独立检查来源。

实际 Chromium 同时核对列表／拓扑、三任务两条依赖、键盘详情返回与焦点、桌面／390px 手机及最终 3/3 交付。最后只发布一次带准确集成版本的最终摘要。100 次 checkpoint 降噪、异常图／256 项容量、400px／展开与草稿保持由受控后端浏览器组合覆盖，不能将这些受控样本计为真实平台执行。

新增只读 `TestCollaborationP5LeadEvidenceExisting`，沿保留的原生 DSH 压缩 Session 检查真实 Lead 的 unittest 工具结果、三个准确交付版本和结论所有者；读取已有报告，不启动模型或访问 Hub。审计仅新增独立结果文件，不改写原 Room、报告或交付。

## 可复跑入口

真实写入沿 C5 原有总开关和准确隔离目标，必须使用全新的绝对证据目录。失败先检查原回执与原生责任，不能复用目录或重放未知写入。

```sh
TEAMX_SCION_TEST_EPIC_CODING=1 \
TEAMX_SCION_TEST_EPIC_LEAD=1 \
TEAMX_SCION_CONFIG=/absolute/config.toml \
TEAMX_SCION_BIN=/absolute/scn \
TEAMX_SCION_ORIGIN=https://your-hub \
TEAMX_SCION_REPO=owner/demo \
TEAMX_SCION_SUBJECT=expected-subject \
TEAMX_SCION_TEST_CREDENTIALS=/absolute/isolated/credentials.json \
TEAMX_DSH_OUTPUT=/absolute/new-private-output \
NODE_PATH="$PWD/packaging/verifier/node_modules" \
go test -tags=collaboration_real ./internal/room \
  -run '^TestCollaborationEpicRealCoding$' -count=1 -v -timeout=22m

TEAMX_COLLABORATION_EVIDENCE_DIR=/absolute/existing-private-output \
go test -tags=collaboration_real ./internal/room \
  -run '^TestCollaborationP5LeadEvidenceExisting$' -count=1 -v
```

真实私信发起、真实 Lead 纠错及受控后端浏览器分别沿 [P3](collaboration-sidebar-p3.zh.md)、[P3.1](collaboration-acceptance-diagnostics-p31.zh.md)、[P4](collaboration-topology-p4.zh.md)的既有 opt-in 入口复验。真实 Scion 组合与 claim-loss 故障场景保持独立，不能同时开启。

## 分层结果

本轮私有证据位于 `.local/collaboration-p5-20261210/`，不提交日志、凭据、Session、截图或原生对象标识。

| 证据层 | 本轮结果 |
| --- | --- |
| 应用／平台／架构 | 协作应用、Scion 适配与贡献、架构 race 回归通过 |
| 前端 | 七组 Node 测试共 284 项通过 |
| 私信真实模型 | 正常发起与失败接续各三次，共六次通过；任务源为受控 Scion，不计真实 Hub |
| core／Scion 资源 | 原 recipe 默认／所选资源、实际编译 embed／HTTP 与资源闭包通过；packaging inventory 通过 |
| Room／原 owner | 协作、Workspace、准备与 scoped help／usage 定向 integration＋race 通过，508.28 秒 |
| 旧快照 | 新增缺少 acceptance／版本历史字段的旧待验收／历史完成快照专项 race 通过；保留原未验项、历史完成依据和只读无迁移 |
| 真实 Lead 受控平台 | 五场景全部通过，207.13 秒；已有 Session 漏验收纠错、正常完成、有效结论复用、旧结论失效、未知原生写入 |
| 私信浏览器 | 正常库和空库恢复均通过，53.64 秒；丢失响应沿原创建 ID／正文接续 |
| e2e 编译 | 原整包编译通过；不计真实平台证据 |
| Chromium | 单任务／P3 侧栏／P4 图与容量在 ui-check 通过；多任务最终独立复跑 ui-multi-final2.log 通过（64.16 秒），含四类异常投影、100 次降噪、真实点击／键盘与恢复 |
| 真实 Scion 最终组合 | `.local/collaboration-p5-real-07/report.json` 整轮通过，329.76 秒；三项 Lead 独立核验／acceptance／finish、原生关闭、LocalSettled、自动依赖解锁、唯一最终摘要、实际桌面／手机／拓扑全部通过，main 不变，隔离对象已清理 |
| 模型工具审计 | `lead-audit-final.log` 通过；原生 Session 中实际三次 unittest 结果（前两次合法合在同一工具调用中）、三个准确交付及 Lead 完整 reviewer／digest 关联一致；不以工具调用次数代替实际测试次数 |
| 归档 | `.local/collaboration-p5-delivery/summary.json` 三项通过：无平台 core、Scion standard、Scion core；原打包器 full smoke、资源／依赖闭包、原生平台边界及 core 受管安装拒绝均通过 |

最终真实平台结果来自第七轮；前三项叶任务按 completed 收尾，容器 Epic 按原探针清理为 not-planned，任务分支保留为证据。桌面完成页、390px 手机、真实任务拓扑以及受控 400px／展开／异常图／容量图已人工查看。

## 本轮发现与记录

首轮真实探针混用旧团队模板与通用协作角色，第二轮派发 helper 又固定了旧 worker preset；均在执行前被拒绝，原隔离对象已结清。第三轮探针使用不存在的成员恢复动作，被原接口拒绝并正常清理。它们是验收接线错误，不计产品路径通过。后续使用原通用角色、准确 preset 和成员 enable。

受控浏览器异常投影样本曾因面板重开／页面重载与在途拦截请求交错而失败。最终每个异常快照使用独立 Chromium 页面，等待准确房间与任务入口，验证成功抑制后等待路由完成再关闭，避免取消仍在处理的 route。后续暴露夹具读取 Execution.Revision 后维护更新的正常竞争；只对明确 execution_revision_conflict／not_applied 有界重新读状态，未知结果仍立即失败。手机重载后会话列表已在前台，原夹具误点被遮挡的返回按钮；现在等待加载完成并按原 rail.inert 判断是否需要返回。未改产品刷新、版本或布局合同，全部失败日志保留。单任务创建重试与对话框异步关闭交错时，按实际关闭结果处理。

第四轮真实组合有一个 worker 重启后的回合只宣布继续而未交付，原状态准确进入 needs_attention。操作员通过原定向消息 owner 保存一次范围不变的续办输入，未改模型输出、Workspace、claim、交付或验收。该轮结果与这次人工介入分别记录，不称为全程无人干预。最终第七轮没有额外的 needs_attention 续办输入，仅保留原计划的人工答复、暂停／恢复与负责人工具配置。探针随后将此步骤实现为最多一次、保存原回执的操作员恢复输入，不能解除暂停或绕过 delivery_ready 准入。

第四轮三项业务均由 Lead 完成，但测试程序直接发布最终消息时撞上原输入提交屏障，整轮继续记失败。最终消息改沿原 callRoomWrite，在有界时间内只重试同一消息 ID／正文的 ErrBusy；不重试业务未知写入，不改公共输入 owner。第五轮在集成启动时因 status 的瞬时 busy 提前退出；随后原恢复／Stop 入口专项清理通过，cleanup.json 确认原责任全部结清。status 改为有界只读重试，不把瞬时读取忙碌当作可替换原写入意图。

本轮补充 scoped help 与默认 Lead 的最新状态提交指引：真实模型思考期间维护可能推进 revision，核验结束后应在同一次 shell／工具调用中读取 status、确认交付 ID／digest 仍匹配，再提交已准备的结论，避免反复粘贴前一次输出的 revision。第六轮保留了连续过期请求及随后来源事实受阻的原回执，未记为通过；操作员 reconcile 仍保留暂停，不降低安全门禁。更新指引的定向 race、core／Scion 资源候选与 inventory 复验通过。

没有新增 Web 资源、打包入口、依赖或 manifest 格式，因此按方案不重复全量发行矩阵。默认指引随新建协作冻结，已有 Session 通过当前 scoped help 获取最新方法，不静默改写旧房间。资源候选不是日常服务升级证明。

没有升级、重启或替换 Mac／Linux 日常服务，没有操作现场房间、正式任务、目标分支合入或部署。该本机验收不开放 Linux／多用户仓库执行组合。

## 归档与源码依据

归档使用原入口：

```sh
python3 build/delivery_matrix.py --output .local/collaboration-p5-delivery \
  --collaboration --archives-only --cache .packaging/cache
```

首轮 none-core 已通过原打包器 full smoke，但附加符号探针将 C3b.2b 两个既有通用选择桥接函数误认为原生 GitLab 逻辑。检查实际实现后，只精确列明 `gitlabMemberSelectionApplication`／`platformMemberFromGitLabSelection`：它们读取通用冻结选择并委托所选 `NotificationGroup.SelectionPatch`／validator；没有引入原生 provider 包。其他 GitLab 名称、原生包归属／依赖图及实际 core 能力拒绝继续检查。验收器源码摘要也加入原 verifier_inputs。沿原 `--resume` 接续后，三项归档均通过，保留首轮失败与接续前 summary。

汇总索引为 `.local/collaboration-p5-20261210/evidence-index.json`，关联真实报告、原生 Session 审计、三个归档的 SHA-256 和各层日志摘要。真实模型与归档冻结快照中的 P5 指引、Web 和资源清单逐字一致；归档冻结前并行工作另改了 `internal/app/collaboration/codeapi/review.go` 与 `internal/app/collaboration/taskapi/authority.go`，差异见 source-comparison.json。本轮保留这些变动，但不将归档 smoke 解释为它们已通过同一次真实模型验收，也不声称两个快照的全部生产文件完全相同。
