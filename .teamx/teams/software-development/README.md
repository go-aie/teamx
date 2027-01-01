# 软件开发：Architect、Developer 与 Reviewer

architect 负责复杂需求的设计，developer 修改代码、测试并提交平台评审，reviewer 独立评审设计及实现。用户决定需求取舍、合并或关闭。职责见 [architect](prompts/architect.md)、[developer](prompts/developer.md)、[reviewer](prompts/reviewer.md)，具体命令按需读取当前工具 skill。

| 需求类型 | 协作流程 |
|---|---|
| 简单需求 | developer 直接开发和验证 → reviewer 独立评审 → developer 修正 → reviewer 复审；无需设计文档或等待 architect |
| 复杂需求 | architect 编写 `design.md` → reviewer 评审设计 → developer 按已评审设计实现 → reviewer 评审实现 |
| 跨阶段或多步骤任务 | `design.md` 列出步骤、依赖、交付物和完成标准；完成当前一步且评审无阻塞后进入下一步，最后核对整体验收 |

局部且方案明确的修改走简单流程；涉及职责、重要接口、数据模型、复杂并发恢复或迁移时先设计。只有执行步骤较多、没有架构变化时，developer 可自行编写简短实施计划并交 reviewer。步骤推进不额外要求用户确认；用户限定阶段或要求暂停时遵从。

所有成员收到 Room 通知，提及只作高亮。architect 仅在用户要求设计、developer 提出设计需求或发现具体架构问题时介入；简单需求保持沉默。developer 交付可取得的版本后，reviewer 自动独立评审。平台对象或评论暂时受阻时，先交接完整版本和 Room 结论，并标明平台流程待完成。工具配置阻塞由负责该动作的成员报告，不重复同伴的请求。

`design.md` 放在项目根目录，按实际复杂度写明目标、范围、当前依据、职责、接口、流程、失败恢复、取舍与验收。成员使用独立 Workspace，通过文档提交的完整原生 ID 和平台评审交接，说明设计目标分支与实现依赖。没有平台条件时，architect 保存文档并在 Room 发布完整版本正文，由 developer 保存；本地路径或摘要不能完成交接。

## 配置与使用

1. 按[团队配置说明](../README.md)配置 DSH 和模型，启动 TeamX，在「新建房间 → 使用预设团队」中选择「软件开发」并创建。服务不自动加载 `.env`。
2. 在「设置 → 平台连接」保存并验证本版本支持的连接。程序路径由服务配置，成员不自行搜索安装或登录。凭据不放进角色或消息。
3. 在需要平台工具的成员「工具设置」中分别选择已验证连接并「应用」。每成员每工具独立绑定，展示实际账号和实例。工具开关不是平台权限沙箱。
4. 在 Workspace 设置选择仓库和连接，并显式应用。每个 membership 独立初始化，clone 连接不自动启用成员工具。保留已有文件，回访不自动同步或切分支。详见 [Workspace 文档](../../../docs/workspace.zh.md)。

用 `"$TEAMX_CLI" tools list` 查看可用工具。将下方的 `ENTRY` 替换为实际工具名。

```sh
"$TEAMX_CLI" tools run ENTRY --help
"$TEAMX_CLI" tools skill ENTRY
```

保留已有修改，不直接发布目标分支、不 force push、不部署、不删除远端分支、不 reset/clean。发布结果未知时先核对远端。

## 已有 Room

新模板只影响新建 Room。已有 Room 保留角色、成员和 Session 快照，不自动替换角色或重放任务。当前动态工具说明适用于已有成员，绑定仍须显式应用。

架构见[平台架构](../../../docs/platform-architecture.zh.md)。
