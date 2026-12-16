# P10：Room 独立夹具有界并行

2026-12-16，本机 macOS arm64、Go 1.27.1、10 CPU、32 GiB 内存验证。本批评估续办的三个文件：

| 文件 | 顶层测试 | 四槽并行 | 保留串行 |
| --- | --- | --- | --- |
| `work_continuation_recovery_test.go` | 14 | 13 | 1 |
| `work_continuation_scheduling_test.go` | 10 | 10 | 0 |
| `work_continuation_safety_test.go` | 15 | 14 | 1 |

其中 37 个顶层测试在创建任何夹具之前调用现有的 `parallelFixtureTest(t)`。`TestWorkContinuationMaximumNativePagesAndMultipleStreams` 与 `TestWorkContinuationRecoveryFreshOpenFailure` 保留串行。包内仍共用原来的四槽通道，槽位在 Actor、Store 和临时目录清理完后才释放。没有增加并发框架、生产配置、生产代码或新测试，也没有修改原有断言、超时、数据规模和落盘语义。

## 隔离与争用检查

- `newRoomHarness` 为每次调用创建私有临时目录、Store、带超时的上下文和 Actor Runtime；相同的 Room／成员标识在各自 Runtime 和目录内使用。
- 调度夹具的时钟、计数器、通道、backend hook、service 和 targets 均为实例私有。访问配置也写入独立临时目录。
- 三个文件及本批使用的辅助路径不修改进程环境或当前目录；注入的 rename、syncDir、附件时钟和动作结果只作用于当前夹具。
- `RecoveryStartup` 保留本批开始前已有的快照复用改动：先停止所有写者并关闭种子 Store，再复制到每个子用例的独立目录。只并行顶层，子用例仍串行；其余共享父夹具的子用例也不额外获取槽位。
- 测量时固定 `-parallel=8`，让已有四槽机制承担夹具上限。另用 `-parallel=1` 检查单并发；随机顺序和 race 重复执行检查调度及共享资源问题。

首次尝试全部 39 项并行时，race 发现 `SharedAckLossKeepsExactProofAcrossReopen` 在后台 Input Actor 写快照时替换 `store.ops.rename`，同时容量上限用例的原 10 秒上下文在争用下到期。前者改为通过现有夹具的初始化回调，在 Actor 启动前安装固定 hook，用 `atomic.Bool` 启用故障，保留到 Store 关闭并等待写者退出；后者恢复串行，没有放宽超时。初始化回调只在测试辅助函数间传递，不改变生产装配。第一次失败日志和未修正版本的对照单独保留，不算最终验证。

38 项并行版本虽通过两轮 race，但随后普通对照出现一次 `RecoveryFreshOpenFailure/settled` 恢复未结清超时。因此该项也恢复串行，保留原恢复、故障和超时断言；具体原因尚未确认，不将它直接归因于磁盘负载。最终保留 37 项并行、2 项串行，重新执行验证和对照。

## 测量方法

基线保留本批开始前已有的未提交改动，不以 HEAD 替代。为单独测量并行化，最终基线和并行版本都包含上述 hook 修正和夹具初始化回调；Go overlay 中的三个文件只比最终源码少 37 处 `parallelFixtureTest(t)` 调用。其他源码相同，分别预先构建带 `integration` 标签的基线和并行测试程序。

同一组 39 个顶层测试每轮都实际运行，包含子测试共 87 项。使用 `-test.count=1 -test.parallel=8 -test.timeout=4m -test.v`，三轮顺序为原始／并行、并行／原始、原始／并行。计时是整个测试程序的墙钟，包含夹具清理，不包含编译；六次测量不与其他构建或回归重叠。编译期间的预热执行单列，不进入对照。

原始快照、overlay、两个测试程序、精确测试名、逐轮日志、`comparison.json`、复跑脚本和回归报告保存在 `.local/reports/p10-n4u2bcaz/`，不进入日常测试集。可用 `python3 .local/reports/p10-n4u2bcaz/compare.py` 复跑相同对照；`validate.py` 保存各项回归的准确命令。

