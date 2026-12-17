# W3c Worker 候选包和异机验收

2026-12-17，协议 2，各次构建基线及摘要见对应记录。**已完成六目标候选打包，尚未正式发布。** [W3b.2](collaboration-external-worker-w3b-2.zh.md) 的跨机证据对应当时的 arm64 二进制。每个新包需保留自己的验收记录。

## 在另一台 Intel Mac 验证

第一步可独立完成，无需 Linux、Go、Node 或 TeamX 仓库。只把本机 `dist/worker/w3c-darwin-amd64.tar.gz` 和同名 `.sha256` 传给 Intel Mac。通过可信渠道核对摘要。在新目录执行，任一命令失败即停止。

```sh
shasum -a 256 -c w3c-darwin-amd64.tar.gz.sha256 &&
tar -xzf w3c-darwin-amd64.tar.gz &&
cd w3c-darwin-amd64
```

使用 Intel Mac 上自己的 ChatGPT 登录。Worker 在设备上以独立的 `HOME` 和 `CODEX_HOME` 运行 Codex，使用[内置配置](../../builtin/agents/codex/config.toml)和 `gpt-6.1-sol`。日常 Codex 配置的第三方模型不会带入本轮验收。已有下述固定版本时，直接将 `TEAMX_CODEX_BINARY` 指向其原生可执行文件的绝对路径。保留同一包中的同级可执行文件 `codex-code-mode-host`，模型调用工具时会启动它。npm 启动脚本不适用。缺少时可在此目录单独下载，不改变全局版本。

```sh
curl -fL https://registry.npmjs.org/@openai/codex/-/codex-0.178.0-darwin-x64.tgz -o codex.tgz &&
echo 'ca38a599cc6c7b6543ad9c606ec01e4e10318279e84499e842ec1e1bdc7ff45c  codex.tgz' | shasum -a 256 -c - &&
tar -xzf codex.tgz &&
export TEAMX_CODEX_BINARY="$PWD/package/vendor/x86_64-apple-darwin/bin/codex"
```

```sh
export TEAMX_CODEX_AUTH="${CODEX_HOME:-$HOME/.codex}/auth.json"
"$TEAMX_CODEX_BINARY" login status
# 如未登录，先在这台 Mac 执行 "$TEAMX_CODEX_BINARY" login
sh check.sh
```

保留系统版本、两份归档 SHA-256、`darwin/amd64 protocol=2`、三组 PASS 和最终 `local preflight passed`。检查脚本拒绝 Rosetta。覆盖子进程取消与父进程异常退出、锁、文件往返、回执、真实 Codex 初始化、线程恢复和沙箱命令。预检不派发任务。候选包未做 Developer ID 签名和公证，若系统阻止运行，记录具体提示，保留系统保护。登录文件、设备目录、原生会话和访问令牌留在设备上。

### Intel Mac 第一阶段实测通过

设备所有者在 Intel Mac 上运行 `check.sh`，确认 `dev-061cef7f09b2-dirty darwin/amd64 protocol=2` 最终输出 `local preflight passed`。脚本在三组原生测试通过后才执行完整预检。设备端回传的 Worker 归档 SHA-256 与本机构建一致。设备所有者在后续复测中确认系统为 macOS 12.7.6。

首次 `thread/start` 返回 RPC `-32603`。加载 AGENTS.md 时，`sandbox-exec` 在 `execvp()` 再次执行 `~/.local/bin/codex` 时收到 `Operation not permitted`（退出码 71）。将原生文件复制到新目录后，线程探针和旧版预检均通过。第三轮发现旧版预检未检查工具进程，换路径时必须把两个文件一起复制。尚未区分路径、链接或文件属性的影响。后续跨机验收沿用已通过的路径，新终端需重新设置以下变量。

```sh
src="$PWD/package/vendor/x86_64-apple-darwin/bin"
dest=$(mktemp -d "$HOME/teamx-w3c-test.XXXXXXXX")
cp -L "$src/codex" "$src/codex-code-mode-host" "$dest/" &&
export TEAMX_CODEX_BINARY="$dest/codex"
export TEAMX_CODEX_AUTH="${CODEX_HOME:-$HOME/.codex}/auth.json"
```

## 第二步，走真实跨机协作

