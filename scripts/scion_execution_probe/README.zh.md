# Scion 命令执行短验证

对应[方案 R0](../../docs/MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md)。这是独立实验，不注册到 TeamX、不实现正式 Runner，也不修改 DSH supervisor。保留[2026-11-30 旧组合失败记录](../../docs/implementation/scion-execution-r0.zh.md)，新组合结果另见[2026-12-10 复验](../../docs/implementation/scion-execution-r0-20261210.zh.md)。

`run.py` 要求 Linux amd64、普通 UID、空 capabilities、no-new-privileges、新建的物理测试目录，以及受保护的只读 standard release 和源码快照。按当前 `scn.lock.json`、`dependencies.lock.json`、SRT runtime／npm lock 核对版本、原生 scn 摘要及完整宿主 helper 组合；按受保护的归档 inventory 核对 Node、wrapper 和 SRT 文件。源码快照、探针、基线程序与程序祖先不能由测试 UID 修改。归档本身应先由操作者核对摘要和原打包验收回执。

不会安装依赖、读取真实平台凭据、访问现有 Space 或操作服务。网络只使用临时 gRPC／TLS fixture；`r0-scion.execution.invalid`、`r0-hub.execution.invalid` 只在实验代理内解析到各自的 loopback fixture。它们不是宿主 DNS 或 hosts 配置。

- `fixture.mjs`：最小 gRPC 响应、合成身份／凭据、空仓库，Core／Hub 使用独立 TLS 端口；另有 native CONNECT 对照。不保存请求正文或认证头。
- `baseline/main.go`：直接调用现有 `scion.Prepare`／`tool.Process`，交替测量 wrapper、native Prepare、单次 native 业务命令。只记录 version／whoami／business 调用类别，另测 Go WalkDir／Info 成本。
- `supervisor.mjs`：通过固定 SRT 运行普通命令，配置／结果分别使用 fd 3／4，子命令仅继承 stdin／stdout／stderr。透传 SRT 最终产生的 HTTP(S) 代理，清除宿主 SCION_PROXY、ALL_PROXY 和秘密环境。只观察真实 SRT HTTP server 的 CONNECT 事件，不修改其请求处理、授权或传输。
- `run.py`：串行验证退出／字节流、取消／后代、基础文件／proc／FD／环境拒绝、TLS／错误 CA、代理失败、未授权域名、loopback／大小写 NO_PROXY 旁路拒绝和预建 clone 目标。每项分别记录 CONNECT 与 fixture 请求增量，native 对照代理和实际 SRT 代理分别计数。按启动时间观察后代，超时只终止本次已观察进程；触发外层强制清理即失败。

预算包含两种实验：现有 Prepare／Process 整体置于 SRT，用于保持原调用语义和计数；实际 wrapper 的 version、whoami、repo ls 分别进入独立 SRT，用于测量逐条启停及自检成本。后者记录 version＋whoami 的 8 秒核验预算及业务总耗时，前者不能替代正式逐调用后端。TLS Core whoami 与 Hub Review 列表单列计时，全部使用成功认证请求。首次样本不代表清空磁盘缓存。

先在仓库构建基线程序：

```sh
GOOS=linux GOARCH=amd64 go build \
  -o /tmp/scion-r0-baseline ./scripts/scion_execution_probe/baseline
```

将探针、当前锁文件和相关源码复制为管理员保护的快照，例如 `/srv/teamx-r0/source/`，保持仓库相对路径；基线放到 `source/scripts/scion_execution_probe/baseline/probe`。单独创建由测试账号拥有的 `runs/`（0700）。只读 release 可以来自独立解包的、已核对摘要且通过 full smoke 的 standard 归档，不要求安装或切换日常服务。不要修改既有服务目录权限。

以管理员身份降权执行；`RELEASE` 是已核实的物理 release，`teamx` 替换为普通测试账号：

```sh
nice -n 15 setpriv \
  --reuid=teamx --regid=teamx --clear-groups \
  --bounding-set=-all --inh-caps=-all --ambient-caps=-all --no-new-privs \
  /usr/bin/python3 /srv/teamx-r0/source/scripts/scion_execution_probe/run.py \
  --release "$RELEASE" \
  --work /srv/teamx-r0/runs/run-01 \
  --baseline /srv/teamx-r0/source/scripts/scion_execution_probe/baseline/probe \
  --source /srv/teamx-r0/source
```

`--work` 必须不存在，拒绝覆盖旧证据。结束后生成 `report.json`，删除临时 TLS 私钥及合成凭据。日志／JSON 依仓库约定留在本地。取回报告、核对源码／产物摘要、确认本次进程和监听已结清并对照服务状态后，删除本次新建目录。

退出 0／`status=compatible` 表示本探针可行性检查通过；8 秒预算单独报告，只有重复开销问题可按方案交 R1b，严重超时不能豁免。退出 1／`status=incompatible` 或未完成报告须逐项处理，不能作为产品可用证明。

