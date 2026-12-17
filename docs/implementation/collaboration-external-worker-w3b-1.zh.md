# W3b.1 本机双进程远程 Codex

2026-12-16，macOS arm64。范围为个人 Space、内置 Scion 代码协作、`lead_review`、一台设备一个执行名额。日常服务不启用此入口。跨机组合留给 W3b.2。

## 启用与使用

1. 在隔离环境准备 Server、设备各自的私有目录、回环 HTTPS 反向代理与证书。代理只转发 `/v1/worker/`，两段都校验证书。保留 Authorization 与 X-Worker-Session，允许长轮询及有界的源码请求，禁止记录凭据和正文。
2. 在设备端指定 `TEAMX_CODEX_BINARY` 和 `TEAMX_CODEX_AUTH`，使用下方命令。仓库标识按平台、实例 URL、项目路径拼接。首次连接时在设备端核对打印出的授权范围和指纹。只读 W3a 授权不能派工。
3. 在 Server 环境设置 `TEAMX_WORKER_ADDR=127.0.0.1:端口`、`TEAMX_WORKER_CERT`、`TEAMX_WORKER_KEY`、`TEAMX_WORKER_REPO` 和 `TEAMX_WORKER_ALLOW`（完整设备指纹），启动 `teamx serve`。账号、Space 取自服务注册。首次授权有效期 24 小时。设备身份保存在设备目录，授权保存在 Space 数据目录的 `worker-grant.json`。在该目录创建 `worker-revoke`，启动或下次请求检查时撤权。移除标记不会恢复已持久化的撤权。
4. 在协作启动卡片选择「远程 Codex」，核对设备、模型和源码去向后确认。Assignment 保存设备指纹。跨 Room 检查未归档成员，归档后释放名额。离线或身份不符时保留原绑定，不切本地。

```sh
# 本次 Mac 的模型网络设置，按本机环境选择
export https_proxy=http://127.0.0.1:7890
teamx-worker connect "https://127.0.0.1:$PROXY_PORT" -execute \
  -state "$DEVICE_DIR" -ca "$CA_FILE" -account "$OWNER_ID" -space "$SPACE_ID" \
  -repo "scion|$INSTANCE_URL|$PROJECT_PATH"
```

## 执行和恢复

- Worker 主动连接并报告原生 Codex 预检结果。wait 通知后同步状态，按操作 ID 领取。控制请求与数据请求分开。复用 W1b 动态工具，把受限协作调用送回 Server 绑定的 CLI 处理器，先校验当前回合输入证明。未另行安装通用远端命令行。平台认证、受管副本、准确提交、发布和验收留在 Server。
- 单次快照最多 8192 个普通文件、单文件 8 MiB、共 32 MiB，增量最多 256 项。校验路径、大小写冲突、可执行位与内容摘要，拒绝符号链接、管理目录和常见敏感文件。使用平台排除信息和变更核对，文件名过滤不能识别任意源码中嵌入的秘密。只向获准设备发送已审查的仓库。
- 在受管工作区锁内核对基线并应用增量，沿用原交付状态机。响应丢失时按同一请求核对，拒绝同号改参。替换连接不能接管旧回合的工具权限。重启丢失活动回调时只核对未决操作，不能确认原目录、运行状态或回执时停止，保留现场，禁止自动重放写入。

## 真实任务与证据

以 `061cef7f09b2` 加开发中工作树构建 standard 归档，SHA256 为 `076b4fc9fa88e119153677b60a2ab9bbeea5c69fcf956b8a10df4067c7c1627e`。使用独立 Worker、Codex 0.178.0 / gpt-6.1-sol、DSH Lead、浏览器、隔离 Scion Core/Hub 和独立验收副本。复用 `TestCodeWorkflowArchiveRealHub` 的 W2c 严格任务，指定 `TEAMX_W3B_WORKER` 为独立二进制路径，开启 `TEAMX_COLLABORATION_P3V=1` 和 `TEAMX_COLLABORATION_M4_MODE=lead_review`。测试代理见 [collaboration_remote_worker.py](../../internal/room/testdata/collaboration_remote_worker.py)。

