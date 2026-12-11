# Collaboration / Scion 接口简化 S1 实施记录

日期：2026-12-11。基线 HEAD：`694e083f3d7b6ee9755c1aa9c031fd87a68bf09d`。范围对应[主方案](../COLLABORATION-SCION-AGENT-SIMPLIFICATION-PLAN.zh.md) S1：执行指导、独立帮助和准确本地错误。

本轮实现了 S1，完成情况以下方验证表为准；没有实施 S2 的消息业务目标/问题引用解析，也没有实施 S3 的发布、交付或验收入参简化。已有消息的 Assignment + Membership、原问题 owner/refs/turn、完整发布版本及 Review snapshot 继续使用原合同。没有操作已有业务协作、重派任务、平台写入、服务升级或 Session 迁移/轮换。

## 实现与归属

- `collaboration_cli.go` 的根帮助变为 source / worker / Lead / operator 目录。`collaboration_execution_help.go` 为原来回退根帮助的 14 个命令提供各自用途、角色、参数/示例、返回和恢复规则。已有 launch 帮助及启动及时反馈保留；完整验收补充只跟随 acceptance / finish，delivery 和 request_changes 只包含自身直接相关的代码策略约束。
- `agent-guide.md` 保留公共身份/沟通/证据与授权边界，执行细节交给对应子命令。Lead / worker 各自只保留本角色职责，共用短诊断原则。usage Skill 收敛为真实会话/UI 入口及用户可理解的阶段和控制规则。没有改变业务 owner、Runner 或状态机。
- Scion 扩展通过已有 `guidance.ToolText.Topics` 声明 `managed-code`，两种部署文案都可直接读取。工具目录给出准确 ENTRY 和 topic；不要求先读整份 Skill。普通 Room 仍保留原生开发流程，受限环境仍区分无副本远端操作和已准入的独立副本。Workspace 指导不再强制每次 list/重读 Skill。
- `CodeHelpPath` 在 Scion 原生参数层识别纯命令帮助路径；支持 `review create --help`、`help review create`，拒绝夹带仓库/目录覆盖、执行选项、对象值和文件参数。受管原生写命令的帮助返回本命令对应的简短受管边界与 TeamX 入口，完整流程单独保留为 topic，不运行原生写命令或准备账号凭据。Room 仅向现有 ProcessRequest 传递与冻结代码仓库 provider 匹配的 code-policy 布尔值和准确 ENTRY，平台语法/文案仍归 Scion。纯帮助不代表当前工具/阶段可执行。
- 仓库覆盖、受管原生写入、不合法帮助、不可用命令和原生任务责任写入在本地拒绝点生成 Diagnostic。Room 转为已有 requestDiagnostic，保留 `reason / field / outcome / hint` 及原 `errors.Is` 标记；包装 cause 的文本不进入可披露错误。只在本次尚未发出原生调用的参数拒绝点设置 `not_applied`，不改写真正原生未知结果。
- 当前消息缺失 Membership / 错目标，以及问题缺失正数 turn 有准确字段和纠正入口。未改消息原 receipt/key/digest 查重与路由；未将 Lead 变成问题作者。指导明确 Session 轮换阈值不是任务总回合预算，idle/turn ended/字符串长度不能证明耗尽，缺少实时事实时报告 unknown。
- 固定 Scion 版本中 `branch list` 实际创建分支。受管准入已收紧为 `branch` / `branch ls`，防止将原生写误当查询；普通 Room 原生能力保留。

## 验证

私有证据目录：`.local/acceptance/collaboration-scion-s1-20261211-01/`。未将原始日志、构建产物或账号数据加入文档。

