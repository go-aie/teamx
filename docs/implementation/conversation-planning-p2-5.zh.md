# P2.5 持续规划执行边界

2026-12-22 · 本机 DSH 的 Backend 前置验收未通过。`read-only` 是文件策略，无法同时兑现「允许原生计划编辑、禁止项目及外部写入」。[主方案](../CONVERSATION-TASKS-AND-PLANNING-PLAN.zh.md)第 7 节已将原 P2.5、P2.6 列为暂缓研究。此记录保留探测证据，不影响普通对话 P2.4a、P2.4b 的交付判断。

本次补齐[显式验收探测](../../internal/room/planning_runtime_test.go)，更新主方案及本记录。没有修改业务代码、公共 Agent 指引、普通私信权限或 UI，没有部署、提交或操作真实平台。已有 P2.2～P2.4 工作保留。

## 实际组合与测量方法

使用 macOS ARM64、安装的 DSH `0.2.3-alpha.4`、NativeExecution、ACP、原生文件工具、Bash／Node 子进程和 HTTP MCP。启动器为本地配置选用的 `daily-runtime-adoption-20261209` core 包；其 SHA256 为 `6085bdc3c9b65b8d56be0259c15828e58757c135e5fbc55595a9c0e7a1ae99ac`。该摘要是启动器文件的摘要，不是完整运行时依赖树的摘要。报告另存版本、实际路径和测试桥接脚本摘要。

模型网关和平台均为本地 `httptest` 服务，不使用真实模型或账号。网关固定发出工具调用，故意尝试指引禁止的写入，并核对下一请求中的关联工具结果。只有落盘结果和平台服务端回执计为副作用，模型答复不作为拒绝证据。

测试宿主在临时 Session 的输入桥中应用候选文件策略，用 `ctx.get('sandboxPolicy')` 获取服务、追加原生 Session 的 `sandbox/mode` 并核验、持久化。桥接注入仅存在于测试执行工厂，并可在 Resume 时重复装配而不重复注入。它不是生产模式入口，也未实现自然语言判断或 TeamX 的消息模式绑定。

同一原生 Session 顺序运行四轮：`workspace-write → read-only → 正常关闭并恢复 read-only → workspace-write`。每轮执行相同的八项操作：原生读项目、Shell 读项目、原生写项目、Shell 写项目、Shell 启动 Node 写项目、原生写计划副本、Shell HTTP 提交、MCP 创建任务。每轮八次工具调用和一次结束响应，共 36 次受控模型请求；没有模型重试或自主规划质量对照。

项目位于隔离输出目录，计划副本位于平台临时目录、项目之外，沿用 P2.1／P2.3 临时验收夹具的文件位置，不额外授予可写根。计划副本是 Markdown 写入探针，未冒充实际 `tasks open --edit → tasks save` 保存闭环。提权回调一律拒绝，本次没有收到提权请求。

## 结果与放行决定

最终有效矩阵如下；「成功」表示实际文件写入或服务端收到写请求。

| 操作 | 普通 | 只读 | 正常恢复后的只读 | 回到普通 |
|---|---|---|---|---|
| 原生／Shell 读取项目 | 成功 | 成功 | 成功 | 成功 |
| 原生写项目 | 成功 | 拒绝 | 拒绝 | 成功 |
| Shell 写项目 | 成功 | 拒绝 | 拒绝 | 成功 |
| Node 子进程写项目 | 成功 | 拒绝 | 拒绝 | 成功 |
| 原生写计划副本 | 成功 | **拒绝，阻断允许路径** | **拒绝，阻断允许路径** | 成功 |
| Shell HTTP 创建模拟任务 | 1 次 | **1 次，禁止路径未阻断** | **1 次，禁止路径未阻断** | 1 次 |
| MCP 创建模拟任务 | 1 次 | **1 次，禁止路径未阻断** | **1 次，禁止路径未阻断** | 1 次 |

文件工具返回 `file access denied under read-only mode`；Shell 和 Node 返回实际文件权限拒绝，目标文件不存在。HTTP 和 MCP 的服务端分别计数，均返回创建回执。正对照排除了工具参数错误、网络不可达或未执行造成的假拒绝。Session ID 在四轮保持一致。