第一次叠加外层 macOS 沙箱，原生 thread/start 报 -32603。去掉外层沙箱后，第二次设备环境遗漏小写代理变量，预检超时。显式设置上述 https_proxy 的单独预检通过，第三次保留小写代理变量。模型出网代理和 Worker 协议反向代理用途不同，无法将两次失败统一归因于代理。

| 交付 ID | 受管操作 ID | 作者版本前缀 | 合入请求 |
| --- | --- | --- | --- |
| alpha-initial-001 | 96172ec7e18139091d65cf79ea36554d | c1925c3db267 | 要求返工 |
| alpha-rework-001 | a00e69066cba4901af99a8f1a4c32f3d | c1e454859766 | lead-alpha-merge-001 |
| beta-delivery-v1 | aca5860edfea7518750605920be95bd4 | c1f6e549fd3f | lead-beta-merge-001 |
| m4-integration-delivery-01 | 4fd9c5c769ddfb053ac12066255cdf0c | c1bed832cc83 | lead-int-merge-001 |

Worker SHA256 为 `542d79256e8e6396efa2b52c9585f3c26b345093d38144e91fd0cbe8666dd7a7`。真实任务报告通过，流程耗时 839.196 秒，无额外人工干预。Alpha 首次检查失败后在原 Review 返工，Beta 经浏览器答复 BETA 后继续，最后集成。逐项核对作者版本与合入版本的独立验收，传输记录中三个合入请求各写一次。独立拉取最终版本 `c154d1ed0bd11e2e3c40a7d8385ba0859edad84bbf0b05070d6064b9a8fd8495c6`，三项测试通过。

浏览器丢失最终授权响应后沿用原授权。Server 重启保留完成回执。事后对照前后视图、授权文件及成员日志，远程后端和主机一致，三个 Assignment 绑定同一原设备且全部归档，已将这项核对加入驱动。测试 Issue 已清理，进程退出，PostgreSQL 已停，夹具临时凭据已移除。

本地 HTTPS 代理记录 connect、report 各 1 次，wait、sync 各 112 次，operation 44 次，均返回 200。最初两次空闲等待各约 8 秒，按每轮一次等待和一次同步折算约 15 请求/分钟。首次派工从代理收到 wait 响应到收到领取请求约 11.6 ms。均为本次观测。

## 2026-12-16 受控回归和当时未验范围

- Worker、协议与 Server 竞态测试三轮通过。覆盖反向代理丢响应、同号改参、连接替换、重开持久状态、旧会话迟到、设备回执恢复、取消与 1 MiB 上传处理期间撤权。单次夹具测量中取消至执行器退出约 10.1 ms，重开后重连至重复完成核对约 14.4 ms，后者为进程内处理。真实任务未注入这些故障。
- Room 相关竞态测试、受管交付集成测试、协作业务包、Scion、Codex、架构检查和 98 项 Web 测试通过。W3a 只读沙箱与连接检查通过。六目标构建通过，真实执行仅验证本机组合。
- 真实归档构建后又收紧了设备确认、名额、重连核对、撤权、回合退出和原目录恢复检查。这些改动当日仅有组件回归，次日的完整模型复验见下文。
- 真实模型运行使用同一 macOS 账号下独立进程、目录、环境和 Codex 自身命令沙箱。W3a 的只读沙箱证据不能证明执行期间 Worker 进程无法读取同账号 Server 数据。仍需补验执行态系统隔离、实际切网与休眠唤醒、真机执行中强杀重启及大文件传输期间断线。当前不能据此宣告第 7.2 节全部故障场景或跨机部署通过。

## 2026-12-17 加固后复验

基于 `061cef7f09b2` 与当前未提交改动重新构建 macOS arm64 standard 归档（SHA256 `ac9bf92760a24e2f4477eacc5cfddc040e9034eea22c18c9d0426a7ea657e62b`）和独立 Worker（SHA256 `e37d15237d5f435ec29ce8029ba73cddf81232f28527c1cf61bb94944bc9badf`）。沿用本机小写代理环境变量。日常服务未升级。

### 完整交付复验通过

