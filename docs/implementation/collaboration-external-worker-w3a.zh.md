# W3a 本地双进程连接

2026-12-16，macOS arm64，Go 1.27.1，基于 `061cef7` 的工作树。W3a 只读连接验收通过。W2c 的未决事项仍按[原记录](collaboration-external-worker-w2c.zh.md)跟进。没有部署或重启日常服务。

## 复验

使用 macOS arm64、支持 `-addext` 的 OpenSSL、Python 3、系统 sandbox-exec 和 [W1b](collaboration-external-worker-w1b.zh.md) 批准的本机 Codex 0.178.0 与 ChatGPT 登录文件。两条环境变量只供设备侧读取。正常输出中旧连接被替换、撤权和撤权后重试各有一次预期拒绝。

```sh
go test -race -count=3 ./internal/collaboration/workerlink/...
go test ./internal/architecture ./cmd/teamx-worker ./builtin/agents/codex
sh scripts/worker-w3a.sh

out=$(mktemp -d)
go build -o "$out/teamx" ./cmd/teamx
go build -o "$out/teamx-worker" ./cmd/teamx-worker
TEAMX_CODEX_BINARY="$HOME/.codex/packages/app-server-daemon/releases/0.178.0-aarch64-apple-darwin/bin/codex" \
TEAMX_CODEX_AUTH="$HOME/.codex/auth.json" \
python3 scripts/worker-w3a.py "$out/teamx" "$out/teamx-worker"
```

- **实际进程**。脚本为 Server 和 Worker 创建独立目录、环境和本次专用证书，校验 HTTPS 服务身份。Worker 通过 W1b 的 `InspectRuntime` 检查固定二进制摘要和本地登录文件，报告 0.178.0 和受管模型配置。没有启动模型、验证线上登录有效性或创建线程。
- **隔离**。Worker 及独立验证用的 Shell 和 cat 使用同一 macOS 沙箱规则。验证可读公开证书，不能读取服务私钥、授权记录、模拟平台凭据、模拟受管副本及指向副本的软链接，未继承服务端专用环境变量。沙箱由验收启动器施加，手工运行二进制需另行隔离账号或施加等效限制。
- **对账**。首次批准、主动复查、同一设备第二连接替换首连接，容量最多 1。暂停第二连接，记录新探测，强杀 Server 后原端口重启。恢复前设备离线，恢复后按原 revision 完成待办。撤权后等待者退出，再次连接被拒绝。
- **HTTPS 组件**。三轮 race 通过。覆盖协议、并发声明、能力和授权范围不符，凭据错误、过期、旧回执、超时、取消、等待前已变化、丢失通知后对账、探测失败容量归零及重开后撤权仍生效。
- **构建**。真实入口在 darwin、linux、windows 的 arm64、amd64 均以 CGO_ENABLED=0 构建通过，逐目标检查传递依赖。只有 macOS arm64 做了原生进程验收。

## 手工操作与边界

在隔离的两个终端分别运行，使用独立 0700 目录。Server 只监听回环地址，证书须覆盖 127.0.0.1。设备端指定受信 CA 或使用系统信任库，显式配置上文两个环境变量。

```sh
teamx worker-server -port 8443 -cert server.pem -key server.key -state server-data \
  -account owner -space test -repo example/repo
teamx-worker connect https://127.0.0.1:8443 -ca ca.pem -state device-data \
  -account owner -space test -repo example/repo
```

设备所有者核对地址、账号、Space、仓库和只读范围。三分钟内将设备显示的 `allow 指纹` 输入 Server 终端。双方显式指定的范围必须一致。Server 只存设备密钥的 SHA-256 指纹，设备密钥保留在设备私有目录。授权持续 24 小时，撤权或过期后用新的授权目录重新配对。保留原设备目录即可保持设备身份。

Server 终端支持 `status`、`inspect`、`revoke`、`quit`。长轮询上限 8 秒，超过 20 秒未同步视为离线。状态中的容量仅表示最近只读探测结果。当前独立入口不连接 Room 业务数据，范围是配对双方确认的约束，不授予平台访问权限。启动卡、Assignment、实际派工、工作副本和交付留到 W3b.1。
