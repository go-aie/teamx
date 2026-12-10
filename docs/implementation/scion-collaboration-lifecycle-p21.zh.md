# 协作代码评审 P2.1：生命周期行为保真

日期：2026-12-10。对应[方案 P2.1](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md#113-p2建立安全接入点)。基线为 HEAD `beea69f86220c48f830e077bebf64c3076cb3f66` 加已有工作区；实施期间另有 P2.2 修改，保留其独立策略、格式及旧 Runner 拒绝逻辑，不将其算入 P2.1 成果。

**P2.1 已完成，原生命周期回归通过。** 本项拆分原生命周期的消费判定，不增加业务动作，不接通新代码策略。原 Runner、维护循环、Room／MemberAgent、私有责任及物理结清 owner 保持原链路。

## 判定边界

`internal/app/collaboration/lifecycle.go` 集中保存以下相互独立的决定，原持久阶段和值不变。

| 消费位置 | 判定与保真边界 |
| --- | --- |
| 编码准入 | `codingPhaseAllowed` 与不可变 admission 快照只允许原 running／waiting／needs_attention；原暂停优先、租约安全余量和事实新鲜度继续生效 |
| 汇报与业务输入 | `canReport` 与 `acceptsBusinessUpdates` 各守原条件；delivery_ready／blocked 可汇报，不因此获得编码准入 |
| 原作者阶段结束 | `CodingEnded` 表达旧 completed／submitted／released／rejected；`Terminal` 仅保留旧调用兼容语义，生产消费改用具体判定 |
| 原执行权维护／观察 | `needsClaimMaintenance`、`needsClaimObservation`、`canRefreshTaskFacts` 区分续租资格、责任观察和事实回写；不以业务成功、暂停或本地结清替代责任有效性 |
| 业务完成 | `BusinessCompleted` 仅表达保存的 completed；依赖版本与进度投影仍各自检查原生事实、准确版本和验收证据 |
| 归档 | `CanArchive` 要求 completed／released／rejected 且 LocalSettled；Room 自动退役、管理入口、事务恢复和运行时退役共用该条件 |

旧 submitted 已结束编码，但没有完成任务，也不能退役或释放并发名额。其原协议不续 editing claim、不恢复模型；显式停止仍沿原私有责任执行 release_submission。普通宿主 Close 不主动消费 submission。新策略将来需按 Authority 的维护／观察合同扩展该路径，不能把旧规则直接当作新评审生命周期。

旧 TaskClaims 的 30 秒安全余量与 2 分钟续租阈值提取为具名函数，Admitted 不再内联租约公式。此处仍是旧有租约协议，不冒充无租约来源的能力接入，不填写虚构 ExpiresAt。观察新鲜度的比较边界保持原实现。

## 回归与验证

新增 v1 生命周期矩阵，覆盖编码、维护、观察、完成与归档的不同含义，以及物理结清／暂停和私有引用缺失。编码窗口用例固定 30 秒、2 分钟和 1 分钟边界；汇报与编码分离、外部暂停优先及恢复前默认拒绝保留。

新增旧 submitted 责任恢复用例：刷新／Recover 不修改原生责任、continue 被拒、原 Assignment／私有引用／输入 Seq 保留；显式停止只执行一次 release_submission，最终 released 可归档但不标记业务成功。现有 Room 的实际 HTTP／CLI 评审交付用例补查管理和运行时两个退役入口均拒绝 submitted。

验证结果：

- `go test ./internal/app/collaboration/... ./internal/architecture -count=1 -timeout=3m`：通过。
- `go test -race ./internal/app/collaboration/... ./internal/architecture -count=1 -timeout=3m`：最终工作区复验通过。
- `go test -race -tags=integration ./internal/room -run '^(TestRuntimeRecovery|TestDirectConversation|TestRoomWithoutDirectFields|TestDefaultAssistantInitialEnableAndPauseSurviveRestart)' -count=1 -timeout=4m`：通过，覆盖普通入口及后台恢复。
- `go test -race ./internal/room -run '^(TestCollaboration|TestPrepared)' -count=1 -timeout=10m -v`：通过，用时 418.966 秒，包含新增 submitted 两个退役入口的检查；没有 race 报告。
- 相关 Go 文件 `gofmt -l` 与 `git diff --check`：通过。

首次改动前回归的核心部分通过，Room 部分失败；首个失败只有通用 500，随后大量 TempDir／快照写入明确报 `no space left on device`，该轮不能作为行为基线通过证据。随后 Room race 和单项编译也受磁盘不足影响，均保留失败日志；不能以其中的级联失败判断产品回归。确认 Go cache 格式、冷文件时间／身份及精确 lsof 占用后，清理 55 个可再生旧缓存文件约 4.1 GiB，再重跑所需检查，没有清理工作区数据或验收证据。

私有检查记录保存在 `.local/scion-code-lifecycle-p21-20261210/`，包含首次失败、核心验证、最终 Room 结果及缓存清理清单，不纳入提交。

## 后续与实际采用

本项不处理准确代码准备的跨 I/O 锁拆分；原 Begin 的控制／状态锁边界保持不变，该问题仍由 P3.1 解决。P2.2 的绑定、授权和格式、P2.3 的正式装配汇合分别验收；P2.1 通过不代表 P2 全阶段完成。

Scion 目标保护、安全收尾仍依 P1.3 记录为未通过，不开放原生合入或完整新策略。没有执行真实 Hub／模型／浏览器／安装归档验收，没有远端业务写入、提交或部署；Mac 和 Linux 日常服务均未采用本次修改。