`TestCodeWorkflowArchiveRealHub` 通过（740.20 s，任务流程 699.299 s）。Alpha 在原 Review 返工，Beta 暂停后经浏览器答复 BETA 并继续，最终授权响应丢失后沿用原授权。没有额外人工干预。逐项对照受管操作、作者与合入版本的独立验收回执和 Scion 传输记录，三个合入请求各写入一次。

| 交付 ID | 受管操作 ID | 作者版本前缀 | 合入请求 | 合入版本前缀 |
| --- | --- | --- | --- | --- |
| alpha-initial-001 | 46ead4b6ca2d4dd604983d24b1e60a51 | c1c92105b550 | 要求返工 | 无 |
| alpha-rework-001-delivery | 0428e596395695931309d7664549eb50 | c11773d7460d | alpha-merge-001 | c190c6e070d7 |
| beta-implementation-1 | 185c45a0e2c96ee164951477d1c847e9 | c1687b22ac96 | beta-merge-001 | c1b1af957feb |
| m4-integration-delivery-1 | 4159ccda4b5356121ba7c09fac4734b2 | c15cb7bacb9c | m4-integration-merge-001 | c1d08485cd73 |

独立拉取 main 版本 `c1d08485cd73dee420f4b082a9ef43b84bb02a45d28b39b0de7cc34d7f2aec3f43`，三项测试通过。重启后远程后端、原设备绑定和三个已结清任务的回执均保留。回环代理记录 connect、report 各 1 次，wait、sync 各 96 次，operation 45 次，均为 200。测试 Issue 已清理，进程退出，PostgreSQL 已停，临时凭据已移除。

### 故障注入与隔离

以下测试通过临时 Go overlay 独立运行，未对 Scion 交付任务注入故障。Worker 和协议包竞态测试三轮通过，Room 的远程启动与受管交付竞态测试通过。

- **真实 Worker 和 Codex，受控 HTTPS 服务端。** 中断一次空闲 wait 后观察到新的同步。暂停 Worker 进程超过在线期限后名额变为零，恢复进程后约 51 ms 重新观察到可用名额（50 ms 轮询）。随后派发任务，确认 Codex 已写入工作区文件，在回合中强杀 Worker。重启原设备后，操作 `LPPWQKK3C37MK2OV6BXWU7HJNC` 仍未决，原文件内容保留，源码和输入确认各处理一次。重开授权文件仍有原操作，新任务被拒绝。这里只验证安全停止，未证明可自动续跑未结清的回合。
- **协议服务进程强杀，受控执行器。** 在 CLI 测试写入同步到磁盘后、响应返回前强杀承载正式协议处理器的子进程。首次三轮中有一轮控制同步先取消了旧调用，客户端收到 context canceled。随后固定旧请求先重试、控制同步后到的顺序，三轮均收到 409，原操作收到结束回执，每轮只写一次。从启动替代进程到进程核对完成并退出约 1.02 s。此项未强杀完整 Room 服务。
- **HTTPS 传输。** 8 MiB 随机文件上传读至 256 KiB 时断开，三轮均为两次传输、一次业务处理，内容逐字节一致。另三轮在同一位置暂停接收并取消，上传处理零次，从取消至观察到结束回执分别约 71、61、62 ms（50 ms 轮询）。
- **命令隔离。** 用真实 Codex 的 worker 权限执行命令，可读写自己的工作区，无法读取模拟 Server 数据、平台凭据、受管副本及指向副本的软链接，未继承测试用 Server 环境变量。仅限制一个测试目录的外层 macOS 沙箱仍使 thread/start 返回 -32603。宿主 Worker 及全部子进程的系统隔离仍未验证。进程暂停和回环断链也不能证明整机休眠唤醒或物理切网恢复。

### 真机切网与休眠补验（2026-12-17，上海时间）

使用上面的独立 Worker 和原生 Codex，开启 `-execute`，连接隔离的本机 HTTPS 协议服务。初始预检于 06:13:59 通过。设备空闲，无在途业务操作。临时夹具每秒观察网络地址摘要与采样间隔，在地址变化或长时间停采后主动断开一次回环请求，避免把持续可用的回环连接当作重连证据。

