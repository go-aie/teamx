# TeamX 文档

第一次使用，从[项目介绍与快速开始](../README.md#快速开始)进入。已经启动服务时，可以直接阅读会话和平台指南。

## 安装与使用

| 你要做什么 | 文档 |
| --- | --- |
| 安装服务、登录、配置模型、远程访问、备份和升级 | [安装与运行](installation.zh.md) |
| 清空当前空间前，核对哪些数据会被删除或保留 | [重置此空间](installation.zh.md#重置此空间) |
| 在 Linux 从源码打包、准备 HTTPS／SRT、部署和升级服务器 | [Linux 打包、部署与升级](linux-deployment.zh.md) |
| 使用个人助理、创建房间、查看提及、控制执行 | [会话使用](conversations.zh.md) |
| 理解团队、成员、上下文、工作区和平台连接 | [核心概念](concepts.zh.md) |
| 接入 GitLab，接收待办或开展开发评审 | [GitLab 使用指南](gitlab.zh.md) |
| 接入飞书 / Lark，关注会话和持续跟进 | [飞书使用指南](lark.zh.md) |
| 接收 Scion 新建 Issue 通知，使用仓库与 Review | [Scion 使用指南](scion.zh.md) |
| 连接个人 Gmail、搜索邮件、按标签接收新邮件 | [Gmail 使用指南](gmail.zh.md) |
| 设置通知、查看收件箱、保存长期规则和跟进事务 | [平台通知与跟进](notifications.zh.md) |

## 自定义与配置

| 你要做什么 | 文档 |
| --- | --- |
| 定义团队、角色、模型选择和串并行协作 | [团队配置](../.teamx/teams/README.md) |
| 为成员准备工作目录、Git 或 Scion 仓库 | [Workspace](workspace.zh.md) |
| 调整模型、时区或服务配置 | [安装与运行：后续设置](installation.zh.md#模型与平台的后续设置)、[配置示例](../.teamx/config.example.toml) |
| 配置共享项目收件箱、调整保留、容量和故障恢复 | [Agent 收件箱](inbox.zh.md) |

## 架构与开发

TeamX 管理会话、消息、调度和持久化。成员可以使用内置 DSH，也可以绑定设备上的 Codex 或 Claude Code。理解实现时，建议按 Server → Room → Agent 运行时的顺序阅读，再按需查看平台与工具。

| 主题 | 文档 |
| --- | --- |
| 浏览器与服务职责、存储及生命周期 | [Server 架构](server.zh.md) |
| 成员身份、消息读取、调度与恢复 | [Room 架构](room-architecture.zh.md) |
| 任务派发、执行与代码交付、Agent 指引和工具边界 | [Collaboration 架构与流程](collaboration-architecture.zh.md) |
| 正文、消费、输入 owner、发布根和故障恢复 | [存储架构](storage-architecture.zh.md) |
| DSH、Codex、Claude Code 的输入、恢复与退出 | [Agent 运行时](agent-runtime.zh.md) |
| 模型切换、删除替换与旧安装迁移 | [模型变更与迁移](reference/model-delivery.zh.md) |
| 公共指引、角色指令及每轮上下文 | [Agent Instructions 组装](agent-instructions.zh.md) |
| 如何设计工具、参数、提示词和错误 | [Agent 交互设计](agent-interaction-design.zh.md) |
| 平台连接、工具适配与引用能力 | [平台架构](platform-architecture.zh.md) |
| 添加工具或通知来源、按需选择平台 | [扩展指南](extensions.zh.md)、[构建与组合](../build/README.zh.md) |
| 管理共享应用、验证 OAuth 和图片读取 | [GitLab OAuth](reference/gitlab-oauth.zh.md)、[图片验收](gitlab-image-acceptance.zh.md) |
| 通知采集、跟进协议、动作及接口 | [通知技术参考](reference/notifications.zh.md) |
| 会话创建、阅读状态与默认助理接口 | [会话接口参考](reference/conversations.zh.md) |
| Workspace 准备、恢复与管理接口 | [Workspace 技术参考](reference/workspace.zh.md) |
| 独立 CLI 安装、命令及凭据 | [GitLab 工具](../tools/gitlab/README.zh.md)、[Scion 工具](../tools/scion/README.zh.md) |
| 源码运行与配置排查 | [开发运行参考](../internal/room/README.zh.md) |
| 回归检查、集成与真实服务验收 | [测试说明](testing.zh.md) |
| 构建分发包与发布版本 | [打包指南](../packaging/README.zh.md)、[正式发行指南](../packaging/releasing.zh.md) |

共享电脑的接入、成员开关、观看与接管见 [Agent 电脑与 MCP](agent-mcp.zh.md)，可选运行环境的构建部署见 [AIO 打包说明](../packaging/computer/aio/README.zh.md)。

## 维护文档

用户能做什么、如何配置和排错，写入使用指南。涉及模块职责、持久数据、权限、兼容和恢复的决定，写入架构或技术参考。可重复的验证入口、真实副作用和判定条件写入[测试说明](testing.zh.md)。尚未交付的方向见[后续方向](roadmap.zh.md)。

阶段方案可在本地使用 `docs/*-PLAN.zh.md` 或 `docs/*-ANALYSIS.zh.md`，实施笔记放在 `docs/implementation/`。这些路径由 Git 忽略。正式文档、脚本和打包输入应能在全新检出中独立使用。历史上已提交的原件可用 `git log -- 路径` 定位，再用 `git show 提交号:路径` 读取。
