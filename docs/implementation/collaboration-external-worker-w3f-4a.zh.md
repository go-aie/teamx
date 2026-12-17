# W3f.4a Worker 复用 TeamX 主服务

[阶段计划](../COLLABORATION-EXTERNAL-WORKER-PLAN.zh.md) · [添加私有 Worker](../scion.zh.md#添加私有-worker) · [Linux 部署](../linux-deployment.zh.md)

## 接入与切换

- [主服务](../../internal/room/space_server.go)统一监听。网页在所属 Space 访问 `/v1/collaboration/workers`，设备从站点根路径访问 `/v1/collaboration/workers/` 下的接口。[设备路由](../../internal/room/collaboration_worker_router.go)校验主站来源并拒绝浏览器 Cookie 和 Origin，仅为设备请求调整传输期限。配对后按设备凭据找到所属 Space，并继续校验用户、仓库和执行范围。
- 个人版同机允许数字回环 HTTP。跨机和多用户使用主站 HTTPS，由站点代理管理证书。局域网明文页面提示改用安全入口。[网页](../../internal/web/assets/features/collaboration-workers.mjs)直接显示主服务连接命令。
- [设备协议](../../internal/collaboration/workerlink/link.go)定为 v1。同步构建 Server 和 Worker，移除旧路由和独立监听配置。保留授权、设备指纹、原任务绑定和未决回执。变更站点地址前先结清旧操作，使用新地址重新配对。

## 验证范围

- Room、Worker 协议和命令行定向竞态测试通过，覆盖同仓库双用户隔离、重启恢复、撤权、回环与代理边界。Web 测试、架构边界、资源检查和 Chromium 启动卡片配对通过。macOS、Linux、Windows 的 amd64 与 arm64 包均已构建并核对协议号。
- 隔离 Mac 个人版通过回环 HTTP，隔离 Linux amd64 容器通过测试 HTTPS 代理。分别用桌面和手机尺寸的 Chromium 连接真实 Mac Worker，检查授权范围、指纹、确认响应丢失后的状态、改名、续期、暂停、离线和撤权。Mac 另测取消与重连。
- 使用受控账号和仓库，未提供 Codex 可执行文件，验证设备在线但预检失败的状态。真实交付脚本仅检查编译与语法。实际网关、双用户 Codex 与 Scion 交付、独立验收和结清留给 W3f.5。未变更日常服务。
