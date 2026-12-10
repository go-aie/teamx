# P3.8a：保留原 claim 的受限组合与最小接入

后续状态：P3.8b 已完成同一固定受限组合的正式入口与联调收口，见[P3.8b 记录](scion-collaboration-code-integration-p38b.zh.md)。本文件保留当轮状态及证据；P4 与日常服务采用仍未完成。

日期：2026-12-10。采用[主方案](../SCION-COLLABORATION-CODE-REVIEW-AND-MERGE-PLAN.zh.md)第 9.4 节调整后的范围：正常闭环、已保存成功回执的恢复和异常安全阻塞；关闭结果无证据时的自动恢复后置。原轮按完整自动恢复标准停止的[探针记录](scion-collaboration-code-restricted-claim.zh.md)保持历史结论。

本轮完成该受限组合的有界真实探针及最小适配／执行宿主接入。证明范围是下述固定隔离组合及相关组件；不是正式入口、真实模型或发行／部署验收。完整策略 launch 仍关闭，后续为 P3.8b，再进入 P4。

## 固定组合及隔离边界

| 项目 | 实际使用 |
| --- | --- |
| 系统 | macOS arm64；独立回环端口和 PostgreSQL 14.12 数据目录 |
| CLI | 仓库固定官方 `scn 0.1.33`，SHA-256 `ae7ada57320b4322f105c6cd69508962f6a582e2b1e58b0f59144d147bd60008`；未升级 lock |
| Core | 官方 `scion-server-v0.1.35-aarch64-apple-darwin`；二进制 SHA-256 `108edd1fbf2f67b6b7ae9a09b571e0c435c8ea88ac2452c6fee25b692c604dd9` |
| Hub | 从官方固定源码 `c1af3615f334d232774c0e9e45cd5004da2aef39a813ca68a9f074b763f605433d` 执行 `cargo build --locked -p scion-hub`；二进制 SHA-256 `0bd645421b00d47fa48031f42148703449e9653a74e9336ec6148669b64ba21e`，不将源码 workspace 的版本号当作 Hub 发行版本 |
| 官方源码归档 | SHA-256 `98a5e3234c1d5f214eb5be1c586bbe25069b6af1989d15ab921b407b4e0b2d1e` |
| Core 官方发行归档 | 已对照官方 `.sha256` 校验：`535095ee2e29e8f3962b7ba53a74adad4be9a60b3ef054b99b6d1caa8f2e3811` |
| TeamX | 当前 HEAD `a900afd870d455547a4f6a71e27521dece528a97` 加混合工作区；未建立 P4 冻结候选，也未提交本轮修改 |

所有仓库、Issue、Review、保护规则、token 和 PostgreSQL 数据均为本轮本机合成对象。测试专用 TLS 前端使用独立 CA／叶证书，将官方 Core／Hub 组合为一个 HTTPS origin；没有放宽产品 HTTPS／凭据检查。系统 PostgreSQL 缺失 ICU 74 时，只在私有测试目录提取官方历史 Homebrew ICU bottle 并使用私有启动 wrapper，未修改系统安装。没有更改现场仓库策略或默认分支，没有重启日常服务。

当前公共 Hub 的 `review show` 缺少本适配所需的 `readiness`／队列详情，不能用批准数量或当前 `landed` 猜测其能力。适配在缺少 readiness 时不给 MergeAllowed；P3.8b 必须先核对实际运行组合的这些输出，不能将本机新 Hub 的证据挪用到现有公共 Hub。

## 真实探针与闭环证据

