# 运行中输入 L0 安装包探针

使用真实 DSH 安装包、TeamX 的 ACP 适配层和本地确定性模型响应，验证两个公开 hook 的接法。另用真实 SRT 验证最小文件访问路径。无需模型账号，不启动 TeamX HTTP 服务，不改动生产桥接插件。

固定 DSH `0.2.3-alpha.4`、SRT `0.0.83`，完整依赖由本目录的 `package-lock.json` 锁定。Node 必须符合 DSH 声明的 `^24.22.3 || >=26.13.1`；首次验收使用 `26.13.1`。这份验收依赖与 `packaging/dsh` 的生产锁相互独立。

在仓库根目录执行，PATH 中须有满足要求的 Node、npm、Go，以及所在系统的 SRT 前置依赖：

```sh
npm ci --prefix scripts/agent_running_input_probe --ignore-scripts --no-audit --no-fund
node scripts/agent_running_input_probe/run.mjs .local/agent-running-input-l0-new
```

输出目录必须不存在。脚本创建独立 Home、profile、Workspace 和临时目录；不继承模型凭据、TeamX 配置或代理环境。macOS 使用 SRT 的 Seatbelt；Linux 需要可工作的普通 UID、bubblewrap、socat、ripgrep 及 user namespace 环境。本次只验收了 macOS ARM64，Linux 的生产执行策略及完整 ACP 组合归 L3。

`report.json` 记录版本、Node 和入口文件摘要、npm 锁摘要及探针源码摘要。原始模型请求、Session 日志、hook 轨迹和 SRT 输出保留在该目录。失败时退出码非零并保留证据，不以 skip 表示通过。`go test` 子进程和 SRT 子进程均有超时；SRT 的替换检查通过标准输入屏障协同，不使用 sleep。

验收包括：

- `agent/pre-step` 先等待原决定，再用公开 `createUserMessage` 追加消息；第一次模型 HTTP 请求及持久 Session 日志均包含该消息。
- 本地模型第一次正常结束，`agent/turn-stopping` 注入消息，第二次请求仍在原 ACP prompt 内；期间第二个 `Run` 返回 `ErrBusy`，持久日志仅有一个 turn start/end。
- 宿主在 `Open` 取得真实 ACP Session ID 后原子发布 `control/runtime-session.json`；hook 比较 `event.agent.session.id`，不读恢复文件或猜测首个 Agent。
- 插件复制到私有 state 后，通过宿主从明确安装包入口解析的 `@deepseek-ai/dsh-llm` 公开模块 URL 创建消息；不依赖相邻源码或全局包搜索。公开 `inbox.remove` 只清理探针自己的临时提示。
- SRT 使用拒绝根目录读取、仅放行系统文件／锁定依赖／两个探针文件／control 目录的策略。读取控制元数据及公开依赖成功；`backend.json` 读取、control 写入和运行时依赖写入均被拒绝。同一沙箱进程等待宿主原子替换两个控制文件后，能读到新值。

`hook_probe.mjs` 只含一次 pre-step 追加和一次停止注入，不是临时业务插件。L1 应把真实更新查询接入已有 `input_bridge.mjs`；本夹具不实现输入 token 校验、Room 查询、正式消费、子 Agent／取消完整矩阵或真实模型意图评测。

