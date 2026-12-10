# Scion 执行 R1b：Linux 调用预算复核

日期：2026-12-10。对应[多用户仓库执行方案 R1b](../MULTI-USER-REPOSITORY-EXECUTION-PLAN.zh.md#r1b多用户预算复核与必要优化)。**R1b 通过：已接通路径满足现有预算，保留原逐次核验，不引入优化或缓存。** R0 没有遗留必须优化的预算缺口，R1a 正式消费者复核也未发现阻断。下一单元为 R2.1；Workspace、Git、Linux 协作与发行门禁保持。

## 实现范围与固定输入

新增 opt-in [TestScionCommandBudget](../../internal/room/scion_command_budget_linux_real_test.go)，复用 [R1a 正式装配](../../internal/room/scion_command_linux_real_test.go)，通过真实 TeamX CLI → HTTP／NDJSON、账号 HTTP、通知、服务私有账号 Call／Execute、`ReadScope`／`WithPrepared` 和身份复核测量。每条路径运行首次及连续五次；没有清空宿主文件缓存，也不把“首次”称为整机冷启动。

每次业务仍使用真实受管 wrapper、原 `scn` 和 SRT；version、whoami 与业务命令各有独立 SRT 启停。计时从调用前开始，执行器返回且资源结清后结束，包含程序／策略检查、SRT 启动、CLI、代理与 I/O 清理。每个顺序样本核对逐次 version／whoami 次数、原 8 秒身份核验及 15 秒查询预算，随后检查原 Call 和临时材料均已释放。服务私有调用继续保留原 45 秒账号 Call 上限，没有放大任何预算。

fixture 默认行为保持；仅本次并发场景通过测试目录的 `delay-reviews-ms` 将合成 `ListReviews` 延迟七秒。另以受保护 release 中复制的 `/usr/bin/true` 测量 SRT 启停底噪；该程序仅为测试材料。生产代码、程序选择、wrapper 自检、私有快照、准入、DSH supervisor 与恢复摘要均未调整。复现入口和环境见[探针说明](../../scripts/scion_execution_probe/README.zh.md#r1b-正式路径预算入口)。

源码为 HEAD `deaf9a69a81d252e05acf86854cdcab2549999b1` 加执行时工作区。证据留在忽略目录 `.local/scion-execution-r1b-20261210/`，日志／JSON 不提交。运行前冻结并在 Linux 逐项核对 2,313 个源码／资源文件及下列输入：

| 输入 | SHA-256 |
| --- | --- |
| `source.tar.gz` | `b49cc9c4fc4b33ec7168a2abb135c0d9d587b9ac8e3153ddca6f8569c8332ea8` |
| 正式测试二进制 `room.test` | `6900b4f9cd16992c9577118cc6ad972605cb3730ce810467d45e85a05bacddf7` |
| `teamx` helper／CLI | `8f11baefd86b0f82fa5a4dba8026d984e5b5b978e902e0773ce53e5d839a3adf` |
| `teamx-scion` wrapper | `8260094725faff54e1d60418e00a77de2b660a80a218adceafb655df20680648` |

固定组合沿 R0／R1a：Linux amd64、scn 0.1.33、Node 26.13.1、SRT 0.0.83。只读复用已核对摘要的 C5 standard 归档 `4b147643afa3ae2101c4665187cf8c9e544bfc34809352e398e765a6064d6b26`，提取到本轮独立目录；替换其中测试所需 helper／wrapper，未调用安装器。scn、Node 的实际摘要与 R0 一致，正式 `Factory.Check` 通过，描述符沿现有 `InstalledConfig` 生成。源码归档保留运行时版本；随后仅补文档及整理 fixture 缩进，逐行去缩进对照确认执行内容一致。

## 结果与预算判断

全部远端数据来自本地 TLS／gRPC fixture，账号为合成 PAT／subject。REST 使用原 Go HTTP 路径和合成 transport；下面是实际 SRT／wrapper 的执行开销证据，不承诺真实远端网络延迟或生产请求分布。

| 路径 | 首次 ms | 连续中位数 ms | 连续范围 ms |
| --- | --- | --- | --- |
| 正式工具 CLI → HTTP／NDJSON → repo ls | 1718.635 | 1702.117 | 1585.024–1929.927 |
| 正式账号 HTTP → repo ls | 1769.212 | 1887.070 | 1649.580–2134.645 |
| 通知 → Review 列表 | 1854.800 | 1792.346 | 1587.432–1946.903 |
| 服务私有 Call／Execute → repo ls | 1537.516 | 1767.409 | 1610.285–1842.841 |
| 服务私有 ReadScope → 两次 REST 准备 | 2359.428 | 2216.907 | 2133.236–2300.408 |
| 连接身份复核 | 1016.558 | 1156.360 | 994.180–1205.109 |
| 单条 SRT `/usr/bin/true`，含启停／清理 | 478.343 | 465.337 | 416.218–489.643 |

36 个消费者顺序样本共记录 **108 条 SRT 命令：42 次 version、42 次 whoami、24 次业务命令**，另有六条 SRT 底噪样本。工具／账号／通知／服务 CLI 每次均为 version＋whoami＋业务；ReadScope 每次两个 REST 请求各自保留 version＋whoami；身份复核每次两条。连续调用同样逐次核验，无命中缓存或跳过检查。业务命令自身包含 SRT 启停的最大耗时为 762.775 ms。

单次 version＋whoami 核验最大 **1407.333 ms**，低于原 8 秒预算；ReadScope 的两次核验合计最大 2356.507 ms，不能误作单次核验。消费者整次调用最大 **2359.428 ms**，低于原 15 秒 TaskQuery 和 45 秒服务私有账号 Call 上限；各路径没有因重复检查发生超时。

有界并发为四路：先让通知业务请求到达 fixture 并持续延迟七秒，再并发启动工具、账号和服务私有 ReadScope。三者分别在 **2118.015／2444.262／2982.966 ms** 完成，完成时慢通知仍在途；通知最终成功并结清全部 Call 与临时材料。这证明已接通路径没有新增全局长锁阻塞独立调用；实际 heartbeat 与任务适配的慢业务／续租组合沿用下述定向回归，不能把此合成读取说成真实 worker 续租验收。

本轮未发现当前范围内需要减少检查的瓶颈。**不实施版本验证复用、受管原生程序直连、账号成功表、并发合并或个人版性能改造。** 8 秒／15 秒／45 秒预算和调用检查次数保持；原快照、账号版本复核、注销、取消与结清规则继续适用。R2 clone／准备、R4 真实维护及多 worker 负载仍须在各自阶段另测。

## 回归与证据边界

- Linux `TestScionCommandBudget` 完整通过，测试耗时 81.26 秒；`linux-budget-01.log`、`samples.json`、`summary.json` 保留逐项计时。普通 UID 997、全部 capabilities 为零、NoNewPrivs=1，nice 15 与外层 240 秒超时均有执行回执。
- 同一候选再次运行 `TestScionCommandFormalToolRead` 通过：正式工具读取、账号 HTTP、通知、服务 REST 准备和身份复核仍核对 15 条命令，证明 fixture 默认路径与 R1a 合同保持。
- `internal/platform/tool`、`internal/platform/scion`、`internal/app/builtinplatforms/scion`、`tools/scion` 全包 integration race 通过，包含个人版程序选择、native 分支和 wrapper 回归。
- Room 定向 race 通过：服务私有 claim／heartbeat／transition／交付适配与并发续租、双 Space／注销／重启、绑定程序／快照、显式隔离缺失拒绝、取消结清、native 与隔离 HTTP 凭据寿命、隔离通知换号／恢复／取消，以及受限部署协作门禁。没有使用真实 claim，也未开启 Linux worker。
- 架构定向检查、Linux amd64 交叉编译、Node 语法与差异检查通过。默认 integration vet 受六条既有测试 `Author` 无字段名结构体告警阻断，位置在 `platform_lark_image_send_integration_test.go`、`room_action_images_integration_test.go`、`room_attachment_materials_integration_test.go` 和 `room_attachments_integration_test.go`；本轮未改这些文件。Linux `go vet -composites=false -tags=integration ./internal/room` 的其余分析通过，不将其记作默认全量 vet 通过。

没有改生产执行合同，因此完整命令监督、可信 signal、控制 FD、后代／代理与双 Space 基础隔离复用 [R1a.1](scion-execution-r1a1.zh.md)；消费者盘点、账号状态复核、HTTP owner 与凭据寿命复用 [R1a.2](scion-execution-r1a2.zh.md)，本轮补跑上述受影响回归。未运行全量 Room、模型、浏览器、真实平台写入、Workspace 或 Linux 协作验收。

## 收尾与停止点

Linux 独立目录与临时 unit 在日常服务之外。运行后再次核对源码／实际 helper／wrapper／scn／Node／SRT，确认本次进程无残留、私有临时根仅剩测试预置的 TLS 私钥。取回回执后删除本次私钥及整个独立目录。既有服务持续 active，MainPID、启动时间、可执行路径、unit 摘要保持，NRestarts=0；未安装、升级、重启原服务或修改现有 Space 数据，不扩大为日常请求延迟没有波动。

R1b 到此完成。当前出口为“已接通路径预算成立、无需优化”；没有预验 R2／R4 的新增负载，也没有解除后续产品或部署门禁。