| 检查 | 结果与边界 |
| --- | --- |
| 直接准确目标权限 | 沿原轮真实直接路径证据；同主体、准确 repo/ref 的 `land` token，retarget 后未授权目标零推进，原目标 merge-commit 保留两亲本与源分支 |
| 排队／后台／重启 | 新建合成仓库，仅其目标启用 gate。受限 land 进入持久队列，排队时及 Core／Hub 同时重启后的 retarget 均拒绝；ReportGate 后只推进原目标，其他目标／main／源分支保持正确 |
| token 到期 | 2 秒原生 token 到期后不能启动 land，两目标均不推进；不换宽凭据补做。正常合入 token 固定 10 分钟，不自动轮换；原收尾／释放 owner 撤销并清理私有正文 |
| 原生请求恢复 | Review `op-status` 的 `queued=true` 是原接收回执，不会在后台完成后变成 landed；必须核对该 Review 的原 Core request 状态及真实两亲本。已取消／reopen／重排队的生命周期不能冒充旧请求结果，复杂历史队列保守 unknown |
| 保留原责任与返工 | 真实 Create Review → EnterReview → 原 Review 恢复编辑 → 再 EnterReview，仍使用原 run/fence；评审时无 EditCode 授权，原维护循环可 heartbeat；land 后原 claim 仍 owned，未执行 native submit/resume 或重新认领 |
| 丢 land 响应 | 直接与排队两条真实路径在服务已接受后丢响应；重建适配器，排队路径再重启 Core／Hub，沿原请求只读恢复；每个意图 land POST 仍为一次 |
| 原 claim 正式收尾 | 从独立 clone 确认准确实际合入版本及文件内容，再以原 run/fence PATCH 准确 Issue 为 completed。保存成功回执后重建适配器可只读核对；外部 reopen/reclose 使旧成功证据失效 |
| 缺关闭证据 | 真实 Hub 已完成但 close 响应被丢弃，以及成功回执保存失败，两种情况跨适配器重建仍 unknown；重复 Complete 不再 PATCH，不从当前 completed 推定原请求成功 |
| 原 Runner 收尾串接 | 从上述真实步骤回执建立组件续行记录，通过公共 NewRunner、准确结果 Accept、原 FinishReceipt、真实 fenced close、成功持久化和本地 CloseWork；提前依赖查询拒绝，业务完成且本地结清后才返回准确实际合入结果。不是 UI/CLI launch 或真实模型旅程 |

身份、旧记录、claim 到期／接管、外部关闭仍留 claim、reopen、account generation 不同、暂停／停止及迟到结果等边界由对应适配／原 Runner 组件和 race 回归覆盖；原轮真实旧 fence 在 reopen 后被 `CLAIM_LOST` 拒绝的记录继续有效。没有将这些组件故障注入称为每一项均已在真实模型／浏览器完整旅程验收。

## 最小接入

- Scion 的 Authority／Repository.Bind／Reviews.Bind 通过原 Catalog 注册。组合检查要求三个独立绑定最终对应同一 Scion account/repository，使用官方只读 WhoAmI 确认同主体、未受限的 human 签发身份；CLI 未输出的身份字段不从名称猜测。缺组合能力仍拒绝。
- 原私有 claim 文件增加 `retained-claim/v1` 映射、原 account snapshot、最少阶段／原操作与成功关闭依据。旧 claim 不在读取或重启时升级。进入评审／恢复编辑仅改变原 TeamX 映射，不伪造 native submission/resume。
- 凭据和操作证据留在原私有 claim owner；land 只使用新签发的准确单目标 token，固定 merge-commit、不删除源分支，并携带原 Issue guard。发送前保存意图；丢响应后只读查询，不重放 land。正常完成／释放通过原账号撤销 token，过期正文清理。
- 正式关闭前先保存 pending，再用原 TaskClient 的 fenced REST close。只有准确成功响应已保存，InspectCompletion 才核对原 Issue 创建／关闭时间、关闭主体、完整有序生命周期及准确 Review/result；当前 completed 不能补造 Ack。未另建完成账本。
- Room 宿主按调用重建 Authority／Review／Repository 适配，沿原 Account Call／Workspace 桥执行及结清，不保存已结束的 SelectionAccess。指纹包含冻结绑定及三个实际 account/program snapshot。共享 MergeCoordinator 在首次接入前恢复所有 Room 的未决目标占用，不只恢复当前 Runner。
- 公开 NewRunner 在宿主确实装配完整固定能力后可进入该组件路径。正式 UI／CLI `collaborationManagedCodeWrites` 仍为 false；没有因此放开创建、准备、成员工具或完整策略 launch。

## 复验与清理

隔离启动器：[`scripts/scion-retained-claim-fixture.py`](../../scripts/scion-retained-claim-fixture.py)。它只接受显式二进制／源码与全新工作目录，启动回环 Core／Hub／数据库；重启先等待 Core 监听再启动 Hub。结束只清理自己的进程和私有凭据。

