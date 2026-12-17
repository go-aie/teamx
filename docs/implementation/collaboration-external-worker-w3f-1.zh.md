# W3f.1 设备归属与接入架构

2026-12-17 在本机工作树验证，范围为受控授权和 HTTPS 连接。未升级日常服务。

## 接入与恢复

- [Space 服务](../../internal/room/space_server.go)只启动一个 [Worker HTTPS 入口](../../internal/room/collaboration_worker_router.go)。沿用 `TEAMX_WORKER_ADDR=127.0.0.1:端口`、`TEAMX_WORKER_CERT` 和 `TEAMX_WORKER_KEY`。未配置地址时不监听，也不加载设备。
- 服务在监听前只读检查登记目录，包括未运行的 Space。重复指纹、记录损坏或归属无法核实时启动报错，需核对原所有者、Space 和范围。路由索引不落盘。Space 取得数据目录锁后恢复自己的 [Proxy](../../internal/collaboration/workerlink/server/server.go)，关闭时先停止接入并等待请求结束。每次连接校验账号、Space 和设备授权，协议层继续验证范围和会话。
- 原个人 Space 沿用 `TEAMX_WORKER_ALLOW` 与 `TEAMX_WORKER_REPO`。原文件 `worker-grant.json` 和 `worker-grant-<指纹>.json` 保留，移出白名单后不接入。新私有授权在同一数据目录用 `worker-private-<指纹>.json` 保存相同格式，独立于旧白名单。撤权保留原记录、未决操作和回执。多用户版忽略个人白名单。
- 增删授权仅有内部调用，测试直接提供已批准范围。多用户版未向协作执行开放设备，同机 Codex 准入未变。自助配对、管理界面、多用户派工和隔离 Linux 真实交付分别留给 W3f.2 至 W3f.5。

## 验证

- `TestPrivateWorkerRouting` 使用多用户登录夹具、两个实际 Space 运行时和同一测试 HTTPS 入口。同仓库两用户动态接入，拒绝跨用户操作、重复指纹和错误范围。单方撤权后另一方仍在线，重建服务和 Space 后检查到期时间、撤权、重连及旧运行时失效。
- `TestWorkerLegacyGrantRecovery` 从旧单操作格式恢复已领取的未决操作，核对过期时间、白名单移除和重排、私有及旧授权的撤权、磁盘归属冲突。`TestRemoteMultiDeviceRecovery` 继续覆盖个人版设备、Assignment 与回执绑定及归档。
- 另用临时测试通过个人版实际启动入口验证未启用、回环 TLS 连接、旧白名单和关闭后端口释放。该测试未保留。未调用真实模型、浏览器或跨机网关。

复查命令

```sh
go test ./internal/architecture ./internal/collaboration/workerlink/...
go test -race ./internal/room -run 'Test(PrivateWorker|WorkerLegacy|Remote|HostedUsersTwoOwners|CodexStartupAdmission|SpacesIndependentSetupRoutingAndRestart|SpaceArchiveRestoreRebuildsOwners)'
```
