# W3b.2 Linux Server 与 Mac Worker 跨机验收

2026-12-17，单个个人 Space、单设备、并发 1、Scion、`lead_review`。沿用 [W3b.1 的严格任务](collaboration-external-worker-w3b-1.zh.md)。本轮只验指定组合，不改变默认入口和分发范围。

## 环境与复验入口

- Linux amd64，Ubuntu 22.04，临时普通账号、私有目录、独立个人服务与 DSH Lead，Playwright Chromium 149。基于 `061cef7f09b2` 加 W3b.1 工作树及验收驱动构建 standard 归档，SHA256 为 `3efb8b020011bd4aa88df2dcaf540a12cd564c0d3c48fbad1df496bc7bcacf3c`。首次打包期间同步测试文件，源码一致性检查失败。固定快照重建通过完整冒烟和最终校验。
- macOS arm64，独立 Worker 沿用 W3b.1 复验二进制，SHA256 为 `e37d15237d5f435ec29ce8029ba73cddf81232f28527c1cf61bb94944bc9badf`，Codex 0.178.0、gpt-6.1-sol。Linux 不安装 Codex，不复制设备密钥、Codex 登录、原生会话全文或工作区。
- Mac Worker 直连目标域名，使用系统信任链校验证书。经原 SNI 入口与 Caddy，仅为该域名的 `/v1/worker/*` 临时增加路由，桥接仅允许 Caddy 来源。交付期间经 Linux 本机 TLS 测量代理转入独立 Worker 监听器，两段校验证书。只记录路径、时长、字节数、状态码及操作类型。
- 隔离 Scion Core、Hub 与 PostgreSQL 在 Mac。通过 SSH 将两个临时端口映射至 Linux 回环，供原有 HTTPS 夹具使用。Linux 负责受管副本、准确提交、发布、独立验收及最终拉取。Worker 的源码、工具和控制请求走目标网关。

### 启动顺序

1. 在 Linux 准备已解压归档、仅含验收模型的配置、隔离 Hub 配置和独立评审账号，沿用 [TestCodeWorkflowArchiveRealHub](../../internal/room/collaboration_code_archive_real_test.go) 的输入。为每轮分配全新的私有 `TEAMX_DSH_OUTPUT`。设置 `TEAMX_SCION_TEST_CODE_ARCHIVE=1`、`TEAMX_COLLABORATION_W2C=1`、`TEAMX_COLLABORATION_P3V=1`、`TEAMX_COLLABORATION_M4_MODE=lead_review` 和 `TEAMX_COLLABORATION_M4_RECOVERY=normal`。
2. Linux 另设 `TEAMX_W3B_GATEWAY=https://目标域名`、`TEAMX_WORKER_ADDR=127.0.0.1:端口`、`TEAMX_WORKER_CERT` 和 `TEAMX_WORKER_KEY`。不设置 `TEAMX_W3B_WORKER`。确认网关仅转发验收路径并校验上游证书后，以 `e2e,collaboration_real` 标签运行该测试，超时 45 分钟。注册个人 Space 后，驱动等待设备指纹 180 秒。
3. Mac 设置 `TEAMX_W3B_WORKER`、`TEAMX_CODEX_BINARY`、`TEAMX_CODEX_AUTH` 绝对路径及模型网络环境。指定同一目标域名、Linux 输出目录和全新 Mac 设备目录，执行下列命令。SSH 用于验收配对、传递精简的原生回执和退出确认。Linux 仍逐一对照 Room 的身份、代际、已结清输入页和正文摘要。

```sh
python3 scripts/worker-w3b2.py "$SSH_HOST" "$LINUX_OUTPUT" "$GATEWAY" "$DEVICE_DIR"
```

4. 核对两端退出、原操作结清、测试 Issue、夹具进程和临时凭据。撤回本次路由并比对原网关配置及日常服务进程。遇到未决操作保留原设备和回执，先核对结果。

## 两端工作副本

用临时 Go 探针在 Linux 调用 `Scan`，Mac 调用 `Materialize`、修改并生成 `Diff`，Linux 调用 `Apply` 后重新扫描。通过 SSH 传递这组测试数据，单独核对文件语义。中文、空格路径、CRLF、原可执行文件、普通文件改为可执行以及新增普通文件均符合预期，私有文件权限为 0600 或 0700。两端拒绝大小写冲突、越界和反斜线路径。返回树摘要为 `cadc5e3fe2724563cfb7ae52df9ffd970a9f780280bf9d6f4ae7bce7323681b5`。

## 严格交付

第三轮 `TestCodeWorkflowArchiveRealHub` 通过（793.69 秒，任务流程 768.602 秒），无额外人工干预。Linux 与 W3b.1 Mac 构建记录中 TeamX 模块共有的 1,081 个输入文件摘要一致。两端各有不同的系统专用文件。

| 交付 ID | 受管提交操作 ID | 作者版本前缀 | Review | 合入请求 | 实际合入版本前缀 |
| --- | --- | --- | --- | --- | --- |
| alpha-initial-83d4d502 | 2f74f236786e585fa395bcc971f9def6 | c1b7dabfbf02 | #1 | 要求返工 | 无 |
| alpha-v2-83d4d502 | 91c7b8b9d3359babb98e5f5d8ea1c597 | c17476411d6b | #1 | merge-alpha-v2-83d4d502 | c1967ffb4c3e |
| beta-implementation-v1 | b4674f0d3eb8ea02d2d36ffc51109301 | c1a9c8ae5858 | #2 | merge-beta-v1 | c1b5e7c986e8 |
| m4-integration-delivery-1 | 941fd26db51f6d64e8a3647f2a7408fd | c1959c2c16e9 | #3 | merge-m4-integration-1 | c1b633c22b2a |

