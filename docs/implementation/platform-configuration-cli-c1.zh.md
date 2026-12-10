# 平台配置 CLI：请求诊断与即时指引

日期：2026-12-10。对应[平台配置 CLI 与 Agent 指引统一方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C1。实施基于 HEAD `86931e4` 加已有工作区；其他阶段仍按原方案推进。

## 已交付行为

- 旧 `--selection-operation-id`／`--selection-result-version` 仅绑定完整原生通知配置，需要 `--notification-channel`／`--notification-config`。它们不能用于 Scion 仓库、飞书群范围、GitLab 项目补丁或账号选择，也不能与顶层 `--enabled` 混用。
- CLI 在绑定身份及发送请求前拒绝这些组合；HTTP 在读取账号、回执、远端及配置保存前独立检查。HTTP 保留字段出现事实，显式 `enabled: null`、`project_id: 0`、空范围／仓库字段不能借 DTO 零值绕过检查。内部成员配置调用也复用同一输入检查。
- 错误继续使用原 `requestDiagnostic`／`apiError`，保持 HTTP 400、`code=request` 及 `errors.Is(ErrRequest)`；新增可选 `reason=invalid_combination`，并返回 `outcome=not_applied`、参数原因和 Scion 原完整编辑方式提示。消息不回显提交的仓库等值。
- `configurationNotApplied` 只为没有结果分类的前置错误补上 `not_applied`，保留已有 `unknown`／`partial` 和 `ErrCommitUnknown`。CLI 错误继续显示原操作 ID 与结果，不把未知解释为未保存。
- 通知子命令帮助、公共配置／选择 Skill、Scion 配置／选择正文同步说明适用范围、原观察与 ID、卡片 acknowledge 的含义及未知结果恢复。公共 Skill 保持通用，Scion 具体规则留在平台正文。

成员配置仍由原 `configurePlatformMember`、平台转换和 writer 执行。合法旧完整配置、总开关及 Gmail schema 6 绑定合同保留；本阶段没有新增选择提交入口、回执 schema 或恢复执行器。

## 验证

新增 `platform_member_selection_diagnostics_test.go`，覆盖原故障组合、飞书／GitLab 混用、CLI 请求前拒绝、真实 HTTP handler 的零依赖拒绝、显式 null／0、旧合法入参及错误分类经 HTTP／CLI 的保留。拒绝用例不装配 Store／账号／原生 runner，确保不能以其他依赖失败代替参数诊断。

已通过：新增定向组件测试、`TestTaskGuidanceKeepsRecoveryAndReuseContracts`／`TestPlatformMemberHelpFocusesOnRequestedCommand`，以及 `internal/app/platforms`、全部 `internal/app/builtinplatforms`、`internal/platform/tool`、`internal/architecture` 的默认测试。首次公共 Skill 检查发现平台名称进入共享正文，修正为通用表述后该包已通过。

较大 race 回归发现已有 `TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure/true` 期待权限拒绝 403，实际返回 500。以临时 Go overlay 恢复本轮六份生产 Go 文件至 HEAD、屏蔽新增测试后，该用例仍以相同状态和响应失败；对照没有修改工作区文件。该失败保留为后续诊断工作的待验项，不扩大 C1 去修改原生权限链路。

最终 race 回归 **通过，61.596 秒**，明确排除了上述一项已有失败；覆盖全部匹配的成员配置、Scion 成员、Gmail 选择应用、通用选择、其他 Scion 仓库选择、平台组合指引、错误安全及离线帮助测试。包含原 Gmail schema 6 CLI／重开、unknown 防重和旧完整编辑／总开关回归。

```sh
make test-race TEST_PACKAGES=./internal/room \
  TEST_FLAGS='-skip=^TestScionRepositorySelectionReadableWithoutAdminAndPermissionFailure' \
  TEST_RUN='TestPlatformMember|TestScionMember|TestGmailSelection|TestPlatformSelection|TestScionRepositorySelection|TestSelectedGuidance|TestTaskGuidance|TestAPIDiagnostics|TestAgentCommandHelp'

make test-e2e-check TEST_PACKAGES=./internal/room
```

e2e 编译检查通过，未执行浏览器。`git diff --check` 通过。

## 验收边界

本阶段验证本地组件与隔离集成合同。真实模型、浏览器、真实平台和打包升级的组合验收属于后续单元；本次未修改运行配置、恢复历史失败操作或部署服务。
