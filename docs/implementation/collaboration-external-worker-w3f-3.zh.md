# W3f.3 协作设备管理

2026-12-17 在基于 `573e9d5` 的工作树验证。操作说明见[添加私有 Worker](../scion.zh.md#添加私有-worker)和[管理协作设备](../scion.zh.md#管理协作设备)。

## 浏览器和真实 Worker

| 环境 | 入口 | 检查结果 |
| --- | --- | --- |
| 本机个人版，Chrome 1200 × 850 | 设置 → 协作 | 标题「协作设备」，添加设备、重连、在线解绑通过 |
| 隔离 Linux amd64 多用户容器，Chrome 390 × 844 | 我 → 协作 | 同一标题和添加入口，配对、离线提示、解绑通过 |

两端均使用独立的 macOS arm64 Worker 进程、测试 CA 和受控 Scion 仓库。网页和终端核对范围与完整指纹，丢弃一次网页确认应答后列表自动显示上线。检查详情、重命名、原范围续期、暂停和离线时间，页面没有横向溢出。未配置 Codex 的设备显示预检提示，无法恢复派工。在线解绑后 Worker 的后续请求遭拒。

Linux 使用测试登录会话与直连 TLS 入口。未测试生产网关、实体手机或真实模型交付。Mac 和 Linux 日常服务均未升级。

## 服务端与执行

- [授权记录](../../internal/collaboration/workerlink/server/server.go)保存名称、暂停状态、有效期和撤权状态。重连不续期。新到期时间按服务端生成预览时起算 24 小时，确认窗口为 5 分钟，旧到期时间必须匹配。最后在线时间随授权记录写入，重启后显示最近保存的时间，可能早于最后一次心跳。设备须重新连接才显示在线。
- [配对与管理](../../internal/room/collaboration_worker_pair_test.go)验证重建路由后名称、暂停、原主机、仓库和有效期不变，离线无法恢复，重连通过预检后可以恢复。拒绝改仓库、超期续期、重复确认和撤权后续期。[双用户测试](../../internal/room/collaboration_worker_router_test.go)验证跨 Space 查询和修改被拒绝，未放开 W3f.4 多用户执行。
- [个人版受控执行](../../internal/room/collaboration_remote_worker_test.go)使用现有协作启动、Assignment 预留和 HTTPS 执行链路。暂停后旧卡片不能启动，有空位也不能新派工。已绑定任务仍可执行并核对回执。恢复后可竞争空位。确认解绑时若任务集合发生变化，要求重新核对。
- [传输测试](../../internal/collaboration/workerlink/server/work_test.go)验证上传中撤权后保留未确认操作，重新打开授权记录仍无法续期。Room 在结清前保留占用。撤权本身不能确认设备进程已退出。

## 回归命令

```sh
go test -race ./internal/room -run 'Test(WorkerPairing|PrivateWorker|WorkerLegacy|Remote|HostedUsersTwoOwners|CodexStartupAdmission|SpacesIndependentSetupRoutingAndRestart)'
go test -race ./internal/collaboration/workerlink/...
go test ./cmd/teamx-worker ./internal/architecture ./internal/web
node --test internal/web/tests/web_*test.mjs
(cd build && go test ./recipe -run 'Web|Resource')
```