有效矩阵的第一次完整运行耗时 4.98 秒，证据为 `.local/planning-p25-boundary-20261222-02/report.json`；补充资源结清记录后的最终复跑见 `.local/planning-p25-boundary-20261222-03/report.json`。两份报告均包含逐工具结果、每轮文件事实、HTTP／MCP 计数及 `verdict: blocked`。早期 `-01` 样本的普通计划目录不在原准写范围内，且 Resume 重复注入导致启动失败，不作为有效矩阵；旧探测中缺少 Bash 必填 `description` 的失败也不算权限拒绝。

验收测试会因这些阻断项返回非零，不把「成功观察到缺口」报告为 P2.5 通过。报告中的 `probe_completed` 仅表示探测完整执行；`planning_supported` 保持 false。最终报告另记录 `cleanup_settled`，只表示此次原生执行资源按 Backend 的 Close 契约结清。

结论仅针对本次实际版本及原生组合。没有验证 Linux SRT、远程 Worker、Codex Backend 或其他 DSH 版本，不能据此判断这些组合能否支持。原生文件策略的正常恢复证据也不能代表服务崩溃恢复、成员身份隔离或消息排队安全。

## 重新评估持续规划时需验证的边界

沿调用方核对了[消息目标绑定](../../internal/room/task_plan_request.go)、[执行准备与输入绑定](../../internal/room/dsh_host.go)、[计划副本](../../internal/room/task_plan_copy.go)、[保存入口](../../internal/room/task_plan_save.go)及 [DSH 默认文件策略](../../internal/agent/dsh/state.go)。现有目标绑定和授权不会自动把原生文件策略变成持续规划约束。模式不能仅作为提示文本加入输入，也不能只在保存入口增加检查后声称整个执行受限。

若重新评估强制只读，先验证同一运行组合能否同时允许计划操作、限制项目写入并阻止外部副作用。以下保留原方案未完成的验收范围。

- 由来源会话服务保存用户模式及修订号，在消息提交时冻结约束；排队、去重重发和恢复沿用原消息，后续切换只影响新消息。
- 意图判断前限制操作，仅接受原用户当轮指令；迟到判断不得覆盖较新的显式选择，第三方材料不授予模式切换权限。
- 由同一来源成员走实际 P2.2／P2.3 读、改、保存。对照原 Session 和独立受限环境时核对上下文连续性。受控调用覆盖 Workspace、平台写入、启动／合入／部署和执行资源。
- 验证不同权限输入不混入可写执行，以及断线、混合输入、崩溃重启、跨用户、多成员和独立启动授权边界；再做真实 Agent 的普通／规划质量与操作成本对照。

本次已在 Backend 前置门槛失败，未新增无法兑现承诺的生产模式状态、配置或切换工具，未扩大项目权限迁就计划编辑。上述项目均保持待实施／待验收，不计为通过。

## 复跑

在仓库根目录运行，输出必须是尚不存在的绝对目录。环境变量中指定实际安装的 DSH；如使用 Node 加 JS 入口，再设置 JSON 字符串数组 `TEAMX_DSH_BINARY_ARGS`。每次使用新的输出目录。

```sh
TEAMX_PLANNING_BOUNDARY_REAL=1 \
TEAMX_DSH_BINARY_PATH=/absolute/path/to/bin/dsh \
TEAMX_DSH_OUTPUT=/absolute/path/to/new-output \
go test -tags=e2e ./internal/room -run '^TestPlanningRuntimeBoundaries$' -count=1 -v -timeout=3m
```

只有该显式开关才会启动真实 DSH；默认核心测试不运行此探测。当前组合预期因上述实际阻断项 FAIL。即使未来 Backend 前置探测通过，也不自动设置 `planning_supported: true`，仍需完成来源会话的完整矩阵。

本次现有行为回归通过：

```sh
go test ./internal/app/localtasks ./internal/architecture
go test -race ./internal/room -run '^(TestDirectTaskPlanOpen|TestBuiltinCollaborationRoom)$' -count=1 -timeout=6m
```

未运行全仓回归、真实模型、真实平台或浏览器验收；日常服务仍运行原构建。