1. Intel Mac 确认有模型访问、能直连验收网关，并能以 SSH 批处理模式访问隔离 Linux 测试账号。严格任务需要 Command Line Tools 的 Python，先检查 `/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework/Versions/Current/bin/python3 --version`。Scion 夹具可继续留在原机器。
2. Linux 使用本次工作树构建的隔离个人 Server 和测试驱动。旧 Server 会拒绝 Intel 执行。按 [W3b.2 启动顺序](collaboration-external-worker-w3b-2.zh.md#启动顺序) 准备独立 Scion、DSH、浏览器、网关、证书及本轮全新输出目录。保留日常服务。在原环境基础上执行以下命令。

```sh
unset TEAMX_W3B_WORKER
export TEAMX_W3B_WORKER_ARCH=amd64
go test -tags=e2e,collaboration_real ./internal/room -run '^TestCodeWorkflowArchiveRealHub$' -count=1 -timeout=45m -v
```

3. Linux 创建配对请求后 180 秒内，在 Intel Mac 上保持第一步的环境和目录。设好 SSH 别名、对应 Linux 绝对输出路径和 HTTPS 网关源地址。设备目录必须尚不存在。

```sh
export TEAMX_W3B_WORKER="$PWD/teamx-worker-darwin-amd64/teamx-worker"
python3 worker-w3b2.py "$SSH_HOST" "$LINUX_OUTPUT" "$GATEWAY" "$(mktemp -d)/device"
```

4. Worker 走 HTTPS，SSH 只传测试配对、精简证据和退出确认。核对 Linux 测试实际 PASS、`gateway_worker` 的系统架构和 Codex 版本、原生输入证明、问答与返工、无重复提交、作者与实际合入版本的独立验收、归档、结清、撤权和两端退出。若有未决操作保留原目录，先核对再重试。撤回临时路由并核对日常服务。仅将实际通过的归档摘要、Server 版本和设备组合列入发布记录。

### Intel Mac 跨机实测记录

2026-12-17，隔离 Linux amd64 个人 Server、真实 HTTPS 网关、Intel Mac 单实例。基于 `061cef7f09b2` 和本轮工作树快照。Linux standard 归档通过完整冒烟和 SHA-256 校验，隔离账号成功启动 Chromium 149。Intel Mac 回传 Command Line Tools Python 3.12.10。

| 产物 | SHA-256 |
| --- | --- |
| Linux standard 归档 | `fcd26ab971c5f01eddddf70df40a62d7b7fe91a578ffcb9dbe26014953c4574c` |
| 前两轮 Intel Mac Worker 归档 | `862f5e527d90820d0ed6c74bce2fd2864497ed85688bab945d3918b75b0c1076` |
| 前两轮 Intel Mac Worker 二进制，清单与本机复建一致 | `4996f860cf2409d9d7d4eda868163b9f5e3b4fbe6b5beec156e5c344d6361cc3` |

第一轮未通过。设备已完成配对，网关 connect、report 均为 200，间隔 36 秒。服务端记录 `amd64`、Codex 0.178.0、`gpt-6.1-sol` 和 `Failure=preflight`。未创建协作 Room，未派工。测试耗时 107.46 秒。已确认撤权、Worker 退出、隔离 Server 退出码 0、测试 Issue 清理及网关配置恢复。仅凭间隔无法确定预检失败原因。

第二轮沿用同一组构建，配对成功，约 36 秒后再次预检失败，测试耗时 102.61 秒。设备端记录恢复阶段 `context deadline exceeded`。无 Room 和派工，撤权、退出、测试 Issue 清理及网关恢复均确认。

**预检耗时复核。** Intel Mac 去掉 `http_proxy` 和 `HTTP_PROXY`、保留 HTTPS 代理后，本地原包预检耗时 32.404 秒并通过。独立计时探针仅延长观察时间，首次账号读取用时 7.23 秒，初始回合在第 22.33 秒完成。第二个进程的账号读取用时 12.86 秒，在第 35.32 秒完成，已超过原有共用 35 秒的期限。实际恢复线程只用 0.09 秒，第 35.44 秒完成沙箱命令。该次观测解释了共用期限的风险，无法还原前两轮每个调用的耗时。

**复测变更。** 独立 Worker 初始化和恢复各限 35 秒，均受上游取消约束。服务机本地同步启动仍限总计 35 秒。保留账号、模型、线程、沙箱命令和进程退出检查。跨机驱动为两个阶段另留原有 20 秒连接与上报时间。arm64 上通过临时 Go overlay 在第二次启动后注入相同的 28 秒等待，原版 35.58 秒超时，分阶段版 44.95 秒通过。无注入的新 arm64 归档预检耗时 14.17 秒。

第三轮使用分阶段预检的 Worker 归档 `577cdc52cd44652f4f359bff206097db8443894089a69569bef6a5a0dc01dd03`。连接至上报 36.12 秒，预检通过。Alpha 两次领取均取得源码并核对原生输入回执，未收到协作 CLI 请求或上传。设备模型回报缺少同目录的 `codex-code-mode-host`，停在 `needs_attention`。确认两次操作结束且无交付后中断驱动，由原清理流程结清，测试共 299.38 秒。已核对测试 Issue 清理、撤权、两端退出和网关恢复。

**工具进程检查。** 新版按架构核验同目录 `codex` 和 `codex-code-mode-host` 的执行位与 SHA-256。Intel 版工具进程来自上述 0.178.0 包，摘要为 `94172f0e01acb246e85108651dbfc929f975a39e973a8bce18bb8790dfd3a952`。本机 arm64 单独复制主程序时预检明确拒绝，完整安装预检 15.43 秒通过。

第四轮使用带工具进程检查的 Intel 归档 `601047b671b4eac0b2db928eac8c1c390464b002b5c58f74372de727be54c2c5`，预检 45.15 秒通过。Alpha 测试通过，但上传返回 `snapshot identity mismatch`，没有提交交付或发布。同步持续正常，校准时钟后上传与 Scion 续期记录接近，缺少当时的准入快照，未能确定唯一原因。确认无未决写入后中断驱动，370.91 秒结束，已清理 Issue、撤权、退出并恢复网关。

**服务端续期与上传。** 已复现续期意图持久化后、结果保存前，执行暂时不可用的窗口。远程操作等待当前心跳结束后检查最新授权，取消、暂停或撤销编辑权限均拒绝执行。没有重放上传。执行授权不可用和真实身份不匹配分别报告。

第五轮换用含续期修复的隔离 Linux standard 包 `39e206046638d7e2afc22b67ddf4028ebdd396ad38194b852ed09a7fa4892cac`，已通过完整冒烟和摘要检查。Intel 端沿用第四轮文件并逐一核验摘要。连接后 32.51 秒上报预检失败，设备回报 `account/read` 的 `workspace routing discovery timed out`，同进程重读一次仍超时。尚未创建任务，已撤权、退出并恢复网关。

第六轮沿用第五轮两端归档，30.80 秒通过设备预检。Alpha、Beta 均上传成功，各保存一次提交、发布和 Review，Beta 经原浏览器暂停、答复和继续。Lead 按子任务的 `ALPHA` 通过初版并合入，遗漏 Epic 要求的 `ALPHA_V2` 独立失败检查和原 Review 返工，严格验收失败。隔离夹具凭据到期后，按原测试身份续发并核对 Beta 原责任，未决续期清除，已暂停。确认无未决写入后中断驱动，737.31 秒结束，已清理 Issue、撤权、退出并恢复网关。

**复测调整。** 交付提醒和验收提示明确核对 `collaboration overview` 中子任务及适用的 Epic 要求。保持原任务、独立失败检查、原 Review 返工和合入断言。跨轮复用隔离夹具时注意测试凭据的 1 小时有效期。

第七轮的 Linux standard 包 `1c2bdbb5223429382912f9a5f4d45c52d99b6f5658938168754d2c1c9034568d` 已通过完整冒烟及摘要检查。等待窗口内未接入 Intel Mac，没有启动本轮任务。已移除临时环境及凭据，核对原网关配置和日常服务进程。下次按第二步重新准备环境，核实 Intel macOS 版本，复用第四轮 Intel 归档，重新验证全链路。旧临时启动命令已失效。

### Intel Mac 完整链路复测

2026-12-17，设备所有者确认 macOS 12.7.6。启动脚本检查原生 x86_64、排除 Rosetta，核验第四轮 Worker 归档及二进制（SHA-256 `36225a44d85a61293b788c1c3697305695e06d58f0e9c73d1893ea5f3acc7258`）、Codex 和工具进程。服务端确认 `darwin/amd64`、单实例、Codex 0.178.0、`gpt-6.1-sol`。Ubuntu 22.04.5 amd64 隔离个人 Server 使用 `061cef7f09b2` 加本轮工作树快照，standard 归档 SHA-256 为 `e22ffc91ebbbad702f311f771594484cfb7bfe71984f3ae85d9e3f4f056d31c2`，完整冒烟和摘要校验通过。使用 Chromium 149、DSH Lead、独立 Scion 仓库和 HTTPS 网关。

首次等待脚本误识别自身进程，提前启动配对，181.32 秒后因缺少设备指纹失败。没有 Worker 请求和派工，测试 Issue 已清理。排除等待进程自身后，在新目录接入 Intel Mac。

| 交付 ID | 受管提交操作 ID | 作者版本前缀 | Review | 合入请求 | 实际合入版本前缀 |
| --- | --- | --- | --- | --- | --- |
| alpha-initial-e31d996d | 4e89e87f71d251a33c31949cd2d61aef | c1829aa3484c | #1 | 要求返工 | 无 |
| alpha-v2-e31d996d | ab589ab9375ffda6d5afa8926e8e8e21 | c10c890c6c2c | #1 | alpha-v2-merge-1 | c19972875c6f |
| beta-delivery-v1 | 21251a611587628578e98bec19dd6928 | c18abdcd0daf | #2 | beta-merge-v1 | c146c2f9b953 |
| m4-integration-58ed12a9-v1 | ba45cc4c309df9db75e9d74b19eb84d9 | c170166e6b5c | #3 | m4-integration-merge-v1 | c191a5ec5aca |

**`TestCodeWorkflowArchiveRealHub` 通过**，耗时 993.64 秒，任务流程 942.552 秒。使用 `lead_review`，无额外人工干预。

- Alpha 初版自测通过，独立检查发现不满足 Epic 的 `ALPHA_V2`。Lead 正式要求返工。原 Assignment、基线、作者和 Review 不变，新交付明确替代初版。Beta 在浏览器暂停、答复 `BETA` 后继续。
- 网关记录 5 次领取、5 次源码获取、5 份原生输入证明和 4 次上传，均返回 200。四次受管提交逐一对应同版本发布回执。三次合入均核对了准确作者版本和实际合入版本的独立验收，最终集成使用两个子任务的实际合入版本。
- 浏览器完成最终授权。独立拉取 `main` 的 `c191a5ec5acad0042f23f0dc8bbe4c6a520f1fd0cd4e73245b938c05533b080c97`，Alpha、Beta 和集成测试全部通过。模拟授权响应丢失后，重启保留原授权、远程设备和完成回执。三个任务均已结清并归档。
- 测试 Issue 已清理，已核对撤权标记、设备退出确认和隔离服务退出码 0。夹具子进程及 PostgreSQL 已停止，临时路由撤回后网关配置与原配置一致，Linux 日常服务 PID 不变。

## Apple Silicon Mac 当前候选包跨机验收

2026-12-17，macOS 15.7.4 arm64，协议 2，Codex 0.178.0 / `gpt-6.1-sol`。从 `dist/worker/w3c-candidates/` 取出分发包，校验归档、解压并核对清单中的二进制摘要，运行 `version` 和 `doctor` 后直接用该文件配对。当前工作树复建的 Worker 摘要不同，本轮结论仅适用于下表产物。复验沿用第二步，设 `TEAMX_W3B_WORKER_ARCH=arm64`，Mac 端使用仓库里的 [配对脚本](../../scripts/worker-w3b2.py)。

| 产物 | SHA-256 |
| --- | --- |
| teamx-worker-darwin-arm64.tar.gz | `5dced5d441a2fff81bb3151248a45d88668878c62171d9aec71b92258d529162` |
| 解压后的 teamx-worker | `4a998f0544a1f8dbbf145e02df500b458aa64ff8df6ac7d1f5e14189ec81f28e` |
| Linux amd64 standard，`061cef7f09b2` 加本轮工作树快照 | `8fb951055fb12663ae967de9caa682f60f6dee986e00deaccb6456816b2bb705` |

Ubuntu 22.04.5 隔离个人 Server 通过完整冒烟和归档校验。使用真实 HTTPS 网关、独立 Scion 仓库、DSH Lead、Chromium 149 和单设备单实例 `lead_review`。**`TestCodeWorkflowArchiveRealHub` 通过**，耗时 876.49 秒，任务流程 848.964 秒，无额外人工干预。

| 交付 ID | 受管提交操作 ID | 作者版本前缀 | Review | 合入请求 | 实际合入版本前缀 |
| --- | --- | --- | --- | --- | --- |
| alpha-initial-8a12f5d5 | d8f0d064f983b49f22e9289f38f5a4d2 | c1bf8f2dd3b6 | #1 | 要求返工 | 无 |
| alpha-v2-8a12f5d5 | bcf98933a035354ea18519f67c8580ae | c1b0d76ee208 | #1 | alpha-merge-v1 | c101482ee57a |
| beta-delivery-v1 | 202f182439c00bb2cbc7a88b0a6c86aa | c13eef65d738 | #2 | beta-merge-v1 | c11771ac32bb |
| m4-integration-delivery-1 | a786b1a5ec76ca59d223d70910e5d4c2 | c19b31dbbb7b | #3 | m4-integration-merge-v1 | c15d19c24ea6 |

- 网关记录的 285 次请求均返回 200，包括各 5 次领取、源码获取、原生输入证明和 4 次上传。四次受管提交与发布、交付版本逐一匹配。Scion 传输记录确认每个合入请求只写一次。
- Alpha 初版自测通过，独立检查失败后正式返工。修订版保留原 Assignment、基线、作者与 Review，明确替代初版。Beta 通过浏览器暂停、答复 `BETA` 后继续。三项任务均独立验收作者版本和实际合入版本，集成输入与两项依赖的实际合入版本一致。
- 浏览器最终授权后模拟响应丢失。独立拉取 main 的 `c15d19c24ea6bc61dfe9e613e104f1e7cd97a2725fa496a78ba3c334d2fa79afdb`，三项测试通过。重启保留原授权、远程设备和完成回执，三个任务均结清并归档。
- 已核对测试 Issue 清理、撤权标记、Worker 退出确认、隔离 Server 退出码 0，以及夹具子进程、PostgreSQL 和凭据清理。Linux 测试日志已写入 PASS，测试进程退出后启动用 SSH 连接仍未关闭，手动结束该连接。已移除临时环境，网关配置恢复原样，Linux 日常服务 PID 不变。

## Linux amd64 原生验收

2026-12-17，Ubuntu 22.04.5 x86_64，内核 5.15.0-101-generic，bubblewrap 0.6.1，Python 3.10.12。使用独立普通账号，基于 `061cef7f09b2` 加当前工作树，协议 2。仅为独立 Worker 增加 Linux amd64 单实例候选，服务机本地 Codex 范围不变。

| 产物 | SHA-256 |
| --- | --- |
| w3c-linux-amd64.tar.gz | `617f36c9bc0b73e67bbea7bfc063e1d1e980df841212e64fa07a227e2af5ef59` |
| teamx-worker-linux-amd64.tar.gz | `7d12cfa6b0c0676c6e6820ee63a4ce9730bfba1cfc4f03415978a7b3e7cb1fcf` |
| 解压后的 teamx-worker | `9b570befd4570b71eb3368889be08490409f209ad3331af3ff7a326643e3657b` |

- 两层归档校验、解压、版本和三组原生测试通过。覆盖进程组取消、父进程异常退出后检测存活工具、会话锁、路径与文件往返、原操作回执和未结清拒绝恢复。另测同设备第二个执行进程被拒绝，首个进程收到 SIGTERM 后退出码 0。
- 真实 Codex 0.178.0 app-server 在测试凭据下执行沙箱命令，无模型调用。首次在 /tmp 下无法创建助手，迁至普通目录后仍无法在沙箱内执行主文件。改用私有 TMPDIR 并只读授权已核验的主文件后，临时目录内也通过。两种权限均可运行 Python，无法读外部凭据夹具、指向夹具的链接和原生 auth.json，网络探针受拒。接收阶段禁止写工作区，执行阶段允许写入。
- 用独立 teamx worker-server 和解压的 Worker 运行 [回环 HTTPS 检查](../../scripts/worker-w3a.py)，使用格式有效的虚构登录夹具，只检查运行时。验证平台凭据和受管副本隔离、连接替换、通知丢失后重启对账、撤权退出和重连被拒。另在原生 Linux 上通过 workerlink/server 测试，覆盖执行响应丢失、取消、重启后重复完成和上传中撤权。
- **未通过完整预检及跨机协作。** 原生机没有本地 ChatGPT 登录，doctor 返回 `local Codex ChatGPT login unavailable`，直连模型站点超时。未复制 Mac 登录，未派工。已清理临时账号和目录，Linux 日常服务 PID 未变。
- Mac arm64 的 Docker Desktop 重启后，Ubuntu 24.04.5 amd64 模拟容器可运行 Codex 版本检查和进程测试。默认容器拒绝创建命名空间。仅用夹具放开外层 seccomp 做诊断后，Codex 内层 seccomp 安装返回 ENOSYS。未挂载真实凭据，未绕过 Codex 沙箱。此环境不能完成本轮验收。

### Linux amd64 续验

构建端运行 `sh scripts/worker-w3c.sh linux-amd64`。将 dist/worker 下的验收包及同名 .sha256 交给独立的原生 Linux amd64 设备，核对可信摘要。使用有模型访问、支持用户命名空间和 seccomp 的普通账号，在新目录执行以下命令。保留 Codex 同包工具及资源目录。

```sh
set -e
sha256sum -c w3c-linux-amd64.tar.gz.sha256
tar xzf w3c-linux-amd64.tar.gz
cd w3c-linux-amd64
curl -fL https://registry.npmjs.org/@openai/codex/-/codex-0.178.0-linux-x64.tgz -o codex.tgz
echo '8e5bdc15a331b143e1c35863af855f29c1d420d97d5548906aa412a0ba3058ef  codex.tgz' | sha256sum -c -
tar xzf codex.tgz
export TEAMX_CODEX_BINARY="$PWD/package/vendor/x86_64-unknown-linux-musl/bin/codex"
export TEAMX_CODEX_AUTH="${CODEX_HOME:-$HOME/.codex}/auth.json"
"$TEAMX_CODEX_BINARY" login status
sh check.sh
```

确认最终输出 `local preflight passed`，包括真实模型回合和第二进程恢复线程。按上文第二步准备隔离 Linux Server 和真实网关，服务端同时设置 `TEAMX_W3B_WORKER_OS=linux` 和 `TEAMX_W3B_WORKER_ARCH=amd64`。Worker 端设置 `TEAMX_W3B_WORKER="$PWD/teamx-worker-linux-amd64/teamx-worker"` 并导出，沿用同一配对命令。任务指定 /usr/bin/python3。仍需 TestCodeWorkflowArchiveRealHub 通过，核对原生输入、浏览器问答、原 Review 返工、实际合入版本独立验收、集成、重启、归档、撤权和退出后才能标记可用。

## Linux arm64 离线验收

2026-12-17，基于 `04f16c821fd2` 和本轮工作树。Docker Desktop 的 Linux arm64 虚拟机中运行原生 Debian 12 aarch64 容器，内核 6.12.54-linuxkit，Python 3.11.2，Codex 0.178.0。独立 Worker 与 Linux amd64 共用进程、锁、沙箱和恢复逻辑，单设备限一个实例。

| 产物 | SHA-256 |
| --- | --- |
| w3c-linux-arm64.tar.gz | `eb823bba66fcc724404e446f0a785b16e6110d03f633fcf4f32c8fed64e6cd11` |
| teamx-worker-linux-arm64.tar.gz | `74429aa3f841c02afc914376bc13da444af243ae1a771fececaf61d1c61ad577` |
| 解压后的 teamx-worker | `5d3cf106a32ff67cd81b2e1cf07115c3568896e5ba7740a84db102884875e423` |

容器以普通用户运行，使用 `--init --network none --cap-drop ALL --security-opt seccomp=unconfined`，只读挂载测试材料。为创建用户命名空间放开了该容器的外层 seccomp，保留 Codex 内层沙箱。未挂载真实登录文件，未调用模型。

- 两层归档校验、版本和三组原生测试通过。真实 app-server 使用虚构凭据，接收阶段只读、工作阶段可写，均无法读取外部凭据、越界链接和原生登录文件，网络探针受拒。进程组取消、父进程异常退出、锁、文件往返及未结清回执检查通过。另测拒绝双实例和同目录第二进程，首进程 SIGTERM 退出码 0。
- [回环 HTTPS 检查](../../scripts/worker-w3a.py)首次因精简环境找不到随包的 bwrap 停止。改为启动前从 PATH 解析后通过。覆盖服务端私有文件隔离、只读配对、连接替换、重启对账、撤权退出及拒绝重连。原生 workerlink/server 测试通过，覆盖响应丢失、取消、重复完成及上传中撤权。
- 本机六目标打包、Worker、Codex、workerlink 和架构 race 测试、Room 远程协作定向测试通过。尚未验证真实模型线程恢复及跨机完整协作。未发布，未更新日常服务。

### 离线复验

构建端运行 `sh scripts/worker-w3c.sh linux-arm64`。将验收包及同名 .sha256 传到支持用户命名空间和 seccomp 的 Linux arm64 设备，核对可信摘要。使用普通账号在新目录执行，准备好文件后可断网运行最后一步。

```sh
set -e
sha256sum -c w3c-linux-arm64.tar.gz.sha256
tar xzf w3c-linux-arm64.tar.gz
cd w3c-linux-arm64
curl -fL https://registry.npmjs.org/@openai/codex/-/codex-0.178.0-linux-arm64.tgz -o codex.tgz
echo '634b235ced4f217344ba3a3a3d6ed21decdf41c87e9a0f59477ae87c9335950d  codex.tgz' | sha256sum -c -
tar xzf codex.tgz
export TEAMX_CODEX_BINARY="$PWD/package/vendor/aarch64-unknown-linux-musl/bin/codex"
sh check.sh --offline
```

新版两种 Linux 验收包都支持 `--offline`，只运行版本及三组测试，回环 HTTPS 和服务端测试另跑。后续若做真实跨机验收，沿用 Linux amd64 续验流程，服务端指定 `TEAMX_W3B_WORKER_OS=linux` 和 `TEAMX_W3B_WORKER_ARCH=arm64`，设备端选用 arm64 包。

## 构建与当前证据

`node scripts/package-worker.mjs` 构建全部目标，参数可指定单个目标。独立 [CI](../../.github/workflows/worker.yml) 读取同一矩阵，仅生成候选文件。每项执行禁用 CGO 的依赖检查、构建、归档、解压和摘要比对。分发包只含 Worker、说明和清单，清单记录版本、协议、目标、二进制摘要、限制及已验组合。另用 `scripts/worker-w3c.sh amd64` 或 `arm64` 重建 Mac 验收包，内含同次构建的分发包和独立测试程序。重打包后重新核验摘要。

| Worker | 本轮证据 | 限制 |
| --- | --- | --- |
| macOS 15.7.4 arm64 | 解压、原生测试、Codex 0.178.0 / gpt-6.1-sol 预检、回环 HTTPS 沙箱隔离、配对、替换连接、重启、撤权与退出。当前候选包跨机问答、返工、集成、独立验收和结清通过 | 仅上述 arm64 候选包与对应 Linux amd64 个人 Server、Scion 严格模式、单设备单实例 |
| macOS 12.7.6 amd64 | 原生测试、Codex 0.178.0 / gpt-6.1-sol 预检、跨机问答、原 Review 返工、最终集成、重启和结清通过 | 仅上述候选包与 Linux amd64 个人 Server、Scion 严格模式、单设备单实例 |
| Linux amd64 | 原生进程、沙箱、回执和回环 HTTPS 恢复通过 | 单实例候选，缺少真实登录、模型线程恢复和完整跨机协作证据 |
| Linux arm64 | 原生容器进程、沙箱、回执和回环 HTTPS 恢复通过 | 单实例候选，缺少真实登录、模型线程恢复和完整跨机协作证据 |
| Windows amd64、arm64 | 两项均通过 ZIP 构建与归档检查 | 原生进程树、权限、路径及恢复待实现验证，Codex 执行关闭 |

本机通过 Worker、workerlink、Codex 的 race 测试，架构检查和 Room 远程协作定向测试。CI 未在线运行。未更新 Mac 或 Linux 日常服务。