| 检查 | 结果与证据 |
| --- | --- |
| Scion 原生参数、扩展、平台目录及 architecture race | 通过；`scion-architecture-race.log`。最终收紧纯帮助路径后的两 Scion 包再次通过，见 `scion-final-race.log` |
| 全部 28 个 collaboration 子命令帮助 | 离线验证不读取环境/服务、不回退根帮助；验收长合同只在相关命令出现 |
| 认证工具 CLI | 使用真实本地 CLI/HTTP、绑定/Call/凭据和合成 Scion 子进程；覆盖覆盖拒绝、两种帮助、准确 topic、纠正后的原生查询及原生非零返回保留。不是远端 Hub/模型验收 |
| 局部诊断/原任务权限/Session 指导 | 定向 race 通过，见 `room-targeted-race.log`。原生任务权限 sentinel 保留；private cause 不披露；原生未知失败不降级为 not_applied |
| 实际 Session 指导装配 | legacy / CLI / HTTP 输入合同，内置 Lead / worker、普通角色、自定义角色和历史冻结角色样本文字通过同一 OpenSession 工厂交接；新角色和公共指南均进入真实合成路径。没有改写任何现有业务 Room 或真实 Session。最后公共启动/生命周期文案去重后的同组验证通过（5.095s），记录在 `guidance-final-race-02.log`；最终按命令返回受管原生帮助的回归见 `managed-help-final.log`、`managed-help-room-final.log`，最后的受管 provider 范围检查见 `managed-context-final.log` |
| 新 Room 角色冻结及原启动回归 | 沿用原 generic / launch 用例；完整选定协作初跑除下述两项外通过。进一步 launch/coordination race 通过（81.312s），见 `launch-coordination-race.log`；最终认证工具/受限副本场景复验通过（13.794s，`room-final-race-02.log`） |
| e2e 编译 | `make test-e2e-check TEST_PACKAGES='./internal/room ./internal/app/builtinplatforms/scion'` 通过；`e2e-compile.log`。编译不等于运行模型/浏览器/Hub 场景 |
| 空平台 / 仅 Scion 构建 | 使用原 teamx-build、显式 legacy 资源配方，两种 macOS arm64 standard 二进制成功并可读版本；空平台没有 Scion 扩展符号，仅 Scion 组合包含 managedCodeSkill。见 `*-legacy-build.log`、`*-build-smoke.json`；仅证明代码选择/链接，不证明裁剪资源归档、最终指导字节采用或安装 |

`guidance-sizes.json` 比较 HEAD 与当前源文件字节数，仅用来检查去重，不是模型 token 或完整旅程耗费测量。完整正文/未验证项和历史没有被截断。

## 首次失败及边界

- 第一次完整选定 Room 测试（`TestCollaboration|TestCodePolicy|TestCodeExecution|TestPlatformGuidance`）失败，不能报告为整批通过：`TestCollaborationExecutionReviewAndWorkerAuthority` 暴露了错误适配丢失原 task permission sentinel，现已修复并在定向 race 验证；`TestCollaborationConstraintsRequireSettledPauseAndHumanSource` 在 fixture 清理时找不到临时 agent.json，未改其业务代码，定向 race 复验通过。原输出保留在本轮工具执行记录。
- 新认证 fixture 开发时的类型/保存 API 编译错误、nil stdin 导致的工具客户端 panic 均已修正测试；不是平台或真实业务运行故障。
- `TestToolDiscoveryScionDirectGuidanceAndHelp` 原来只断言返回比旧形状更小。新增直接 topic 后增加 188 字节，改为验证准确入口/topic、可用原生帮助及有界开销；没有删除必要发现信息。
- 首次最终工具 race 中，`TestScionRestrictedMemberWorkspaceTool` 在立即检查 Call 数量时报告 `call retained after settled rejection`。没有据此修改结算代码或抹去失败；原日志为 `room-final-race.log`，第二次同组通过（13.794s），单独记录在 `room-final-race-02.log`。
- `selected/v1` 构建在原资源派生门禁拒绝：`resource transform would overwrite unrecognized web Go source`（`empty-build.log`）。当前 `internal/web/embed.go` 和生成器预期不一致，且本轮没有修改这两个来源。没有跳过该门禁，也没有把后续 legacy 配方成功当作 selected 资源验收；该资源组合仍需后续单独修复/验收。

没有重新执行真实 DSH/Hub/浏览器完整编码交付旅程、返工、重启和归档验收；这些仍归 S4。没有部署：Mac / Linux 日常服务均未由本轮升级、替换或重启，本轮源码和测试结果不能证明日常服务已采用 S1。
