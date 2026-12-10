# Scion 协作：通用成员与发起流程调整

日期：2026-12-09。对应[协作方案](../SCION-MULTI-AGENT-COLLABORATION-PLAN.zh.md)第 4、10、11 节的交互修订。本次修改实现、方案、用户说明和 Agent 指引；没有升级日常服务。下列本地证据不替代原 C5 快照，也不代表用新通用指引重跑了真实模型／Hub 或安装归档验收。

2026-12-10 补充：仓库验证、角色诊断与 TaskRef／stdin 帮助见[协作仓库验证与命令诊断](collaboration-verification-diagnostics.zh.md)；[只读 launch 查询与部分结果](collaboration-launch-status.zh.md)、[创建前仓库预检](collaboration-repository-preflight.zh.md)及[同来源跨 ID 防重复](collaboration-launch-intent.zh.md)已实施，[隔离组合验收](collaboration-launch-acceptance.zh.md)通过。新 launch 在创建 Room 前检查仓库基线；预检后的变化仍由最终检查拒绝，若已创建 Room 则保留实际部分结果，沿原 ID／输入查询和恢复。

## 默认使用方式（2026-12-09 历史快照）

当前入口已按[侧栏与入口统一](collaboration-sidebar-p3.zh.md)收敛：私信和普通 Room 通过自然语言发起协作及创建／调整 Epic，不再提供下面记录的创建表单入口；协作任务房间保留“协作”观察与控制面板。

在私信或普通 Room 顶部点击「协作开发」，手机从原会话菜单进入。粘贴 Epic／父任务链接并查看范围；也可展开仓库／编号方式，复用现有 Scion 仓库目录查询查找仓库。Workspace 已有准确绑定时带出相应账号和仓库；单个连接直接显示名称，多连接才需要选择。

默认准备一个通用负责人，按就绪任务和名额创建通用 DSH worker，不要求用户准备团队文件或开发者／测试员等职业角色。具体实现、测试、调查、独立评审职责由任务要求决定。模型沿已有运行配置及集中模型选择机制；不会复制来源 Session、凭据或全部工具权限。

协作名称默认取任务根标题；默认最大并行 3、分支范围 `task/*`、操作范围仅发布任务分支。主要界面核对任务范围、最终交付检查任务和同时执行数量。只有唯一终端候选时建议最终任务，多个候选必须明确选择。名称、分支范围、单任务启动及自定义团队放在「更多设置」；选定自定义团队后才展开其负责人／工作角色。

创建后，已受理的 Workspace 准备通过原操作状态有界查询，完成后自动接续。正常准备不要求反复点击重试；响应丢失、失败或超过等待预算仍保留原 ID／参数，核对原创建。关闭弹窗或切换会话不会在迟到完成后强制切回旧视图；原意图仍可继续。

桌面快捷入口与手机菜单复用现有会话工具的显示、固定及键盘行为。待答复入口显示在标题栏下，手机标题和返回／菜单保持原有几何位置。弹窗使用现有 dialog-surface、表单和按钮样式。

## 创建、恢复与权限

通用成员直接使用内置指引和公共配置准备函数，不向团队目录注入一个伪团队。普通团队房间继续从原模板创建；协作 `team_id` 可以为空，Runner 使用明确的 collaboration profile。旧协作的模板配置与创建回执仍可读取，不迁移旧身份。

内置负责人／worker 指引与模型选择在创建时冻结。负责人保留原始人类请求的必要上下文；worker 的具体任务、基线和依赖仍走原 Assignment 交接。每项任务使用新的 AgentID／MembershipID、独立 Workspace 和原 MemberAgent／Backend／DSH Session。结束后结清并归档才释放名额；没有增加 worker 池、DSH 子代理控制器或第二套执行状态机。

任务链接由所选平台的 TaskSource 贡献解析，并限制在当前账号实例。解析后仍经原账号 Call 查询权威任务事实；跨实例、无效链接及相冲突的 TaskRef 在远端查询前拒绝。通用 Room／Web 不解析 Scion 原生命令或持有私有认领句柄。

## 对话式发起

`teamx collaboration plan` 使用当前执行身份和原人类 `source_seq`，读取已有连接／Workspace，或核对指定链接／TaskRef 的任务范围。缺少账号或仓库选择时沿用既有平台选择卡片；只有缺少的任务信息需要补问。

