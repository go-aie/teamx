# A6a · 设备 Codex 模型偏好与隔离验证

2026-12-24 · 基于 `eb1d5c25` 的工作区候选，`teamx-worker dev`、协议 1、macOS arm64、Codex 0.179.0。范围见[主方案](../AGENT-BACKEND-MEMBER-INTERACTION-PLAN.zh.md)的设备侧模型配置部分。同机回环验证使用已授权的本机登录、私有临时目录和合成数据。未切换日常服务或改写用户配置。

**配置切换、普通成员和旧协作任务恢复通过。新偏好的并行协作在修正夹具后通过一次完整复测。** 原夹具下两次缺少 BETA 结果文件的记录保留在下文。以下强度均为配置值，线程握手只核验了模型。

## 使用与恢复

- [偏好读取](../../builtin/agents/codex/preferences.go)与程序发现共用同一主目录。`connect` 每进程读取一次，`doctor` 独立读取。只采用顶层 `model` 和 `model_reasoning_effort`，缺省分别为 `gpt-6.1-sol` 和 `low`。自定义路由、账号限制或选中 Profile 中冲突的路由会阻止显式选择。未选择的 Profile 和项目设置不参加合并。
- 模型名限定为 `gpt-` 后以数字开头的标识，强度支持 `low`、`medium`、`high`、`xhigh`、`max`、`ultra`。非默认组合还要通过当前 Codex 的 `model/list` 核对。普通预检不发送模型回合。只有 `doctor --full` 额外发一次真实请求并恢复非空线程。设备详情分别标注每项的来源，成员详情有本代际原生握手和取页依据后才显示已核验模型。
- [设备工厂](../../builtin/agents/codex/factory.go)按代际保存原模型、强度及受控配置摘要。旧记录缺少强度时仅按原固定模型和原摘要恢复，保留旧 PATH 及项目指令边界的兼容检查。新偏好不会替换旧线程的选择、账号、安装或工具。服务端本机 Codex 与 DSH 不读取这些偏好。
- 先升级 Server，后升级 Worker。Server 在连接响应声明能力。旧端只允许固定组合，省略新增请求字段，保留原摘要。配置错误或旧 Server 无法确认新组合时，Worker 上报失败，仍可核对未决退出回执。私信和建房确认、协作启动及新任务派发都要核对目标。普通成员后续换代采用新偏好，协作新派工保持启动时的授权。
- 若发现串用选择或权限扩大，停发受影响的新任务。保留能读取新记录的两端、原登录和安装，按原操作与摘要逐项核对。恢复默认配置只作用于后续新会话。旧操作结清后再显式换代，不能直接降级读取新记录。

## 真实成员

在 `TestRemoteMemberManagedReal` 的临时 Go overlay 中重启同一设备进程，保留设备目录，核对 Worker 报告、当前成员展示、设备会话记录及 Room 公开消息。表中 sol、terra 分别指 `gpt-6.1-sol`、`gpt-6.1-terra`。线程为摘要前缀，耗时从提交输入起算。

| 场景 | 用户序号 | 设备新会话配置 | 当前模型 / 强度配置 | 线程 | 发布 / 结清（毫秒） |
| --- | ---: | --- | --- | --- | ---: |
| 私信首问 | 1 | sol / low | sol / low | `73a94f0c2d` | 15571 / 17028 |
| 改配置并重启，原私信答对首问合成口令 | 3 | terra / high | sol / low | `73a94f0c2d` | 9103 / 10545 |
| 显式换代 | 5 | terra / high | terra / high | `26f57bae14` | 19975 / 21419 |
| 重新选择已有助理建房 | 1 | terra / high | terra / high | `9ca9a39b01` | 12361 / 14316 |

每次 `claim`、`page`、`proof`、`send`、`finish` 各一次，退出后未留下临时认证副本。重启后旧确认用于新建返回 409，重试已提交的原创建请求返回同一房间。前两次试验夹具分别因等待首次连接时不发生的版本变化、读错嵌套身份字段而中断。第二次首问已发布并结清（12350 / 14744 毫秒）。修正观察逻辑后得到表中完整样本。

