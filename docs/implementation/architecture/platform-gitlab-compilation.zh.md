# P2r.2e.1：GitLab 编译边界闭合

日期：2026-12-02。基线为 `eba6b6886fd5498fa5f8d2ea7e46335871f0848d` 加既有工作树，保留其中的 2d 保存／升级及其他改动。**2e.1 已完成；2e.2／2e.3／2e.4 与 P5 尚未完成。**

## 纯类型闭包与生产改动

新增 `internal/platform/gitlab/types`，只定义跨项目查询、HTTP 分页和冻结成员回执共享的 `Project／ProjectPage`，没有 import。原生 GitLab 包保留朝向纯定义的别名；Room 的读取接口、旧项目查询和成员回执直接使用纯定义，`ReadAPI／APIResponse` 复用已有 `gitlabauth` 合同。未复制 SDK、查询实现或凭据状态。

人工项目浏览、成员精确 ID／路径核验与 Selection 继续调用同一所选 `Accounts.ListProjects／GetProject`；远端项目解析、路径校验、分页规则和限额仍由 GitLab 原实现负责。核心的 `gitlabAccountRead`、OAuth token lease、Call 登记／结清、锁外执行及账号／成员版本复查未改动。缺少所选运行对象继续拒绝，没有原生或全集回退。

原 `ProjectReadErrorCode` 分类及 HTTP 状态投影由 GitLab Accounts 适配转换成已有的 `platformtools.ReadError`，保存原生 Cause；旧成员与 Selection HTTP 出口只读取中立诊断，不再导入 GitLab 解释错误。401／403／404／429、无效响应、取消和超时维持原 code 与状态，GitLab 错误不交给飞书原生分类。人工项目 HTTP 的原错误处理入口保持。

`platformGuidanceReader` 直接判断已有 `registry.UnavailableOAuthApplications`，移除只为 `gitlaboauth.Disabled` 别名引入 OAuth 实现的路径。没有新增 availability 服务、缓存或运行状态。本批没有 GitLab 客户端桥需要删除；飞书 `larkClients` 桥留在 2e.3。

保存字段、schema、null／省略、严格解析与回执校验不变，无需磁盘格式迁移。兼容样本沿既有测试及冻结 Project JSON 验证：项目精确 ID 与路径、分页返回、冻结 Project、重复提交、Selection 重开回执及成员 unknown 重开不重放。

## 验证与证据

`testdata/platform-matrix/acceptance.py` 增加可选 `--platforms`，省略时仍执行原八组。仅显式允许已检查闭包的 `internal/platform/gitlab/types`，并在依赖门槛中复核它的实际传递依赖，禁止 TeamX 实现及网络／进程包；没有放宽整个平台前缀。生产架构测试同时覆盖 boot、所有 Room 消费者及该纯包，防止后续文件或传递依赖重新带回 GitLab。

本批两个公开入口都在独立 module 中通过公开 Compose／boot 实际构建和启动：

| 入口 | 结果与证据目录 |
| --- | --- |
| 飞书＋Scion（排除 GitLab） | 依赖门槛、构建、声明／help、新根启动、Room 创建／打开、平台／工具发现与退出通过；`.local/acceptance/platform-matrix-2e1-gitlab-excluded/` |
| GitLab＋飞书＋Scion | 完整所选入口的构建与相同新根 smoke 通过；`.local/acceptance/platform-matrix-2e1-full/` |

排除 GitLab 的入口不含 GitLab 原生运行包、OAuth 实现、builtin 或应用适配。两个入口的服务退出码均为 0，没有平台 CLI 执行；排除组合没有 GitLab 私有目录。完整入口不据此声明全部三平台业务验收完成。

组件、架构与定向 integration 验证通过，覆盖原生分页／精确 ID、所选读取与原 lease、浏览不创建订阅、撤权丢弃结果、成员版本变化、缺能力拒绝、配置／来源保持、旧回执及重开恢复和单 Room 部署能力摘要。新增 `TestGitLabMemberProjectReceiptReopensWithoutQuery` 将原 Project JSON 形状写入有效回执，重开后移除所选查询能力，验证原操作仍可恢复且文件字节不变。新增 `TestSelectedGitLabProjectDiagnosticsRetainHTTPAndCause` 逐项比较 List／Get 经所选适配到真实 HTTP 错误 writer 的状态和 JSON，并检查原生 Cause 可发现。

定向 race 验证通过，覆盖原 lease、撤权、候选失效、并发提交／取消、重开回执与成员账号变化。共享错误出口的飞书成员配置／重开及文档／保存目标回归和 GitLab 同实例多账号选择也通过。

代表复验命令（输出目录须尚不存在）：

```sh
go test ./internal/platform/gitlab/... ./internal/platform/gitlabauth ./internal/app/builtinplatforms/gitlab ./internal/architecture -count=1
go test ./internal/room -run '^TestSelectedGitLabProjectDiagnosticsRetainHTTPAndCause$' -count=1 -timeout=45s
go test -tags=integration ./internal/room -run '^TestGitLabMemberProjectReceiptReopensWithoutQuery$' -count=1 -timeout=90s
go test -tags=integration ./internal/room -run 'Test(GitLabProjectPicker.*|SelectedGitLabReadRuntimeUsesOriginalLease|GitLabProjectSelection.*|GitLabProjectConfiguration.*|GitLabMember.*|SingleRoomCapabilityProjectionUsesSelectedDeployment|SelectedGitLabControlPlaneIsPureAndExcludedBeforeIO)$' -count=1 -timeout=180s
go test -race -tags=integration ./internal/room -run 'Test(SelectedGitLab(ReadRuntimeUsesOriginalLease|ProjectDiagnosticsRetainHTTPAndCause)|GitLabProjectPickerDiscardsRevokedAccount|GitLabProjectSelection(RejectsStaleOrUnauthorizedCandidates|ReceiptSurvivesRestart|ConcurrentSubmitAndCancelKeepReceipt)|GitLabMemberAccountChangeAfterDesiredSaveStopsCollectorWrite)$' -count=1 -timeout=180s
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output .local/acceptance/platform-matrix-gitlab-excluded-new --platforms lark scion
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output .local/acceptance/platform-matrix-full-new --platforms gitlab lark scion
```

## 停止点

2e.1 的 GitLab 排除项已独立闭合；飞书及 Scion 的原生依赖仍在，其他六组本轮没有重跑，历史八组合失败记录保留。下一批为 2e.2，八组合完整联合验收归 2e.4。

新根入口测试没有账号或订阅；它不证明有账号 worker／凭据恢复、三平台旧数据缺能力保护或 `LookPath／stat` 存在性探测。这些联合证据与 P5 资源／归档另验。本批没有真实平台／模型／浏览器、Linux 或发行包验收，没有部署、迁移日常数据或远端业务写入。