- 四次提交逐一核对到同版本的发布回执。Alpha 首版独立检查失败，原 Assignment、基线及 Review 保留。Beta 提问后由浏览器暂停、答复 BETA、继续。三次合入分别核对作者版本与实际合入版本的独立执行证据，Scion 传输记录每个合入请求各写一次。
- 独立拉取 main 的 `c1b633c22b2a43fde677ce13fb2e83a0575dbbfeb6fdd2b4ecbcc16144939960c5`，三项测试通过。最终授权响应丢失后沿用原授权，服务进程重启保留远程后端、设备、原授权和完成回执。三个任务均已结清并归档，独立 Worker 确认退出。
- 本轮测量代理记录 connect、report 各 1 次，wait、sync 各 102 次，operation 46 次，均为 200。五次领取、源码获取和输入证明分别对应五份原生回执，四次上传。最初五次空闲 wait 约 8.00 秒，持续空闲约 15 请求/分钟。测量代理返回 wait 至接到 claim 的间隔依次约 182、89、87、96、99 毫秒。该观测只覆盖现有等待周期。

### 前两轮异常

1. 首轮 Alpha 完成。Beta 答复已确认，设备 `PendingWork=true`、`Active=false`，原生会话尚未进入可写回合，操作 `IP4W3T574XYROPAQWG5BMQCHWU` 已结束并报告失败。设备日志有模型列表刷新超时，末段记录两次 account/read，未取得确切 RPC 失败原因。Room 停在 `needs_attention`，无 Beta 交付。中断测试驱动后通过原清理流程结束，Alpha completed、Beta released，均已结清。未改写状态或人工续派。
2. 第二轮 Lead 在 Alpha 阶段发起与任务无关的问题。驱动找不到 Beta 执行，停止并清理。第三轮仅在跨机测试的 Epic 说明中明确 Lead 的任务范围和提问职责，提前出现问题时报出明确诊断。保留原业务断言。另用受控进程验证 SSH 配对、精简回执传递和退出确认。

## 网关故障与大文件

严格任务结束后，移除本机测量代理，由同一路由经 TCP 桥直连 Linux 正式协议处理器，使用独立授权和受控 Mac 执行器。中断一次空闲 wait，约 1.04 秒后收到 sync。操作 `VVMLBLH7D74JJ5PNPQEUOYBAWY` 上传 8 MiB 随机文件，JSON 体 11,185,151 字节，一次传输、一次业务处理，两端 SHA256 相同。耗时约 6.00 秒，含客户端主动停发 1.1 秒。上传期间另发带旧修订号的 wait，约 43 毫秒收到变化响应。完成后撤权，下一次同步被拒绝。此项没有运行模型，也未测量网关极限超时。

## 真机网络、休眠与撤权

同一目标域名、原生 Mac Worker 开启 `-execute`、Linux 独立协议处理器。以下为上海时间。无在途业务操作，Linux 持续计时。用 `scutil --nwi` 采集 IPv4 地址摘要，使用 `pmset` 核实合盖和唤醒。

| 事件 | 两端观测 |
| --- | --- |
| 切网 | 09:57:50 地址摘要变化，09:58:00.921 Linux 收到原设备 sync，与前次同步间隔 13.12 秒，未超过离线期限。09:58:56 主动复查，09:59:10.834 预检通过，名额恢复为 1。 |
| 合盖 | 10:00:38 进入 Clamshell Sleep，10:00:52.372 Linux 观察到名额归零，授权仍有效。10:03:00 唤醒，10:03:03 网络地址恢复，10:03:05.463 收到原设备 sync，10:03:05.476 名额恢复为 1。10:03:26 主动复查，10:03:40.666 再次通过。 |
| 离线撤权 | 另行暂停空闲 Worker 进程。10:04:00.714 Linux 判断离线，随后完成撤权。恢复进程后 10:04:02.061 同步被拒绝并退出。10:04:09.591 用原目录和相同设备指纹重新连接仍被拒绝，退出码 1。 |

切网、整机休眠和受控离线撤权为三个独立场景。名额恢复时间含探针采样误差。切网期间没有主动断开回环连接。未验证执行中整机休眠后自动续跑。

## 结论和清理

**W3b.2 指定组合通过。** 仅覆盖 Linux amd64 个人 Server、Mac arm64 Worker、上述模型和版本、单设备单实例严格交付。前两轮异常仍保留，不能由一次通过推导成功率。多设备、分发包、其他平台及 W3b.1 同账号宿主隔离保持原验收边界。

Mac 的远程启动及受管交付定向测试、`internal/collaboration/workerlink/...`、`cmd/teamx-worker` 测试通过。三轮测试 Issue 已清理，服务与设备进程均退出，Scion 夹具子进程及 PostgreSQL 已停。目标域名临时路由已撤回，逐项核对 Caddy 生效配置与验收前一致，首页返回原有 303。桥接、临时监听、回滚定时器及隔离账号服务已停止，双端临时目录和凭据已清理。Mac、Linux 日常服务均未升级，Linux 日常服务保持原 PID。