## 最终结果

| 轮次 | 原始 → 并行 | 墙钟减少 |
| --- | --- | --- |
| 1 | 62.027 → 41.710 秒 | 32.8% |
| 2 | 55.810 → 37.866 秒 | 32.2% |
| 3 | 58.079 → 38.913 秒 | 33.0% |
| 中位数 | 58.079 → 38.913 秒 | 33.0% |

六次执行均为 39 项顶层、87 项含子测试通过，无失败或跳过。并行版本每次记录 37 次槽位持有及释放。初次 39 项并行的对照保存在 `initial-39/`，38 项版本的失败对照保存在 `attempt-38/`；两者均不算最终版本的性能结论。

四槽没有带来四倍加速。同一组 37 项的三轮槽位持有时间累计为 117.916／112.908／117.223 秒，相应串行用例 elapsed 累计为 55.590／50.660／52.410 秒；并行让单个夹具耗时增加，存在明显资源争用，本轮未进一步区分 CPU 和磁盘份额。三轮最长槽位等待分别为 5.773／5.289／5.781 秒，排队发生在创建夹具和其超时上下文之前。不能将含排队时间的测试 elapsed 相加解释为套件墙钟，也不由本组收益推算整包收益。

## 回归验证

以下结果来自最终的 37 项并行版本。定向验证使用 `integration` 标签，整包预算使用默认构建标签的核心包：

| 验证 | 范围 | 结果 |
| --- | --- | --- |
| 单并发 | 本批 39 项，`-parallel=1 -count=1 -timeout=4m` | 39 项顶层、87 项含子测试全部通过，无跳过；包耗时 60.250 秒 |
| 定向 race | 本批 39 项，`-race -parallel=8 -shuffle=67890 -count=2 -timeout=6m` | 78 项顶层、174 项含子测试全部通过，无 race 报告或跳过；包耗时 86.073 秒 |
| vet | `go vet -tags=integration ./internal/room` | 被 6 处既有的 `Author` 未命名字段初始化告警阻挡；基线 overlay 复现完全相同的诊断 |
| Room 核心整包 | 默认标签，`-count=1 -timeout=12m` | 包运行 720.842 秒后超时，命令墙钟 732.891 秒；尚未达到 12 分钟目标 |

整包超时前有 1,219 项顶层测试通过，含子测试共 2,697 项通过，24 项按既有开关跳过，没有已记录的业务断言失败。超时时还有 241 项顶层测试暂停等待，顶层并行阶段尚未开始；当前测试进入 `TestServiceMaintenanceSerializesBackgroundCleanupAndUpgrade`。因此本次不能报告 Room 整包通过，也没有验证本批与全部已存在并行测试混跑的完整结果。没有放宽整包超时或追加长窗口重跑，三轮切片收益不能替代这个未完成门槛。

vet 告警位于未修改的 `platform_lark_image_send_integration_test.go:110`、`room_action_images_integration_test.go:36`、`room_attachment_materials_integration_test.go:51` 和 `room_attachments_integration_test.go:120/242/285`，本批不修改这些文件。首次 39 项并行版本的整个续办测试族随机顺序两轮回归记录只保留为辅助历史，不替代最终源码验收。

准确的 39 项正则保存在本地 `selection.txt`，最终源码哈希在 `final-source-sha256.json`。使用 `python3 .local/reports/p10-n4u2bcaz/validate.py single race vet room` 可复跑对应回归；其中整包入口为：

```sh
go test ./internal/room -json -count=1 -timeout=12m
```

本批不扩大到 Input 升级、Session、独立 Manager／Store 或协作恢复；这些候选需逐批重新检查隔离、争用、单并发及 race，不能直接批量推广。没有修改或重启 macOS、Linux 日常服务。
