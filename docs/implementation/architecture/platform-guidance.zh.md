# 平台指引贡献与有效资源读取

日期：2026-11-30。对应 [P2r.1a](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md#911-推荐实施单元依赖与出口)。实施基准为 HEAD `3644910` 加既有工作树；原有文档及测试拆分改动保留。本记录只描述 Skill、主题、工作流和帮助贡献。后续 P2r.1b 已实施，见[能力摘要与接入选择](platform-capabilities.zh.md)；1c、Provider 运行依赖隔离、Gordis 和产品资源裁剪仍待实施。

## 贡献与读取

公开叶子包 `guidance` 提供 `ToolText`、`Tool`、`Platform.Setup`。`platform.Tool.Guidance` 和 `notification.Provider.Guidance` 经原 Compose 进入同一 Catalog，内置工厂也使用此路径。当前只增加实际消费者所需字段，名称、摘要、接入按钮等留 P2r.1b。

Compose 校验合法主题、支持的任务／动作帮助键、能力归属、非空正文和唯一占位符。通知来源不能凭指引声明获得连接、选择或工具设置能力。Catalog 克隆贡献中的 map 和 Restricted 指针，读取快照不能改变注册内容。主题 map 只表达构造后的唯一键；没有多份资源合并入口，不声称可追溯已被调用者覆盖的声明。重复工具／Provider 继续由原命名空间拒绝。

| 旧调用／旁路 | 新读取与传递值 | 保留的 owner |
| --- | --- | --- |
| 通用工具包全集 embed、GitLab 固定主题枚举 | 各平台 `guidance/*.md` 编译期 embed；`Catalog.ReadToolSkill(name, exactEntry, topic, restricted)` 选择完整变体，仅替换 `{{ENTRY}}` | 原成员、精确绑定、账号身份核验；指引不要求可用凭据／Workspace |
| HTTP 中 sharedGitLabSkill／sharedScionSkill 快捷返回 | Default／Restricted 由对应工具声明，HTTP 所有主题走同一读取；GitLab 受限完整及发送主题均包含限制和完整托管发送流程 | 部署准入、原命令与执行限制不变 |
| 发现视图内的 GitLab／飞书 Workflow 分支 | 从所选 ToolType 声明取得 Workflow、排序的 skill_topics；只有主题时推荐准确主题命令 | 原账号、配置授权和权限观察投影 |
| 固定 platforms 全集正文 | 共享边界／任务／恢复各一次，再按稳定 Catalog 顺序加入所选 Provider 的同任务正文；完整读取包含全部任务 | 原 manager 锁及本地部署策略；无账号也可读取 |
| 通用动作 help 内的原生 locator、图文示例，以及先生成 GitLab 再改成飞书 | 通用语法与恢复一份，原生补充来自 ToolText.ActionHelp；根帮助聚合选择，内置精确入口沿已有上下文携带 toolType，只取所属贡献 | 原 help 准入、Calls 与结清；不解析执行凭据或探测远端权限 |
| 设置 help 的重复平台流程 | 公共 help 保留命令合同并指向任务正文；平台默认、登录、授权、范围与原生字段流程在对应正文 | 原 CLI 参数、DTO、reason／next_action 与操作协议 |

平台设置在“编入但部署禁用”时返回原策略的简短原因，不返回继续登录流程；当前实际门槛是 GitLab application source 的 Disabled 状态。此投影不扫描凭据、不访问远端，也不新建 enabled／权限缓存。

共享工具包现在只 embed 公共 platforms 与 usage。GitLab 完整 Skill 组合公共概览及同一份 managed-send 正文，发送主题直接返回完整发送流程；没有保留另一套发送规则副本。Scion 和飞书维持各自原生工作流。Skill 和平台资源的组合／入口替换超过既有 64 KiB 上限时明确失败，不返回半份工作流。旧 Skill 路径仅作为从贡献推导的发现标识，不用于读取或全集兜底。

2026-12-01 精简了这份共用发送流程，合并重复的账号、目标复用、回执和 unknown 说明；完整 Skill／独立主题均保留授权、图片完整提交、重试上限及恢复规则，无须先读索引或强制再读另一份。完整 Skill 同时补回迁移时遗漏的原生 WorkItem／Issue 读取、分页和原生 ID 说明。相对 `e7953bc`，使用同一 `exact_entry` 替换时，完整 Skill 从 19,196 降为 17,050 字符，发送主题从 8,658 降为 6,683 字符；以上为正文字符量，受控模型结果见[能力记录](platform-capabilities.zh.md#受控真实模型对照)。

外部作者示例见 [extensions 指南](../../extensions.zh.md)及 [独立工具 module](../../../testdata/external-tool/README.md)。样例通过公开声明贡献 Skill、任意合法主题与 Workflow，沿正常成员 CLI 发现、精确读取、执行和取消／关闭；未导入 internal。

## 验证

本单元使用隔离文件、loopback 服务和确定性离线 ACP fixture，不访问真实平台、不调用真实模型、不产生远端业务写入。已验证：

- 公开 Tool／通知声明、Compose、Catalog、内置适配与共享资源组件：主题缺失／非法／空正文／占位符／冲突、快照隔离、替换及组合超限、平台任务与能力一致。
- Room 定向组件／integration：默认、空选择和不选飞书的实际 Skill／主题及离线根动作 help；无连接可读、部署禁用不建议授权、准确账号替换、无凭据／Workspace 可读、旧成员／未绑定／别名拒绝、未知主题、未选资源不回补、读取不改绑定、只有主题时的发现命令、受限 GitLab 及精确飞书 help。
- 受影响资源读取和内置 help 的 race；静态装配与生产 import 边界。
- `go test -tags=integration ./boot -run '^TestExternalModuleLocalToolThroughPublicStartup$' -count=1 -timeout=150s`：独立 module 构建、真实隔离启动、Skill／主题／Workflow 读取、未知主题和未选内置资源拒绝、字节与退出码、取消及服务结清通过。
- `go test -tags=real ./internal/room -run '^$' -timeout=60s` 仅检查真实验收配置编译，不代表执行真实 DSH 或平台验收。

定向测试命令：

```sh
go test ./extension ./internal/app/platforms ./internal/app/extensions \
  ./builtin/platforms/... ./internal/platform/tool ./internal/app/builtinplatforms/... \
  ./internal/architecture ./boot -count=1 -timeout=120s

go test -tags=integration ./internal/room \
  -run 'Test.*(Skill|Guidance|ScopedHelp|RootHelp|ToolDiscovery|GitlabToolEntry)|TestLarkActionAgentContract|TestPlatformEntryUsesSelectedRuntime|TestExplicitToolBinding' \
  -count=1 -timeout=120s

go test -race -tags=integration ./internal/room \
  -run 'TestSelectedGuidance|TestRestrictedToolGuidance|TestToolSkillTopic|TestPlatformEntryUsesSelectedRuntime|TestTopicOnlyGuidance' \
  -count=1 -timeout=120s
```

不把这些定向通过扩大为 Room 整包、浏览器或真实后端验收。固定 Agent guide、默认助理、usage 中的能力介绍、UI 接入／卡片和消息呈现仍由 P2r.1b／1c 接续；本次没有改变冻结 Session 指令、角色或模型快照，无须据此触发 Session 迁移。Go 实现依赖及二进制／归档的资源字节尚未裁剪。未提交或切换日常服务。
