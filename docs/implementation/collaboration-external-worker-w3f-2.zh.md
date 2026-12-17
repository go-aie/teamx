# W3f.2 自助配对

2026-12-17 在包含 W3f.1 的本地工作树验证。操作步骤见[添加私有 Worker](../scion.zh.md#添加私有-worker)。

## 行为与边界

- [设置页](../../internal/web/assets/features/collaboration-workers.mjs)复用协作平台连接和仓库查询。服务未启用 Worker 时隐藏入口。网页只提交当前会话、平台连接版本和仓库名，账号和 Space 来自服务端。生成和批准时均执行原仓库只读预检，批准前复核平台代际、用户、申请、指纹和过期时间。
- [配对服务](../../internal/room/collaboration_worker_pair.go)每个在线 Space 同时保留一项申请。12 位随机码有效期 5 分钟，入口每分钟允许 60 次失败尝试。预览不授权，设备提交后原子消耗配对码，取消、拒绝、超时或 Space 退出会使未完成申请失效。服务只持久化已批准的私有授权，设备指纹跨 Space 唯一。授权期 24 小时，重连不续期。
- [Worker](../../cmd/teamx-worker/pair.go)校验 HTTPS，终端输入配对码时关闭回显。提交前在设备私有目录保存密钥、范围和申请 ID，不保存配对码。确认应答丢失后，设备按原申请 ID 和设备凭据查询，网页刷新列表核对结果。主机、运行账号或系统架构变化时拒绝沿用该自助授权。
- 未接入 W3f.3 的管理操作，也未开放 W3f.4 多用户派工。在线状态与 Codex 预检分开显示。最后在线时间来自当前服务进程的心跳，重启后要等设备再次连接才有该时间。

## 验证

使用临时测试服务和 Chrome 操作完整页面，设备端为本次构建的 macOS arm64 独立 Worker 进程，使用测试 CA 校验 HTTPS。仓库查询及基线读取使用受控 Scion CLI。没有使用真实平台账号、Codex 登录或模型。未升级 Mac 或 Linux 日常服务。

| 服务 | 浏览器路径 | 结果 |
| --- | --- | --- |
| 本机个人版，实际回环 TLS 监听 | 1200 × 850，用户菜单 → 设置 → Worker 管理 | 终端取消后原码作废，重新申请成功 |
| 隔离 Linux amd64 容器，多用户 Space 服务 | 390 × 844，我 → Worker 管理 | 通过受控登录会话及隔离命令夹具完成配对。测试 TLS 监听直接接入服务级路由，未经过生产网关 |

两版均从「添加设备」查找并选择仓库，核对终端与网页的账号、Space、仓库和完整指纹。服务写入后主动丢弃网页确认应答，页面通过刷新看到上线，未重复提交。关闭 Worker 后列表显示离线，以相同目录重启后恢复在线，原指纹不变且列表只有一行。全程未调整服务配置或重启服务。设备未配置 Codex，列表显示在线及预检未通过。临时服务和测试设备已退出。

[Go 用例](../../internal/room/collaboration_worker_pair_test.go)覆盖错码、限流、超时、并发兑码、取消和拒绝后重放、他人确认、权限变化、重复绑定和重建路由后查询原结果。[网页用例](../../internal/web/tests/web_time_test.mjs)覆盖确认应答丢失、清除配对码及离开面板停止刷新。

```sh
go test -race ./internal/room -run 'Test(WorkerPairing|PrivateWorker|WorkerLegacy|Remote|HostedUsersTwoOwners|CodexStartupAdmission|SpacesIndependentSetupRoutingAndRestart)'
go test ./cmd/teamx-worker ./internal/collaboration/workerlink/... ./internal/architecture ./internal/web
node --test internal/web/tests/web_*test.mjs
(cd build && go test ./recipe -run 'Web|Resource')
```
