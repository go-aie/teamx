# Agent 执行中输入 L1：native＋MCP 私信闭环

日期：2026-12-09。对应[运行中输入方案](../AGENT-RUNNING-INPUT-PLAN.zh.md)的 L1。隔离 native＋MCP 私信闭环已通过；L2／L3 尚未完成，日常服务未升级，生产打包锁未调整。

## 实现

- `POST /v1/agent/input-updates` 只接受现有执行级 input token，保留 Host／Origin、用户和 Space 校验，复用绑定撤销、active 计数和执行取消。普通执行凭据、Session 级 MCP token、operator 登录均不能访问。序号只接受 uint64 十进制字符串。
- `start_seq` 固定为原 running TurnRecord 的 `SnapshotSeq`。从已提交 Room 的未读后缀倒序查找最新的原生 human 消息，排除 Source、事件、Agent 消息和不可交付记录；不按 mention 筛选。返回位置和成员 Room stream_ref，不返回正文或材料。
- 查询不经过正式读取 lease、页预留或消费证明。复用原生命周期与运行中 turn／generation 校验，读取已提交状态；特意不进入正式输入 owner 的不可取消队列。原 owner 仍负责正式读取与结清。HTTP body 的短读取 deadline 也随撤销中断，避免慢请求阻止 active.Wait 收尾。
- 宿主只在已验证安装包下发布临时 `live_input`，包含固定起点、Inbox 模式和总检查预算 1000 ms。适配层在取得 ACP 根 Session ID 后独立原子发布 `runtime-session.json`，结清或打开失败后清理；不读取恢复文件。
- 原输入桥接插件使用 `agent/pre-step` 和 `agent/turn-stopping`。前者先等待 next()，保留 reject、异常及其他字段，再向本步追加框架消息；后者在正常结束前 inject。每个实际检查点至多一次查询，after_seq 使用 BigInt 比较，不跨执行保存，也不代表消费。
- 严格匹配根 Session ID、DSH turn／signal 和当前绑定，响应应用前再次核对。内部子 Agent 不进行本功能的查询或提醒。取消、拒绝、idle、dispose、绑定替换只清理本插件仍排队的提示 ID；不唤醒空闲 Agent，不重提 ACP prompt。
- 通过受信任的明确 CLI 安装入口解析公开 `createUserMessage`，校验依赖版本及安装范围，消息来源为 `teamx-input-update`。未知布局、旧运行时或缺少 live_input 保持原调度；不兼容响应停用本绑定，短暂故障只跳过本检查点。诊断有界且不含 token、正文或底层错误文本。
- 常驻指引要求正式按序读到提醒所指消息，再根据真实用户意图调整受影响工作；固定页的 remaining_entries=0 不代表后来追加的消息已读。原图文、Session flush、received、消费证明、工作关联和停止门禁保持原职责。

安装包能力限定为 L0 验证过的 npm `@deepseek-ai/dsh@0.2.3-alpha.4`，本次使用 Node `26.13.1`。依赖仍由 `scripts/agent_running_input_probe/package-lock.json` 固定；不以相邻 DSH 源码作为生产依赖。生产锁中的旧 DSH 不启用本功能，安装交付与 Linux SRT 验收留 L3。

## 实施中确认的两项边界

DSH alpha.4 在 max-tokens 后也调用 turn-stopping，不能把该 hook 本身当作“正常完成”的证明。插件额外只读观察公开 `agent/assistant-stream` 的 finish 原因，把 max-tokens 保留为本执行的黏性限制；此后不再因提醒查询或注入。未修改 DSH 循环、私有字段、预算和原限额结果。

正式输入 owner 的已受理操作有不可取消的结清合同。提醒查询若直接调用经过该队列的完整 check，会继承等待，撤销不能及时收尾。因此提取共用 lifecycle 校验，并由查询直接核对 native running turn／generation；正式读取仍经过原 owner、仓库状态与证明门禁。这项拆分仅服务只读身份检查，不增加 Actor、队列或消费 owner。

## 验收证据

生产 HTTP 服务、正常 MemberAgent 调度、真实 npm DSH／ACP／MCP、生产插件及临时绑定共同参与验收。确定性模型只替换模型上游；没有替换正式读取、received 或调度。以下结果还核对了结清后的实际 Zstd Session 日志。

| 场景 | 结果 |
| --- | --- |
| 原页已冻结后追加用户消息，自然进入下一步 | 3 次模型请求；一条提醒、一次 DSH turn start/end、一个 TeamX turn；正式已读到 #2 |
| 原消息已读、模型准备结束时追加 | 结束补查继续；4 次模型请求；一条提醒、一个 DSH／TeamX turn；正式已读到 #2 |
| 更新接口持续 503 | 原任务完成，正式已读到 #1；无提醒、无额外模型请求或重连 |
| 更新接口不返回，覆盖三个真实检查点 | 每次约 1 s 后继续，累计约 3 s；原任务完成，未制造额外步骤 |
| 最后结束补查已得到 unchanged 后才提交 | 原 turn 正常结束，原调度创建第二个 turn，正式读取 #2；没有运行中提示或自行 reopen |
| 新输入与模型 token 上限相遇 | 保留 failed／max_tokens 与未读；模型请求仍为原两次，没有补查注入或额度重置 |
| 查询和正式 received 同时不可用 | 查询降级，正式 received 失败仍阻止后续模型请求；原页未消费，原不兼容恢复门禁及物理结清证据保留 |