## 真实协作 Worker

`TestRemoteParallelCodex` 使用真实 Worker、回环 TLS、原生线程与工作区，任务来源、Lead 和协作工具返回受控。没有真实 Scion 写入。

- 启动时采用 sol / low。两项并行任务在线程 `4788bc50`、`c17d3586` 写出预期文件，Worker 耗时 27.004、26.015 秒。临时 overlay 将同一设备重启为 terra / high，已绑定任务仍在 `4788bc50` 写出 REVISED（24.630 秒），原协作拒绝派发未确认的新组合。恢复 sol / low 后新任务写出 GAMMA（30.585 秒），任务退出并释放名额。
- 新协作明确确认 terra / high。两轮并发均有独立线程、输入证明和工具调用，Worker 均报告回合结束。首轮耗时 31.450、36.390 秒，复测为 29.400、35.762 秒。两次均缺少 BETA 的 `result.txt`，未通过文件交付断言，后续恢复和释放步骤未完成验证。
- 首轮未保留原生轨迹。复测仅增加观察，BETA 在工作阶段已具备工作区写权限，`collaboration status` 成功返回 BETA。接下来尝试了夹具不支持的 `--help` 和 `write`，没有调用本机文件写入工具。未追加提示、扩大权限或代写结果。该样本只解释本次工具选择，无法证明该模型普遍不支持协作。

### 夹具修正后复测

[并行协作夹具](../../internal/room/collaboration_remote_worker_real_test.go#L154)原先要求所有工具调用使用 collaboration，正式 [codexGuide](../../internal/room/codex_worker.go#L23) 只对 TeamX CLI 调用提出此要求。夹具改为直接复用该指引。合成任务、工具响应、权限、交付断言和 Worker 二进制均保持不变。

同一隔离配置 `gpt-6.1-terra / high` 下，`TestRemoteParallelCodex` 通过（99.14 秒）。ALPHA 和 BETA 在独立线程 `be3a65ef`、`fab5b5e7` 分别写出正确文件（30.523、29.731 秒）。名额占满时第三项任务被拒。ALPHA 原线程续办写出 REVISED（26.613 秒），BETA 退出释放名额后新派 GAMMA 写入成功（28.466 秒）。全部任务退出后占用归零。

这次复测覆盖了之前未走到的恢复和释放步骤。单次通过不足以确定先前失败的唯一原因或证明稳定性。

## 其他验证与边界

两套偏好普通预检通过。terra / high 的完整诊断和 `TestMemberTrialPermissions` 通过。接收、工作、再次接收时工作区可写性依次为否、是、否，任务命令不能读取认证副本和上级指令。Chromium 用受控设备报告检查了设备详情、启动卡、确认与恢复，包含桌面和窄屏。没有做跨机、真实平台、安装升级或原生性能对照，不能据此判断模型效果或性能提升。

下列组件回归通过，包括 Go 竞态检查及 1305 项 Web 测试。补充的模型目录分页和私信选择失效断言也已单独复测。Chromium 首次运行因空列表断言仍期待旧文案「添加协作设备」而失败，按现有页面「添加设备」修正夹具后通过。可独立执行以下命令，不消耗模型额度。

```sh
go test -race -count=1 ./builtin/agents/codex ./cmd/teamx-worker ./internal/collaboration/workerlink/... ./internal/architecture
go test -race -count=1 ./internal/room -run '^Test(Remote|DirectConversationAssistant|PrivateRemote|Worker|Codex|PrivateWorker)'
node --test internal/web/tests/web*_test.mjs
TEAMX_COLLABORATION_UI_BROWSER=1 go test -count=1 -tags=e2e ./internal/room -run '^TestCollaborationStartupCardBrowser$/^default$'
```