该原型没有正式账号成功表、路径／挂载完整准入、HTTP 流式反压、Workspace tracker 或故障恢复。空仓库 clone 的 `base=null` 只证明目录兼容，正式非空仓库留到 R2。普通命令自身收到信号时，外层 shell 可能将其折算为 128+signal；R1a 仍需可信的原生终止状态通道与正式调用完整结清。R0 不开放产品能力或 Linux 协作。

## R1b 正式路径预算入口

[TestScionCommandBudget](../../internal/room/scion_command_budget_linux_real_test.go)复用 R1a 的正式装配，显式运行时才测量工具 CLI／HTTP、账号 HTTP、通知、服务私有 CLI／REST 和身份核验。每条路径首次加连续五次，逐项断言 version／whoami 次数、8 秒核验及 15 秒查询预算、Call 与私有材料结清；`R1B` JSON 日志包含整次调用、内部核验和业务命令耗时，各命令计时包含 SRT 启动及清理。

沿 R1a 在独立、受保护的 release 中放入本次源码构建的 `teamx`／`teamx-scion`，从宿主 `/usr/bin/true` 复制只读的 `bin/r1b-true` 并记录摘要，用于单独测量 SRT 启停底噪。将临时 CA 放在受保护的 `bin/test-ca.pem`，其私钥仅保存在测试 UID 的 0700 work 目录。证书须具有 `r1a1.localhost`／`localhost` SAN 和服务端用途。新增文件均在调用 `command_config` 生成受管描述符之前放好。

```sh
GOOS=linux GOARCH=amd64 go test -c -tags=integration \
  -o /tmp/room-budget.test ./internal/room
```

在 Linux 源码快照的 `internal/room` 目录下，以普通 UID、空 capabilities、no-new-privileges 和低优先级启动该二进制，设置以下环境：

| 环境变量 | 内容 |
| --- | --- |
| `TEAMX_COMMAND_TEST_CONFIG` | `command_config RELEASE RELEASE/bin PRIVATE_TEST_ROOT` 生成的描述符 |
| `TEAMX_COMMAND_TEST_HELPER` | `RELEASE/bin/teamx` |
| `TEAMX_COMMAND_TEST_SCION_BIN` | `RELEASE/bin` |
| `TEAMX_COMMAND_TEST_CERT` | `RELEASE/bin/test-ca.pem` |
| `TEAMX_COMMAND_TEST_KEY` | work 目录内的临时 TLS 私钥 |
| `TMPDIR` | 测试 UID 拥有的独立 0700 work 目录 |

测试参数为 `-test.run='^TestScionCommandBudget$' -test.v -test.timeout=210s`，外层超时可设 240 秒。缺少描述符会跳过，不能算作验收通过。并发上限为四：fixture 的 Review 读取延迟七秒，在业务请求到达后启动工具、账号和服务 REST，断言三者均在原预算内、慢通知仍在途时完成。默认 fixture 不延迟；只支持测试目录中 `delay-reviews-ms` 的 0–7000 毫秒显式值。

全部账号与远端响应均为合成数据，服务私有 CLI 测量走原 Call／Execute 接缝的仓库读取，没有创建真实 claim。真实任务适配与续租的组合证据沿用 R1a 定向测试；本入口不证明 R2 clone 或 R4 实际 worker 负载。取回日志、核对输入及服务连续性、确认本次进程退出后，删除本次目录和私钥；不得变更既有服务或 Space。

## R2.1 Workspace 与准备恢复入口

沿上面的独立 release／临时 CA／普通 UID 装配，另将 `command_workload.py` 复制为受保护的 `RELEASE/bin/r21-workload`，设置 `TEAMX_COMMAND_TEST_WORKLOAD` 指向它。须在生成 `command_config` 之前放好全部受保护材料。分别交叉编译 Room 的 integration 测试和 SRT 测试：

```sh
GOOS=linux GOARCH=amd64 go test -c -tags=integration -o /tmp/room-workspace.test ./internal/room
GOOS=linux GOARCH=amd64 go test -c -o /tmp/srt-workspace.test ./internal/agent/srt
```

在 Linux 源码快照的 `internal/room` 目录运行 `room-workspace.test -test.run='^TestScionWorkspaceSRTPreparation$' -test.v -test.timeout=210s`。测试显式注入候选 Workspace 能力，调用正式 apply／retry 和原后台准备，覆盖失败现场、正常管理器重启、显式重试、取消与可信运行记录、三成员 clone／status、同伴与控制面文件拒绝和离线 revisit。模型组件使用现有受控替身；不调用真实模型或真实平台写入。

`fixture.mjs` 默认仍是原来的空仓库；只有该入口创建 `workspace-nonempty` 时才返回 `user/fixture/repo`、合成 changeset 和具有正确 BLAKE3 摘要的 tree／blob。实际锁定 scn 必须经真实 SRT 下载并写出非空工作副本，不能用手工目录替代。它证明执行与准备合同，不证明真实 Scion 服务或完整开发闭环。