真实模型为既有配置选择的 `deepseek-v4.1-flash-1017`，两条私信路径均通过：模型正式读取补充“只分析，不修改”，报告 `UPDATED_SCOPE` 并计算新要求的 `17 + 25 = 42`。自然下一步为 3 次请求，结束补查为 4 次；每例都只有一个 TeamX／DSH turn、一条持久提醒、两次正式 received，ReadThrough=2。无外部业务写入。普通私有输出未当作已公开发送的 Room 回复。

确定性最终报告保留在本地 `.local/agent-running-input-l1-runtime-final/report.json`；真实模型报告及请求／响应保留在 `.local/agent-running-input-l1-real-02/`。失败尝试的证据也保留在各自隔离目录，均不纳入版本控制。

无更新的服务端查询通常为约 0.4–1.3 ms（不含人为同步屏障）；这是本机 HTTP handler 耗时，不能解释为整个模型步骤耗时或 Linux 性能。实际超时路径的每次等待约 1000 ms，三次累计约 3 s；首版保留 1000 ms 的总检查预算，不后台重试或维持空模型步骤。

组件覆盖：原输入不得提醒，uint64 边界，Agent／事件／导入输入筛选，已读抑制，正式分页，凭据隔离，旧 token，turn／generation／membership／service fences，在途撤销及慢 body，根／子 Agent，next() 的 reject／异常，绑定变化／取消迟到结果，去重、提示领取与清理，查询／body 超时，token 上限和原 received 故障。

## 复跑与验证范围

标准入口（新输出目录、已安装 L0 固定依赖和匹配的 Node）：

```sh
TEAMX_RUNNING_INPUT_SERVICE=1 \
TEAMX_DSH_BINARY_PATH=/absolute/node \
TEAMX_DSH_BINARY_ARGS='["/absolute/installation/node_modules/@deepseek-ai/dsh/lib/bin.js"]' \
TEAMX_DSH_OUTPUT=/absolute/new-evidence \
go test -tags=e2e ./internal/room -run '^TestRunningInputServiceRuntime$' -count=1 -v -timeout=8m
```

追加 `TEAMX_RUNNING_INPUT_REAL_MODEL=1` 和 `TEAMX_INPUT_COMPARISON_CONFIG=/absolute/config.toml` 可运行两条有界真实模型路径；凭据沿现有 model credentials 读取，不写入报告或命令。

当前工作区的普通 `-tags=e2e` 编译受到无关旧验收测试的字段漂移阻挡，包括 `member_notifications_real_test.go` 的通知配置类型及 `platform_notification_selection_real_test.go` 的已移除 GitLab 字段。本次保留这些已有文件，使用本地 Go overlay 排除其他 integration／e2e 测试源码，仅编入普通测试、公共夹具和本文件，执行上述相同的生产链路；没有改变生产构建或用 mock 替代边界。overlay 为 `.local/agent-running-input-l1-overlay/overlay.json`，使用 `go list` 的 e2e 与普通 TestGoFiles 差集生成。本次进程证据是该隔离闭包通过，不代表整个 e2e suite 可编译或全仓通过。

定向 race（更新接口、原证明失败及忙时后续调度）、插件 Node 合同测试通过。`internal/agent/dsh`／`internal/agent/srt` 包回归通过；Room 全包尝试在 600 s 全局上限超时，不能报告全包通过；另做受影响模块的定向回归（结果见下）。Session 指纹升级回归继续拒绝旧插件 Session 的正常恢复，要求先结清再安全轮换；未放宽 CheckResumeConfig、改写旧 backend.json 或采用现有运行服务。

最终验证补记：

- `node --test internal/agent/dsh/input_bridge_test.mjs`：13 项通过，含原消费证明和同步注入监听器内取消的清理。
- `go test -race ./internal/room -run '^TestInputUpdates|^TestUnifiedDSHPreservesReceiptFailureDiagnostic$|^TestMemberAgentMergesBusyInputAndReusesSession$' -count=1 -timeout=90s`：通过。
- `go test ./internal/agent/dsh ./internal/agent/srt -count=1`：通过，含旧桥接 Session 的指纹／结清保护。

受影响前缀回归第一次发现两项失败：`TestUnifiedUnusedProviderDoesNotExpandBaseInformation`（native source 数量断言）与 `TestUnifiedMCPAuthenticationOutputAndTerminalBarrier`（旧快照校验）。通过仅在 Go overlay 中恢复本次涉及的 Go 源文件到 HEAD、移除本次新增接口测试的方式，两项均重现相同失败，保留其他已有工作区改动，确认不是本次实现引入。基线日志为 `.local/agent-running-input-l1-baseline/result.log`；未修改这两个原测试或放宽正式证明规则。

排除上述两项已重现的基线失败后，受影响模块前缀的 93 项主用例通过（含子用例），原始 JSON 流保留在 `.local/agent-running-input-l1-room-regression-final.jsonl`。命令为：

```sh
go test -json ./internal/room \
  -run '^(TestInputUpdates|TestUnified|TestInputStream|TestMCP|TestMemberAgent|TestDSH)' \
  -skip '^(TestUnifiedUnusedProviderDoesNotExpandBaseInformation|TestUnifiedMCPAuthenticationOutputAndTerminalBarrier)$' \
  -count=1 -timeout=3m
```

另补 `TestInputUpdatesDeadlineKeepsBindingUsable` 并通过定向 race：服务端查询 deadline 返回可降级的 503，不能将本次超时误报为身份撤销；下一检查点仍可使用同一绑定。
