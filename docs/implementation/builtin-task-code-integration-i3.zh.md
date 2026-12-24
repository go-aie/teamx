# 内置任务自动集成 I3 启动和进展

2026-12-23，基线 `821df79a` 加工作区 I1–I3 改动。[方案](../BUILTIN-TASK-CODE-INTEGRATION-PLAN.zh.md)中的启动和进展沿用原会话与协作 Room。真实 Agent、真实 Scion 和部署联合验收留给 I4。

## 用户看到什么

- [启动卡](../../internal/web/assets/features/interaction-cards/collaboration-startup.mjs)显示原计划任务数、版本、摘要、仓库和最终合入选择。唯一终点显示任务标题，多终点说明 TeamX 会汇集成果并验证。内置卡确认省略 integration，由服务复核已冻结的选择。缺少最终任务的旧等待卡可以取消。平台任务保留原选择器。
- [进展投影](../../internal/room/collaboration_progress.go)只在用户视图的计数中扣除派生步骤。原会话、Room 和[目录](../../internal/room/collaboration_attention.go)共用这一处理。列表、依赖图、操作和 Lead 仍能看到完整执行范围。目录只附带阶段、下一步处理方和动作、原因码。
- [进展摘要](../../internal/web/assets/features/collaboration-presentation.mjs)将任务进度和集成阶段分开。任务达到 100% 后仍显示验证、等待授权、返工或收尾等状态。集成完成沿用服务对验收、实际合入结果和责任结清的检查。Room 摘要和最终交付入口共用完成条件。
- 更新 launch 局部帮助和平台使用 Skill。现有内置示例已省略最终任务，平台示例继续演示明确指定任务。没有增加参数、公共提示词或授权。

## 验收

| 层次 | 覆盖 |
|---|---|
| [真实 HTTP 与 Chromium](../../internal/room/testdata/task_sets_browser.cjs) | 受控代码平台。v2 三项任务复用联调任务，核对合入选择后取消。v3 增加并行审计，原用户确认四项任务，未提交集成选择或自动合入授权。原会话和 Room 都显示「任务 0/4 · 待集成验证」，依赖图含五个节点和五条边。保留原文下载、版本冲突、列表和图切换检查 |
| [受控 Room](../../internal/room/collaboration_builtin_test.go) | 两种子任务策略分别走无修改和修复交付。结清后刷新来源，核对 Room、目录和原会话的 3/3 及独立的集成记录 |
| [Chromium 状态覆盖](../../internal/web/tests/collaboration_state_browser_checks.mjs) | 生产页面配模拟读接口，宽度 1440、400、390、320。任务保持 2/2，分别核对集成中、等待原用户授权、返工、失败、已完成待结清、协作完成以及过期回退。只在完成时开放最终交付入口 |
| 原生平台回归 | 启动卡默认模式、明确自动合入和旧卡，以及已有平台任务关联。平台事实由夹具提供，未向真实平台写入 |

Web 自动化 1300 项通过，Room 定向回归及工具、Web 和架构包测试通过。首次导航回归在 320 像素下等待返回按钮超时。切换模拟数据前先等待原任务详情可见，未放宽超时。复跑四种宽度通过。日志与截图保存在本机 `.local/i3/`。

```sh
node --test internal/web/tests/web*_test.mjs
node internal/web/tests/collaboration_navigation_browser.mjs .local/i3/nav
go test ./internal/platform/tool ./internal/web ./internal/architecture
go test -count=1 ./internal/room -run '^Test(BuiltinDerivedIntegration|BuiltinCollaborationRoom|Collaboration(Launch.*|Progress.*|Startup.*|PickerAttention|EachCommandHelpIsOfflineAndFocused|SubmissionWireAndOfflineHelp))$'
NODE_PATH="$PWD/packaging/verifier/node_modules" TEAMX_TASK_SETS_BROWSER=1 TEAMX_COLLABORATION_UI_BROWSER=1 \
  go test -tags=e2e -count=1 -v ./internal/room -run '^Test(BuiltinStartupBrowser|CollaborationStartupCardBrowser|TaskLinkBrowser)$'
```
