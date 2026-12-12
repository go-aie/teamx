# 协作启动的单一入口

正常启动使用 `collaboration launch`。用户通过自然语言明确发起协作；Go 解析任务、确定连接、补齐默认值并核验启动条件，Agent 根据回执补问或回复。`plan` 保留为可选的只读预览和诊断入口，不是启动前置步骤。

新协作现已默认展示启动确认卡片，即使参数齐全也先由原用户选择或确认，再启动执行。仅原用户明确要求“按默认设置直接开始”等即时启动时传 `start_immediately=true`；普通“发起新的协作”、完整参数或账号选择均不代表跳过确认。`confirm_start=true` 仍强制确认，歧义的最终任务仍由卡片选择。已有启动重试与恢复不追加确认。具体实现与验证见[默认启动确认](collaboration-startup-default-confirmation.zh.md)。

## 输入与职责

```sh
teamx collaboration launch --id ORIGINAL_LAUNCH_ID --input - <<'JSON'
{"source_seq":1,"task_url":"https://scion.example/owner/repository/issues/1","integration_id":"2","max_parallel_workers":3,"message":"请确认下方协作设置，然后开始协作。"}
JSON
```

- `message` 是与启动卡片一起展示的简短 Markdown 引导，不另发聊天消息；同 ID 重试保持原文，人工确认不能改写。
- `source_seq` 来自原始人类启动请求，来源 Room、作者和当前成员由宿主绑定。
- `task_url` 由平台贡献的解析器解析；保留已有完整 `root` TaskRef 输入。两者同时提供必须一致。
- `integration_id` 是用户指定的原任务范围内的原生编号字符串，Go 构造并核验完整引用。缺省时只采用任务依赖图中唯一的最终任务，有歧义则使用原启动卡片。
- 正常请求无须连接 ID、版本或内部 `code_policy`。已有唯一匹配连接可直接复用；同一仓库的既有 Workspace 绑定也可确定连接。其他情况使用现有账号卡片，不默认挑选多个账号之一。
- 卡片结果沿用原来的通知与 Inbox 流程，不授予额外工具权限。账号选择完成后继续原启动；启动卡片的人工确认由原卡片提交处理。
- Scion 默认仍为代码开发、强制 Review 和 Epic 集成；最终目标分支的合入保留后续人工授权，不包含部署。显式 `task_branch`、`non_code` 的语义不变。

## 回执与交互

| 结果 | 源会话行为 |
| --- | --- |
| `needs_input` | 仅补充 `missing_fields` 对应的信息；已有账号卡片直接在源会话完成 |
| `awaiting_confirmation` | 默认的新启动结果；引导和卡片已展示，直接结束源回合，不再 send、另发回复或轮询 |
| `dispatch_enabled` | 立即发送简短启动确认及原样的 `room_link`，结束本轮 |
| `not_applied` 且全部效果为 `not_started` | 报告具体阻塞，停止重复检查；条件修复后才继续原操作 |
| 准备未完成、部分失败或结果未知 | 如实报告原房间与阶段，保留原 ID、输入和恢复引用 |
| 原卡片取消、暂停、结束或删除 | 保留原控制结果，不通过改 ID 或补参数绕过 |

worker 是否开工和后续任务进度由协作 Room 的 Lead 跟进。源 Agent 不在成功后 `sleep`、轮询或查询原生 workbench 等待 worker；用户后来明确追问时，才按现有权限查询。

CLI 对启动卡片返回紧凑回执，包含状态和卡片引用，不返回卡片的任务长正文与完整策略。浏览器仍读取现有完整卡片数据。采用按用途组织的 Go 输出，不做任意字符截断，也不要求 Agent 用 Python、`head` 等加工结果。

## 一致性与恢复

复用原 create、Workspace、Epic、Lead、dispatch 和账号选择 owner，不新增执行状态机。任务链接和简短集成编号在进入这些 owner 前归一化；已有启动的账号、集成任务从原记录恢复，不随新增连接或默认值变化改选。账号选择以原启动 ID 生成稳定的现有选择 ID，可通过原 `launch-status --id` 只读恢复。任务身份、成员、账号版本、能力和写入前检查继续生效；未知写入不得重放。

CLI 帮助、通用 Agent guide、usage/platform Skill 和平台 Skill 同步描述上述入口。内部预检逻辑仍保留，源 Agent 无须组织 plan → launch 的工程流程。

## 验证边界

验证包含认证 CLI/HTTP、链接与范围一致性、自动补齐、歧义卡片、卡片取消与防绕过、重复调用、已存启动恢复、长正文下的紧凑回执以及仓库阻塞。真实模型验收使用真实 DSH、执行凭据、生产 CLI 与持久记录，平台事实来自隔离的合成 Scion 子进程和 HTTP；不产生真实 Hub 业务写入。

真实模型验收：`deepseek-v4.1-flash-1017`，成功启动 3/3、空仓库阻塞 3/3；六次均只有一次 launch，没有 plan 或启动后状态轮询。成功案例发送原房间链接，阻塞案例报告 repository_empty 并停止，不初始化仓库。证据位于 `.local/acceptance/collaboration-launch-entry-20261211-05/{ok,empty}-*/report.json` 和同目录的 `result.json`。

本地协作定向 race、应用协作测试、架构与工具测试及全仓库编译检查均通过；编译日志为 `.local/acceptance/collaboration-launch-entry-compile-20261211.log`。该记录不代表真实 Hub 写入、真实平台端到端协作或 Linux 部署验收。

本次不升级 macOS 或 Linux 日常服务。