`teamx collaboration launch --id STABLE_ID --input FILE|-` 在明确的人类启动请求下接续创建、Workspace 和默认 ready 派发。请求固定当前来源 Room，不接受跨会话来源或伪造人类消息；服务从原消息取真实作者。默认通用成员，不允许来源 Agent 借此指定任意团队管理其他会话。

准确输入结构和可运行 stdin 示例分别读取 `collaboration plan --help`、`collaboration launch --help`。`--input` 只接受文件路径或 `-`，不接受内联 JSON；TaskRef 的四个字段须来自已选 TaskSource。任务读取成功不证明仓库已有有效分支基线；空库需要明确授权后建立可用基线。失败或结果不确定时保留原 launch ID 和输入，不能换 ID 探测。来源 Agent 使用 `collaboration launch-status --id ORIGINAL_ID` 查询已保存阶段；ID 丢失时按 `--source-seq SEQ` 查关联结果。查询不继续创建、不启动目标 runtime、不访问平台；多个历史结果全部保留且不自动选择。来源 Agent 不使用负责人专用 `overview` 查询发起结果；`status --assignment ID` 只读准确 Assignment。

launch 的子操作使用稳定 ID，沿原创建、Workspace 准备／校验和 control owner 执行，不另建 launch journal。正常准备直接等待原 Workspace owner 的完成信号，最多 45 秒，不让模型自行计时轮询；超过预算或断线仍沿原回执继续。相同请求恢复原 Room／Workspace／派发回执；用户后来保存的暂停／结束意愿不会被重试撤销。`workspace_running` 表示准备中，`dispatch_enabled` 表示派发已启用，`dispatch_paused`／`ended` 保留后来的真实控制状态，均不代表任务完成。

负责人可用只读 `collaboration overview` 查看本协作固定范围、任务快照、Assignment ID 和保存的交付；来源过期明确显示 stale。该入口不返回定向同伴正文、成员运行配置或私有认领句柄。worker 无权调用 overview／plan／launch。CLI、公共 guide、个人助理指引及 usage skill 已同步。

## 验证

- 无团队目录时创建、冻结、准确重试、独立身份、归档保留及新任务新身份；从普通 Room 和私信发起均通过，来源私信保持一个成员和原历史。
- 真实执行凭据经 HTTP／CLI 的 plan／launch 通过；覆盖伪造来源拒绝、一个 Room／Workspace 回执、暂停后重试不恢复派发及负责人／worker 权限隔离。任务链接覆盖所选实例限制及嵌套仓库身份。
- 协作、恢复、原成员和普通会话相关 race 回归通过，Room 228.009 秒；后续对话启动／通用成员／链接／CLI 的定向 race 复验通过（11.163 秒），新增私信路径单独 race 通过。
- 实际 Chromium 单任务／多任务 race 通过（最终轮 Room 91.607 秒）：空团队默认配置、仓库查找、任务链接、原创建／派发回执丢失、两项并行及后置集成、定向补充、原问题答复、暂停／停止结清、11 个执行身份、100 次安静更新、准确依赖／交付、桌面／手机及键盘交互。
- 267 项现有前端回归、架构边界、recipe 测试及 packaging inventory 检查通过；`collaboration_real` 标签仅做编译检查，未计为真实模型验收。

证据位于 `.local/collaboration-generic-race.log`、`.local/collaboration-generic-final-checks.log`、`.local/collaboration-generic-ui-accepted.log` 和 `.local/collaboration-generic-ui-accepted/`；发起弹窗稳定动画后的截图在 `.local/collaboration-generic-ui-stable/`。初轮多任务末尾等待超时及仓库查询夹具缺失、对话启动遗漏 Workspace 前置校验的失败记录仍保留；补齐原准备 owner 和夹具后复验通过，没有放宽准入或消费证明。

可复跑：

```sh
go test -race ./internal/room \
  -run '^TestCollaboration(Conversation|Generic|PreviewLink|CLIRequires)' \
  -count=1 -timeout=3m
TEAMX_COLLABORATION_UI_BROWSER=1 go test -race ./internal/room \
  -run '^TestCollaborationUI(Browser|MultiBrowser)$' -count=1 -timeout=5m
```

这轮没有签名、发布、提交或安装服务，也没有操作正式 Scion 任务。新通用指引的真实模型行为与新归档采用应按实际目标另核，不把历史 C5 结果转记到本次源码快照。