运行 `srt-workspace.test -test.run='^TestCommandSRTPreparationRecovery$' -test.v -test.timeout=90s` 验证调用方在 running 持久化后直接退出：reaper 继续结清，新进程核对回执；仍在运行、回执损坏或临时根权限失效均拒绝。`TEAMX_COMMAND_RECOVERY_ROOT` 是该用例的内部子进程标记，操作者不要设置。另运行原 `TestCommandSRTContract` 回归退出／signal、取消／反压、后代、FD 和双 Space 合同。

原 CLI／账号／通知消费者可用同一 Room 二进制的 `TestScionCommandFormalToolRead` 复核。所有入口缺少 `TEAMX_COMMAND_TEST_CONFIG` 会跳过；跳过不能算通过。结果与源码／产物摘要见 [R2.1 记录](../../docs/implementation/scion-execution-r21.zh.md)，结束后按原规则取回证据、清理本次测试树并核对日常服务未改变。

## R3 首批组合与故障入口

[R3 记录](../../docs/implementation/scion-execution-r3.zh.md)区分真实 SRT 故障、合成副作用、正式多用户装配、真实平台／模型与浏览器结果。继续使用上述受保护 release、普通 UID、空 capabilities、no-new-privileges 和独立有界 unit；禁止在日常服务单元内强杀进程。`command_workload.py` 可用任意受保护文件名安装，统一由 `TEAMX_COMMAND_TEST_WORKLOAD` 指向。

`TestCommandSRTFaultCombinations` 覆盖双 Space 四成员、一侧取消、Node supervisor 和实际 HTTP relay 的定向 SIGKILL。HTTP relay 故障必须导致已有代理连接关闭；普通 HTTP 拒绝响应不能替代故障证据。合成写入后杀 supervisor，只读取原结果，不重放。

`TestCommandSRTMissingSettlementRetainsCaller` 在单独子进程中强杀本次 reaper，验证原调用仍在等待、running 记录及合成凭据保留、恢复拒绝和副作用未重放。探针最终清理本次子进程和按启动身份核对的后代；外层 unit 仍须有时限及 cgroup 收尾。本项证明保守保留，不证明缺回执时能够自动恢复。原 `TestCommandSRTContract`、`TestCommandSRTPreparationRecovery` 和 Room 的准备／正式调用入口继续使用。

普通 Room 组合入口为 `TestScionRestrictedRoomFirstCombination`，交叉编译时使用 `-tags=integration,e2e`。当前与保留产物必须位于同一受保护安装根的 `releases/` 下；当前产物使用本次 helper／wrapper，保留产物的 DSH／CLI 不改动。设置：

| 环境变量 | 内容 |
| --- | --- |
| `TEAMX_SCION_R3_REAL` | 显式 `1` |
| `TEAMX_SCION_R3_STAGE` | 先 `before`，该进程正常结束后另启 `after` |
| `TEAMX_HOSTED_RELEASE` | 当前受保护物理 release |
| `TEAMX_R3_RETAINED_RELEASE` | 同安装根的受保护旧 release |
| `TEAMX_R3_LISTEN` | 两阶段保持相同的独立 loopback 地址 |
| `TEAMX_DSH_OUTPUT` | `before` 新建、`after` 复用的绝对私有目录 |
| `TEAMX_SCION_CONFIG` | 隔离复制的模型配置，旁边只有本次复制的模型凭据 |
| `TEAMX_SCION_TEST_CREDENTIALS` | 仅供本次 Space 复制的指定 Scion 凭据文件 |
| `TEAMX_SCION_ORIGIN`／`TEAMX_SCION_REPO`／`TEAMX_SCION_SUBJECT` | 明确的验收 origin、非空仓库与预期 subject |

该入口通过原多用户登录和两套 Space 设置验证模型；历史 Space launcher 由验收装配提供，部署本身仍使用当前 release。它创建自己的普通 Room／成员副本，执行真实平台只读调用、四成员并发及受控在途工具撤权，保留原 DSH generation／Session／冻结模型快照后退出。`after` 重新登录并打开原 Room，以原 Session 回忆代码，不能换成新建 Room 或模型快照修补。

两阶段分别等待 `browser-STAGE-ready.json`。从私有 `browser-STAGE-0.json`／`browser-STAGE-1.json` 取回 cookie 输入，对两个 Space 各运行 `internal/room/testdata/scion_combination_browser.cjs ENDPOINT INPUT OUTPUT`；浏览器成功后才在远端私有目录创建 `browser-STAGE-completed`。两个 owner、两阶段、桌面／手机均需通过；cookie、日志、截图和模型／平台资料不得提交。若本轮 before 的浏览器未完成，`TEAMX_SCION_R3_CONTINUE=1` 可显式重开原输出目录及原 Room，保留失败报告并核对原 Session／快照；不得以新建 Room 或快照补写替代恢复。HTTP 输入身份 Provider 为受控实现，不能计为真实外部 SSO 验收。

源码／产物摘要、受影响 C5／native 回归、日常服务前后对照和全部临时材料清理须一并闭合；入口跳过或单独进程通过不能代替 R3 完成。