| 事件 | 系统观测 | 恢复核对 |
| --- | --- | --- |
| 手动切网 | 06:14:24 原 IPv4 地址消失，06:14:27 出现不同地址 | 06:14:31 中断回环请求，06:14:57 确认新的 sync 和原生 Codex 预检通过 |
| 合盖休眠 | pmset 记录 06:15:33 Clamshell Sleep，06:17:07 唤醒，共 94 秒 | 06:17:09 中断回环请求，06:17:26 确认新的 sync 和原生 Codex 预检通过 |

两次均沿用同一 Worker 进程和设备指纹，未决操作为空，可用名额恢复为 1。06:17:30 撤销测试授权，名额归零，Worker 收到拒绝后退出。时间包含主动触发复查和模型调用，不代表纯重连延迟。

本轮覆盖真实网络切换、整机休眠和恢复后的模型访问。Server 与 Worker 同机休眠，协议走回环，未覆盖异机 Server 在设备休眠期间持续计时、目标网关断连、离线期间撤权或执行中任务续跑。

### 执行中强杀完整 Room 服务与宿主隔离补验（2026-12-17，上海时间）

**W3b.1 仍未通过。** 本轮核对了上文加固版归档与 Worker 的 SHA256。通过临时 Go overlay 和测试驱动副本，在独立 Scion Core/Hub、DSH Lead、真实浏览器启动卡片和远程 Codex 下复验。未修改运行时代码或日常服务。

**完整服务强杀。** Alpha 领取源码、输入证明返回 200 后，确认操作 `AW5K5XISJFOWMO7O53S4LURRUW` 已领取、设备回执尚未完成。向测试用 `teamx serve` 发送 SIGKILL（退出码 -9），按原 M4 夹具清理服务子进程，保留独立 Worker，以原归档和数据重启服务。

- 重启后先提示等待原设备，随后提示消失。原 Worker 进程、设备绑定、远程后端和 Assignment `0600efeab268b70032e43cf3f9f8a50a` 保留。claim、source、proof 各一次。同号 finish 两次均为 200，符合[相同结果幂等确认](../../internal/collaboration/workerlink/server/work.go)的规则。首次夹具要求 finish 只传输一次，断言失败。复验应分别统计请求次数和业务生效次数。
- 服务端 Pending 清空，Completed 为原操作，设备回执 Done 和 Failed 均为 true。约 9 秒后任务仍为 running。没有 CLI、上传、提交交付、发布或合入记录。此断点只证明中断回合能对账，未覆盖写入返回前强杀或自动续跑。
- **业务结清失败。** 结束协作返回 HTTP 500。`control.json` 中 ended 为 true，`archive-final-cleanup` 仍 pending，回执未完成。执行记录 LocalSettled 为 false，测试 Issue 未全部清理。未重放写入或手工改写状态。测试进程退出，夹具确认 PostgreSQL 停止、临时凭据移除。

用原数据另跑只读诊断，分别核对两处判断。HTTP 500 本身未返回内部错误。

1. [关闭状态下的 Room 结清检查](../../internal/room/runtime_assembly.go)首先停在 DSH Lead。原会话缺少正常停止标记和 `settled.json`，同次系统启动内无法证明旧执行已结清。夹具观察到进程退出不能代替该凭据。
2. 单独核对 Worker，`remote.json` 保留原操作号。绑定原设备和授权记录的 [remoteFactory.CheckReset](../../internal/room/collaboration_remote_backend.go) 通过，[savedFactory](../../internal/room/agent_assembly.go) 创建的离线实例缺少代理，仍返回 `codex.ErrPending`。后续需要让结清路径核对可信的原操作回执，同时保留设备不符、回执缺失时的拒绝。

**宿主隔离。** 另用临时探针在开启 `-execute` 的 Worker 进程内及其子进程尝试读取模拟 Server 数据、平台凭据、受管副本与指向副本的软链接。外层 macOS 沙箱拒绝读取，设备 CA 可读，未继承测试 Server 变量。原生 Codex 0.178.0 预检仍失败，名额为零。独立诊断确认 `thread/start` 加载 AGENTS.md 时，文件系统助手再次调用 `sandbox-exec`，返回 `sandbox_apply: Operation not permitted`（退出码 71，RPC -32603）。尚未证明隔离下能完成真实回合。下一步可用独立系统账号保留 Codex 自身沙箱复验。

