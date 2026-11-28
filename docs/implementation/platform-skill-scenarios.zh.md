# 平台设置指引按场景读取

2026-11-28。平台设置指引继续沿既有成员身份校验、CLI 和 HTTP 资源入口读取；新增 tools topic，精简 selection，并让完整指引与 topic 共用正文。未改变配置、授权、回执和消费协议。

## 场景入口与完整度

| 场景 | 入口 | 包含与后续入口 |
| --- | --- | --- |
| 通知总开关 | `platforms skill --topic notifications` | 三平台的适用条件、保存范围、首次默认、原始 seq、完成及未知结果恢复；Scion 首次仓库配置或复杂来源修改转完整指引 |
| 成员工具配置 | `platforms skill --topic tools` | GitLab／飞书／Scion 的已有开关、首次配置、权限调整、平台差异和结果恢复；实际账号选择转 selection，连接／授权修复转完整指引 |
| 选择卡片 | `platforms skill --topic selection` | 创建／恢复、真人提交、结果核对、仅选择与配置意图的区别、Workspace 独立结果、acknowledge、冲突／unknown／取消恢复及编辑帮助入口 |
| 接入与复杂配置 | `platforms skill` | 一次返回全部上述流程、连接生命周期、各平台配置和授权修复；已提供的流程无需再读 topic |

每个 topic 一次附带公共身份／授权边界；通知和工具还附带同一份成员配置恢复说明。Agent 不需要先读目录或逐份拼接文件。参数和少见编辑操作仍能通过当前命令的 `--help` 读取。

选择指引删减了密码框清空、浏览器内部登录步骤等无需 Agent 参与的细节；保留安全 PAT 入口、原操作复用、真人确认、版本、范围、回执和恢复条件。仅选择卡片不能改订阅；Agent 不能改 human-only Workspace 选项。

## 资源维护与入口接线

`ReadPlatformSkill` 对有限 topic 组合固定内嵌资源，不提供任意路径或通用 include 机制。`boundary.md`、`notifications.md`、`tools.md`、`member-recovery.md`、`selection.md` 为共用正文；`SKILL.md` 保留总入口和连接生命周期，`configuration.md` 保留平台特有配置。原 `ReadSkill(platforms/SKILL.md)` 仍返回完整组合结果。

CLI 帮助、未知 topic 诊断、成员工具帮助、usage 与公共指南均可直接路由 tools；公共指南只修改该入口段落，没有进行整体重写。读取仍无需已有平台连接或工具绑定，且不能配置账号、修改授权或绕过当前成员身份。非法 topic 及路径形式继续拒绝。固定公共指引变化沿用既有 Session 配置指纹及显式轮换机制；本次只轮换隔离验收 Session，没有修改正式 Session 或部署。

当前返回的 UTF-8 文本大小（包括必要公共规则）：

| 资源 | 调整前 | 调整后 |
| --- | ---: | ---: |
| notifications | 5,135 B | 5,065 B |
| tools | 需读完整指引 30,118 B | 7,783 B |
| selection | 10,122 B | 8,917 B |
| 完整指引 | 30,118 B | 38,647 B |

完整读取现在也包含三个 topic 的完整步骤与恢复说明，因此比上一版全文更长；独立常见场景可直接读取较短资源，且不重复维护两份流程。这些是返回文本量，不能换算为模型总 token、速度或可靠性提升。

## 验证

资源覆盖检查验证全文与 topic 使用相同正文，公共边界／成员恢复在一次读取中只出现一次，完整读取保留全部平台章节，且原资源入口与默认完整读取一致。

定向集成覆盖无连接／无绑定时的真实 CLI/HTTP 资源读取、全部 topic 的成员身份与用途限制、非法 topic、离线帮助、保存角色与三种输入模式的实际 Session 指引、工具短开关／未知结果／并发结清／跨账号边界、Scion 独立配置和选择回执恢复。

```sh
go test -tags=integration ./internal/platform/tool ./internal/room \
  -run 'Test(PlatformSkillScenarioCoverage|DefaultAssistantSkillWithoutPlatformBinding|TaskGuidanceKeepsRecoveryAndReuseContracts|PlatformSkillTopicHelpNeedsNoService|SharedGuidanceInEffectiveSessionInstructions|PlatformMemberHelpFocusesOnRequestedCommand|PlatformConnectSkillIdentityAndHumanBoundary|UsageSkillIdentityAndFixedResourceBoundary|PlatformMemberToolToggle.*|ScionMemberCLIIndependentToolAndNotification|PlatformSelectionDraftConflictAndImmutableReceipt|PlatformSelectionIdentityExpiryCancellationAndRecovery)$' \
  -count=1 -timeout=3m
```

真实模型场景使用既有生产入口、默认助理角色和本地平台夹具；原生 OAuth、真实平台写入和正式订阅不在此项验证范围。工具用例覆盖首次配置、关闭、受控 Session 轮换后恢复，检查直接读取 tools、短开关无前置 get、通知设置保留及可见结果确认。

```sh
TEAMX_PLATFORM_TOOLS_REAL=1 TEAMX_SETTINGS_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_OUTPUT=/absolute/fresh-output \
go test -tags=e2e ./internal/room -run '^TestPlatformToolSkillRealDSH$' -count=1 -v -timeout=10m
```

工具真实模型复验：`deepseek-v4.1-flash-1017`，飞书／GitLab 各 3 回合通过，包含首次配置、关闭及受控 Session 轮换后恢复。初次 GitLab 样本关闭时选择了完整模式并前置 get；保留失败报告，明确“首次配置之后的普通开关使用短模式”后复验通过，没有放宽断言。GitLab 复验在保存后仍读取了当前设置，本次不宣称消除所有额外查询。

本地证据：`.local/platform-skill-tools-20261128-01/` 为初次样本（含失败）；`.local/platform-skill-tools-20261128-02/` 为两平台完整通过的复验。选择初次样本位于 `.local/platform-skill-selection-20261128-01/`：卡片创建与真人提交／确认通过，但模型用 head 截取全文前 300 行，未读到复杂配置段，将“只接收这个群”误作为仅修改群分支。已补完整读取约束和两种群范围表达的明确映射；第二次可运行样本 `.local/platform-skill-selection-20261128-03/` 又暴露出把总开关／参数帮助当作来源修改指导的问题；补齐首次来源修改所需流程和命令帮助中的范围映射，最终 `.local/platform-skill-selection-20261128-04/` 完整通过：8 个真实模型回合、2 张模型创建卡片的桌面／手机 Chromium 提交及原成员自动接续；覆盖来源范围的明确排他语义、精确 result_version 确认、受控 Session 轮换后的通知关闭／恢复和卡片再次接续。不据此宣称全仓、真实平台或部署验收通过。


选择复验入口（使用新的输出目录）：

```sh
TEAMX_NOTIFICATION_SELECTION_REAL=1 TEAMX_SETTINGS_CONFIG="$PWD/.teamx/config.toml" \
TEAMX_DSH_OUTPUT=/absolute/fresh-output \
go test -tags=e2e ./internal/room \
  -run '^TestPlatformNotificationSelectionRealDSH$/lark/run1$' -count=1 -v -timeout=10m
```

最终定向集成、指引资源／CLI／身份边界检查和 `git diff --check` 均通过。Scion 本次使用独立成员配置集成检查，没有运行 Scion 的真实模型／真实平台验收。正式部署及正式 Session 轮换未执行。
