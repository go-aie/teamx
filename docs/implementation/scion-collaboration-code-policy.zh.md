# P2.2：协作代码绑定与策略接入

日期：2026-12-10。对应[主方案 P2.2](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#113-p2建立安全接入点)。基线 HEAD `beea69f86220c48f830e077bebf64c3076cb3f66` 加工作区；保留已有及同期 P2.1 修改，不把它们计作本项成果。

P2.2 接入策略数据、版本校验和启动前拒绝。没有新增 publish／Review／merge 写入口，没有启用新代码工作流。Scion 目标保护、安全收尾仍分别未通过；完整策略不能启动。P2.3 负责后续正常装配与汇合，P3 才接执行步骤。

## 冻结数据和兼容边界

`collaboration.CodePolicy` version=1 保存三类独立绑定、明确仓库与目标／Epic 分支、任务分支前缀（追加不可变 Assignment ID）、唯一 merge_commit 策略及原人类授权。任务 scope 不推导仓库；Review 显式关联同一代码仓库。允许任务／仓库／评审分别使用不同 provider、instance、scope 与授权引用，允许 Space 本地来源没有平台账号，不产生 Scion submission。三类 AccessRef 必须属于同一 Space；真实授权及版本解析由 P2.3 的原账号 owner 执行，当前不声称已解析来源。

授权冻结原 Source Room／instance、source_seq、human_id，以及创建 Epic、合入 Epic、合入最终目标三项范围；最终合入默认 false，摘要明确仍需放行。后续授权应保存原 owner 回执，不修改 Definition。当前只校验原持久人类消息身份及字段关联，不把这些布尔值当作原生能力、实际批准或可执行授权凭据。

新 Definition version=2 配合 CodePolicy version=1；未知版本、缺策略、错仓库／来源／原消息身份拒绝。新 Definition 必须留空旧 PlatformID／PlatformVersion，账号只在独立绑定内保存：旧构建即使丢弃未知 JSON 字段，也会因缺少其必需的旧账号字段在执行前拒绝。旧 Definition 无 version／code_policy，继续要求原账号，不自动获得 Review 或合入权限。旧 Room config v3 不接收新策略；当前不会创建或持久化新代码 Room。未来发布新的外层 Room 格式由 P2.3 接通，不能把策略塞回旧格式。旧 Runner 明确拒绝任何 CodePolicy，尚未接新执行路径。

## 完整预检和现有入口

固定流程能力按三个独立且准确匹配的绑定检查，再检查任务责任维护／评审交接／原责任恢复、准确准备／发布／包含性、版本化 Review 和原请求恢复、保留源历史的 merge_commit 与真实结果观察、目标保护、安全收尾，以及后端受管步骤是否全部接通。不是任意能力组合引擎；这些证明来自未来正常应用装配，不接受 Agent／HTTP JSON 提交能力布尔值。

`CodePolicy.Preflight` 同时返回全部缺项和摘要。摘要包含来源、目标／Epic／任务分支范围、合并策略、强制 Review、独立核验、三项授权、最终目标是否仍需授权及不含部署。缺少创建 Epic 授权也阻止启动；缺最终合入授权表示等待最终放行，不等于来源缺能力。

原 source Agent 的 `collaboration plan/launch --input` 支持可选 code_policy；原人类 preview/create 入口采用同一预检。普通不带策略的请求保留现有语义。CLI help 同步说明预检和关闭边界，未新增 UI 选择器或新的日常产品模式。

当前所有新策略来源／受管动作尚未装配，预检保守返回未解析及未实现项，同时分别返回 `target_protection_unsupported` 和 `safe_task_completion_unsupported`，不会只报告第一项。launch 在创建 Room、Workspace、成员、认领或远端分支写入前拒绝。HTTP 返回 409、`code_policy_unsupported`、`outcome=not_applied` 和完整 `code_preflight`；这是已知写前拒绝，不进入未知写恢复。不存在回退旧流程、静默换账号或部分流程启动。

## 验证与范围

覆盖三种来源不同且无需 Scion 凭据、绑定准确匹配、各能力独立缺失、两项收口缺失同时报告、授权身份伪造、策略／Definition 版本拒绝、旧 JSON 保真、新格式不能按旧规则执行、旧 Runner 拒绝，以及 Room 启动拒绝无资源／创建回执、HTTP 结构化结果和真实本地 CLI plan／launch 路由。

验证结果：

- `go test ./internal/app/collaboration/... ./internal/architecture -count=1 -timeout=3m`：通过。
- `go test -race ./internal/app/collaboration/... ./internal/architecture -count=1 -timeout=3m`：最终策略版本通过。
- `go test ./internal/room -run 'TestCodePolicy|TestCollaboration.*(Plan|Launch|Create|Config|Unsupported)' -count=1 -timeout=3m`：通过。
- `go test -race ./internal/room -run 'TestCodePolicy|TestCollaborationConversation|TestCollaborationCLIHelp' -count=1 -timeout=3m`：通过；补齐 CLI 错误保留完整 code_preflight 后重验通过（14.567s）。
- `git diff --check`：通过。

Room 首次 race 构建因本机磁盘空间不足（`no space left on device`）失败，未产生测试结果；原临时构建释放后重跑通过。没有删除其他工作区或会话的文件。这里的 CLI 使用受控组件与本地 HTTP 服务，不是实际 Hub／DSH／浏览器、真实 Git 操作、归档或部署验收。没有重跑 Scion 原生缺口探针，没有操作现场 Epic／仓库策略。Mac 和 Linux 日常服务均未采用本次代码，未提交或部署。
