# W3f.4 多用户私有远程协作

2026-12-17，本地受控验证。未升级 Mac 或 Linux 日常服务。

## 接入与隔离

- 设备管理和派工共用所属 Space 的授权集合。使用已确认代码策略中的原发起人和仓库 Space，沿用协作允许集合、Assignment 设备和会话代际。无需新增身份记录或迁移。多用户部署仍禁止同机 Codex。
- 待确认卡片按当前授权刷新设备。进入「添加设备」时预填平台和仓库，返回保留原设置。只有用户勾选并确认后才冻结范围。来源 Agent 的启动和状态回执隐藏设备清单，共享进度只给出通用阻塞原因。
- 服务启动和网关配置见 [Linux 部署说明](../linux-deployment.zh.md#可选的私有远程-worker)，使用步骤见 [Scion 指南](../scion.zh.md#在协作中选择远程设备)。

## 验证边界

[双用户协作](../../internal/room/collaboration_remote_worker_test.go)使用同仓库、两个独立 Room 管理器、共享 HTTPS 路由和两个受控 Connector。两人分别确认启动卡片，准备 Assignment，装配远程组件，从独立工作目录传输源码，关闭后按原绑定重新打开并执行第二轮，核对回执后停止 Runner、归档并释放名额。拒绝替换发起人、指定他人设备、跨 Space 恢复，以及使用另一台设备的有效凭据和会话领取操作或下载源码。另由多设备恢复用例验证重建路由、原设备离线与重连、撤权及结清。

[Chromium 启动卡片](../../internal/room/testdata/collaboration_startup_browser.cjs)从空设备列表进入设置，用受控 HTTPS 客户端提交配对并报告预检。网页确认后返回，目标分支和执行者保持不变，未勾选时没有发出启动请求。双用户登录和 Space 路由由[托管服务测试](../../internal/room/collaboration_worker_router_test.go)单独覆盖。

平台事实、模型和预检结果受控。测试显式驱动准备和退役，未验证真实代码交付、合入或独立验收。隔离 Linux 实例、真实网关、双用户浏览器、Codex 和 Scion 的完整交付留给 W3f.5。

## 复验

```sh
go test -race ./internal/room -run '^Test(PrivateRemoteCollaboration|Remote.*|PrivateWorkerRouting|WorkerPairing|WorkerLegacyGrantRecovery|CodexStartupAdmission)$'
TEAMX_COLLABORATION_UI_BROWSER=1 go test ./internal/room -run '^TestCollaborationStartupCardBrowser$' -count=1
go test ./internal/architecture ./internal/collaboration/workerlink/... ./internal/web
node --test internal/web/tests/*collab* internal/web/tests/web_time_test.mjs
```