该探针只验证安装包能力，成员输入的交付、消费和恢复另按[测试指南](../../docs/testing.zh.md#agent-执行观察与退出边界)验证。

## L2 服务验收

`service.mjs` 使用同一锁定安装包，运行实际 TeamX 服务、MemberAgent 调度、生产输入桥和正式 Inbox。默认使用受控上游。`group`、`service` 和 `cli` 可通过 `--real-model` 显式使用已有配置中的默认模型。所有 Room／Workspace／Session 独立，公开消息仅写入夹具 Room。

```sh
node scripts/agent_running_input_probe/service.mjs group .local/running-input-group-new
node scripts/agent_running_input_probe/service.mjs cli .local/running-input-cli-new
node scripts/agent_running_input_probe/service.mjs upgrade .local/running-input-upgrade-new

TEAMX_INPUT_COMPARISON_CONFIG=/absolute/config.toml \
node scripts/agent_running_input_probe/service.mjs group .local/running-input-group-real-new --real-model
```

Node 仍须满足前述安装包要求。输出目录及其 `.driver` 目录必须不存在；前者保留模型／Session／报告，后者保留精确运行参数、安装摘要、编译排除清单、Go overlay 及日志。模型凭据使用现有存储，不写入报告或命令。

当前仓库有与本功能无关的 integration／e2e 源文件字段漂移。此入口用 `go list` 的普通／e2e TestGoFiles 差集生成透明的 Go overlay，只保留三个运行中输入进程用例和全部普通包测试源码；不替换生产代码、DSH、正式消费或调度。报告仅证明这一隔离闭包，不能据此宣称整个 e2e suite 可编译。普通组件回归不需要 overlay。

- `group`：开发与评审两个成员在 parallel 调度中同时执行。覆盖只 @A、共同纠偏、只 @人类的背景、无 @ 新任务、连续消息合并和发布请求紧接撤回。A 已消费时 B 仍保有未读；各自正式读取，核对私有结果、Room 唯一发布／静默、真实工具调用、单个 TeamX／DSH turn 及持久提醒。用 `TEAMX_RUNNING_INPUT_CASE=withdraw` 单跑撤回。受控上游让 B 在两次正式读取之间先查一次目录。报告用 `inbox_lists` 单列目录查询，`formal_reads` 只计正式读取。
- `cli`：复用 L1 的七个检查点／故障场景，使用实际生产 CLI。核对提示的命令入口、模型可见正文、Session flush 和 received，包含证明失败不能前进、超时、token 限额及结束补查后的原调度。
- `upgrade`：实际安装包创建并正常结清前一输入合同的 Session；真实服务启动识别不兼容，沿原安全轮换接收原输入，保留旧 backend.json。再次重启保留新 generation、已读位置、暂停和新未读；关闭前的 input token 经真实 HTTP 被拒绝。

最终安装产物及 Linux SRT 需另按下节复验。

## L3 最终产物与 Linux SRT

生产交付现已固定 DSH `0.2.3-alpha.4`、Node `26.13.1`；验收以最终归档解压目录为准，不读取本夹具的 npm 安装作为运行时。Linux 的 Node 还要求宿主提供 `libatomic1`，见[部署前置条件](../../docs/linux-deployment.zh.md)。

先用正常打包入口原生构建并通过 `--smoke full`，解压到独立目录，再运行黑盒服务验收：

```sh
TEAMX_RUNNING_INPUT_RELEASE=/absolute/extracted/teamx-distribution \
node scripts/agent_running_input_probe/service.mjs delivery /absolute/new-evidence
```

`delivery` 只使用归档内的 TeamX／Node／DSH 启动实际服务，核对两个检查点、同一 turn、持久 Session 提醒、正式读取、实际工具及用户停止。`service` 复用 L1 的七条确定性路径；提供 `TEAMX_RUNNING_INPUT_SRT=1` 后从最终安装生成生产 SRT Factory，覆盖查询超时、503、结束后的原调度、token 限额与 received 失败。SRT 必须在普通 UID 下、容器本地文件系统的新目录中执行，不能把 executable workspace/state 放到 bind mount 上。

跨平台执行 Go 驱动时，可先在 Linux 编译独立测试二进制，随后容器无需 Go 或宿主 Node：

```sh
TEAMX_RUNNING_INPUT_RELEASE=/absolute/extracted/teamx-distribution \
TEAMX_RUNNING_INPUT_TEST_BINARY=/absolute/probes/room.test \
node scripts/agent_running_input_probe/service.mjs delivery /absolute/new-build-evidence --compile-only

go build -o /absolute/probes/srt-probe ./testdata/linux-delivery/srt_probe.go
chmod 755 /absolute/probes/room.test /absolute/probes/srt-probe
```

在目标 Linux 上以 root 运行容器编排器；安装和测试均限一次性容器，内部业务及测试监督进程为普通 UID，带 `NoNewPrivileges`、空 capabilities、有限内存／CPU／PID，未挂载现有安装或服务数据：

```sh
python3 scripts/agent_running_input_probe/linux.py \
  --archive /absolute/final-archive.tar.gz \
  --source /absolute/frozen-source \
  --probes /absolute/probes \
  --output /absolute/new-linux-evidence \
  --image EXISTING_UBUNTU_SYSTEMD_IMAGE
```

该入口复用 `build/linux_delivery_acceptance.py --runtime-only` 的原安装器、服务身份、生产 SRT／ACP、备份与恢复及停止检查，随后运行最终二进制闭环和七条边界路径；HTTP／资源检查复用最终归档的完整 smoke，不在这里重复选择矩阵。确定性验收容器无网络；带真实模型时使用 bridge，均不发布端口；始终删除测试容器并对比现有 `teamx.service` 的 PID、启动时间、可执行文件和 unit 摘要。失败收据不会计为通过。

可选 `--model-config /absolute/private-model-directory` 只接受本次选定模型的 `config.toml` 和该 credential_ref 对应的私有 `model-credentials` 文件。加入该参数会给监督进程开放容器 bridge 网络，并在同一最终 SRT 组合执行一条有界真实模型纠偏；DSH 子进程仍只获准连接本次的两个本地 endpoint，模型凭据不交给子进程。该临时模型目录须归容器普通 UID、目录 `0700`、文件 `0600`，完成后删除。报告只保存模型请求、诊断及来源摘要，不保存 Authorization header。

`--real-model` 也可显式用于 `service`、`cli` 或 `delivery`，使用既有 `TEAMX_INPUT_COMPARISON_CONFIG` 的默认模型。`service` 和 `cli` 的真实模型用例只运行步骤开始前和正常结束前两个检查点，完整七例使用受控上游。`TEAMX_RUNNING_INPUT_CASE` 可选择单个检查点以定位失败；不提供时执行该模式的完整范围。所有入口仍保留公开的 Go overlay 排除清单，不代表无关的全量 e2e suite 已通过。

验收时保留归档摘要、运行配置与退出证据。运行这些验收不升级日常服务。

旧运行时升级可复用 `upgrade`：额外设置 `TEAMX_RUNNING_INPUT_PREVIOUS_RELEASE` 为经摘要验证的旧归档解压目录。夹具先用旧包的 DSH／Node 正常建立并结清 Session，再由当前合同安全轮换，保留旧 backend.json 字节、原消息、暂停和重启后的未读。未设置时保留 L2 的旧合同／同安装包验收。