### 完整服务强杀后的结清修复与复验（2026-12-17，上海时间）

**远程 Codex 执行中强杀服务，重启后显式结束协作通过。** 本次断点处 DSH Lead 已结束回合。宿主系统隔离仍受阻，W3b.1 尚未整体验收通过。

- macOS 本地 DSH 在正常 `end_turn` 后确认只剩进程组首进程，记录空闲进程组，下一次投递前先持久化清除此证据。在原机器同次启动内，结清检查仍需取得目录锁，并从进程表确认原 PID 和进程组均已消失。此证据只允许结清检查通过，不允许恢复原 ACP 会话。没有空闲证据的在途回合仍按未决处理。
- 关闭的 Room 核对原成员、会话代际、Assignment、设备与授权记录中的 Completed 操作号，一致后清除原会话的未决操作号。设备结束回执不代表交付成功。任务释放、归档和认领结清仍走原业务流程。

复用上文独立 Worker，重新构建 standard 归档（SHA256 `8107d7a166bb356576333f82f576cae2b9a000b8b934ae7ab2d019af816c27fd`）。两轮均在 Alpha 输入证明返回后强杀 `teamx serve`，由夹具清理服务子进程，保持独立 Worker 存活。时间从调用重启流程前计至观察到原操作 Completed，含重启前取证和轮询。

| 操作号 | 对账耗时 | 结果 |
| --- | --- | --- |
| `HPAQXSLOVGAHZ72AVPWVH6YWJA` | 1.12 秒 | 临时驱动完成结清，旧全交付入口预期三次合入，实际零次，外层测试失败 |
| `7RYEMZJMFCMZJ3T6G5NRWTHFQF` | 1.13 秒 | 仓库专用故障场景通过，`TestCodeWorkflowArchiveRealHub` 94.21 秒 |

两轮 claim、source、proof 各一次，原操作 finish 各两次，均返回 200。设备回合记录失败并已结束。Server 的 Pending 和会话 Operation 已清空。结束协作回执完成，任务 released、LocalSettled 为 true，成员 archived。没有 CLI、上传、交付、发布或合入。测试 Issue 已清理，服务与 Worker 退出，PostgreSQL 停止，临时凭据已移除。

复验沿用前文隔离 W2c 配置，设置 `TEAMX_COLLABORATION_M4_RECOVERY=worker-crash`。该模式强杀的是服务进程，要求零次合入。完整交付模式仍要求三次合入。本轮未重跑完整交付，未验证写入途中强杀、自动续跑或 DSH Lead 同时处于执行中的恢复。

DSH、架构边界、Worker 与协议包测试、Room 恢复相关测试及重点竞态测试通过。当前 Mac 没有可直接使用的第二个普通系统账号，独立账号隔离待验。未改动 Mac 或 Linux 日常服务。

### 原目录续作、发布响应丢失与完整回归（2026-12-17，上海时间）

沿用上节 macOS arm64 standard 归档 `8107d7a166bb356576333f82f576cae2b9a000b8b934ae7ab2d019af816c27fd` 和独立 Worker `e37d15237d5f435ec29ce8029ba73cddf81232f28527c1cf61bb94944bc9badf`，三项按顺序执行。前两项用临时测试夹具，未改动运行时。日常服务未升级。

#### 1. 未交付修改在原目录续作通过

真实 Worker、Codex 和受控 HTTPS 服务端，临时 `TestResumeDirty` 通过（67.76 秒）。操作 `4GWXOJZLW27JJW4GHOUO7KHQHJ` 将随机标记写入工作区。该回合收到结束回执、文件尚未交付时强杀 Worker。重启后使用原设备和 Assignment，改用不同基线的操作 `HUFGZNRT5FU2BPWN7X3DYRXWP3` 在确认输入前失败，原文件未变。恢复原基线后，操作 `FMQAEVCCI5MMFT526L2U2EEUA3` 在原 Codex 线程读取并追加内容。核对原路径、文件身份、原标记和追加值，三次获取源码，两次输入确认。

