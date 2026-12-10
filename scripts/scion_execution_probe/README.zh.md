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