在独立终端运行启动器并显式传入 `--work-dir`、`--server`、`--hub`、`--cli`、`--proto-dir`、`--pg-bin`、固定源码 revision／归档 hash；需要时提供 `--pg-share`。就绪后：

```sh
TEAMX_SCION_TEST_ISOLATED_CONFIG=/absolute/new-fixture/config.json \
TEAMX_SCION_SUBJECT=probe-author \
go test -tags=e2e ./internal/platform/scion \
  -run '^TestNativeRestrictedQueueRestartRealHub$' -count=1 -v -timeout=3m

TEAMX_SCION_TEST_ISOLATED_CONFIG=/absolute/new-fixture/config.json \
go test -tags=e2e ./internal/app/builtinplatforms/scion \
  -run '^TestRetainedClaimManagedAdapterRealHub$' -count=1 -v -timeout=4m
```

最后在该 fixture 目录创建 `stop` 文件，并核对启动器退出、`settled.json`、数据库 PID 和 credentials 文件均已清理。未提供显式 opt-in 的普通测试跳过真实写入。

最终真实用例：原生队列／到期／重启 7.68s；应用适配五场景及原 Runner 正常收尾 16.31s，均通过。最终私有证据为 `.local/scion-restricted-continuation-20261210-runtime08/`：`provenance.json`、`adapter-evidence-1796913118525761000/`、`evidence-1796913246659951000/` 和 `settled.json`。Core／Hub 子进程及独立 PostgreSQL 已停止，credentials 已移除；DB 中仅有本机合成历史，正常收尾撤销 token，测试私有原文副本已移除。原生队列用例的 token／分支／任务清理另有其 cleanup 回执。

回归结果：

- `go test -race ./internal/platform/scion ./internal/app/builtinplatforms/scion ./internal/app/platforms ./internal/architecture -count=1`：3.108s／2.726s／1.375s／4.158s，通过。
- `go test -race ./internal/app/collaboration -run '^TestCode' -count=1 -timeout=10m`：189.431s，通过；包括原控制／未知结果／返工／最终授权／依赖门禁，完成恢复经公共 NewRunner 检查实际注入能力。
- `go test -race ./internal/room -run '^Test(Code|Collaboration|Scion)' -count=1 -timeout=12m`：428.032s，通过；最后宿主 `TestCodeExecutionHostUsesFreshOriginalCalls` 单独 race 复验 6.211s，通过。不是整个 Room 包或正式入口成功旅程。
- 最后指导／入口／宿主 `go test -race ./internal/room -run '^(TestCodeAssembly|TestCodeEntry|TestCodeExecutionHostUsesFreshOriginalCalls|TestUsageSkill)' -count=1 -timeout=3m`：15.904s，通过，正式入口仍写前拒绝。
- 本轮不改前端行为；未重复 P3.7 的完整前端／浏览器矩阵。代码格式、Python 启动器语法和 diff 检查通过。

原始日志：`/tmp/teamx-scion-restricted-queue-real-06.log`、`/tmp/teamx-scion-retained-adapter-real-08.log`、`/tmp/teamx-scion-p38a-{adapters-race-02,core-race,room-race,host-race,final-entry}.log`。

保留失败轮次：测试曾把 Review open+queued 投影当成 state=queued，把不可变 queued 接收回执当成最终 merged；后改为准确队列详情／Core 原请求，不放宽结果门禁。新增夹具也曾误用组合 TTL `10m0s`、将 commit ID 用作 clone 分支、使用 CLI 不存在的 close flag，以及同时拉起 Core/Hub 导致 Hub 启动先于 Core 监听。上述分别是夹具／调用形状错误；已改成原生参数、准确分支 clone 后核对结果及有序 readiness。原始失败目录／日志保留，没有据此宣称上游协议失败。

P3.8b 尚待正式创建、Workspace／成员／工具与 UI/CLI 全链路联调，并先核对实际 Hub 输出；P4 尚待同一候选上的非 Scion 解耦、真实 Hub／模型／浏览器／归档及实际部署组合。Mac／Linux 日常服务都未构建、部署或重启，未采用本轮代码。关闭无证据自动恢复仍等待 Scion 增强。