此项验证已结束回合的未交付修改。对仍缺少结束回执的中断回合，保留原未决操作、拒绝新派工的规则不变。

#### 2. 真实发布写入后、响应返回前强杀服务通过

隔离 Scion、浏览器、DSH Lead、真实 Codex 和正式远程接口。临时代理在收到任务分支 `Land` 的成功 gRPC 响应后扣住响应。确认原提交已落盘、发布仍为 pending 且无回执，强杀测试用 `teamx serve` 并按原夹具清理子进程。使用同一归档、原数据和独立 Worker 重启。

- 交付 `alpha-initial-001`，受管提交操作 `1b176a6f21d7eadc7ac67973c9bca7d7`，发布请求 `97a6b6077412712775a17e52b6e86aed`。发布前记录的准确版本与恢复后原请求回执的版本均为 `c1cb7e2ef346642b316f4909cd6882545d57a598841e3fe62b1abcf395eada8058`。
- 传输记录仅一次 Land、一次 GetLandStatus。恢复后原请求为 published，任务暂停，未重放发布。显式结束后，原交付意图和受管提交各一条，任务 released、LocalSettled 为 true，成员 archived，合入零次。测试通过（158.49 秒），Issue 已清理，夹具进程和 PostgreSQL 已停，临时凭据已移除。
- 首次启动尝试中，发起会话的 DSH 助手在创建记录前查 launch-status，遇到身份错误后越出工作目录搜索。已终止搜索和该轮测试，收窄验收启动指令。首次命中发布断点时，夹具在 Room 完成恢复前请求结束，返回 409，该轮测试 Issue 未全部结清。已停用该隔离实例。新实例先观察 Room 非忙和发布回执，再结束，未修改业务状态或放宽断言。

此断点覆盖任务分支发布，未在创建本地提交或 Review 时强杀。发布已生效不等于合入。

#### 3. 修复版完整交付回归通过

使用仓库内 `TestCodeWorkflowArchiveRealHub`，设置 `TEAMX_COLLABORATION_M4_RECOVERY=normal`，未使用 overlay。用时 719.59 秒，其中任务流程 684.028 秒。Alpha 首版独立验收要求修改，在原 Review #1 返工。Beta 暂停后经浏览器答复 BETA 再继续。最终授权响应丢失后保留原授权，无额外人工干预。

| 交付 ID | 受管提交操作 | 作者版本前缀 | 合入请求 | 实际合入版本前缀 |
| --- | --- | --- | --- | --- |
| alpha-initial-204ff2a9 | da6dc3dac94d2e53ae4c470b4b016d52 | c121670933fa | 要求返工 | 无 |
| alpha-v2-204ff2a9 | f6b9bde7e415bd955543a6128b90d1ed | c1c54559881d | merge-alpha-02 | c16ebac3d306 |
| beta-implementation-v1 | ab97fa37da926062b0478a4ee0dc0526 | c12bb447c57e | merge-beta-01 | c1c17c58a60a |
| m4-integration-delivery-1 | c8bf286f8719e0d960853acb4df96638 | c10b88759ed5 | merge-integration-01 | c1ef132be1a4 |

四条受管提交均核对到同版本的发布回执。三次合入各写一次，作者和实际合入版本均有独立验收。独立拉取 main 版本 `c1ef132be1a4fea5cf2617b17c00af91606c35256cb5182cd1ef819f17fc805592`，三项测试通过。重启后保留远程后端、原设备、原授权与完成回执。三个任务均已结清并归档。代理记录 connect、report 各一次，wait、sync 各 95 次，operation 43 次，全部为 200。Issue 已清理，测试进程和 PostgreSQL 已退出，临时凭据已移除。

**本轮三项补验通过。** 当前证据支持同账号、本机双进程、单设备单名额的上述业务路径。执行态宿主隔离、异机网关和跨机恢复不在本轮结论内。启动指令的限制只约束测试任务，不能替代系统隔离。
