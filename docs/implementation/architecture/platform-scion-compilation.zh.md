# P2r.2e.2：Scion 编译边界闭合

日期：2026-12-02。基线为 `eba6b6886fd5498fa5f8d2ea7e46335871f0848d` 加既有工作树，包含 2d 与 2e.1；其他改动保留。**2e.2 已完成；2e.3／2e.4 与 P5 尚未完成。**

## 纯类型闭包与实现

`internal/platform/scion/types` 只定义 RepositoryEvidence、Repository、RepositoryPage 和原仓库名称校验规则，唯一直接依赖是 `strings`。原生包保留 Repository／RepositoryPage 别名；旧仓库查询与所选 Accounts 的跨包签名使用纯类型。

实施时发现，原 `settings.RepositoryEvidence` 所在包经通用 notification／tool 依赖带入 `os/exec`。为使新 types 的实际闭包保持纯值，将该原定义及其名称规则整体下移至 types，settings 保留原 API 别名与校验委托；未复制一套证据、改变字段或放宽规则。Binding、QueryScope、WorkitemsSourceID 仍由原 settings 提供，原 NativeExecute 合同归到 QueryScope 旁，原生包保留别名。该归属调整不要求重构整个 settings 包。

Room 的 `scionReadRuntime` 只要求真正消费的 ListRepositories；旧仓库查询继续使用所选 Accounts，Selection 仍共用同一原生列表及精确仓库核验。原人工／成员接纳、固定 owner／target／账号、通知执行 Call、锁外查询和结果返回前的绑定／版本复查保持。`PrepareCredentials` 与 `NativeErrorCode` 从列表读取合同移除，但保留 Accounts 实现及通知执行／错误投影的实际消费者；没有删除凭据准备、进程取消或物理结清。

成员通知提交使用原 settings.WorkitemsSourceID，移除只为来源常量导入 Scion 原生包的路径。仓库创建时间仍是精确身份的一部分；选择与通知读取继续使用 live directory 的 Read 权限链，未改为要求 Admin 的 `repo info`。

`internal/workspace/scion/config` 承接原 Normalize／名称规则，只有 `errors`、`net/url`、`strings` 和中立 `internal/workspace` 合同。Room 的静态校验直接调用该包，原生后端 Normalize 保留委托；Clone、Check 及本地工作副本检查仍留在后端。HTTPS、主机小写、单个末尾斜杠、大小写敏感路径、分支与长度规则、保留 `.git` 后缀等语义均保持，Workspace 规则与通知仓库名规则继续分别维护。

实际依赖核对证明：types 没有任何 TeamX 传递依赖，config 只有 workspace 中立合同；两者均不含 Scion 运行、后端、账号／凭据、网络或进程执行包。`net/url` 的标准库依赖经 fmt 包含 os，因此验收区分直接 I/O 引用与纯 URL 解析的标准库传递依赖，不把后者误算成后台执行。

没有新增运行分派器、缓存或客户端桥。原配置、通知 schema 1、成员 schema 4 与 Selection JSON 不变，无需磁盘迁移。旧样本与恢复沿既有通知／成员 unknown、共享目录／冻结选择及 Workspace 配置兼容测试验证。

## 验证与证据

生产架构检查覆盖 boot、所有 Room 消费者及两个新纯包；矩阵验收器仅显式接受已检查的 types／config，并复核其真实传递闭包，config 只允许依赖中立 workspace。Scion 后端所有其他子包仍按实现检查，没有放宽整个平台或 Workspace 前缀。

| 公开入口 | 独立 module 构建／依赖／新根 smoke | 本地证据 |
| --- | --- | --- |
| GitLab＋飞书（排除 Scion） | 通过；不含 Scion 原生运行、builtin／应用适配或 Workspace 后端 | `.local/acceptance/platform-matrix-2e2-scion-excluded/` |
| GitLab＋飞书＋Scion | 完整入口构建及新根 smoke 通过 | `.local/acceptance/platform-matrix-2e2-full/` |

两组均通过静态声明、离线 help、新根启动、Room 创建／打开及平台／工具发现；退出码均为 0，没有平台 CLI 执行，排除组合没有 Scion 私有目录。当前 `go list -deps ./boot` 的三个平台原生运行实现中仅剩飞书；GitLab／Scion 及 Scion Workspace 后端均已排除。

组件与架构验证覆盖 Scion 原生列表／准确名称和创建时间、嵌套 namespace、截断与分页、permission_denied 分类，以及 Workspace 原生元数据、克隆与目标保护。新增纯配置测试覆盖 HTTPS、主机小写、路径和分支、后缀保留及非法输入。

定向 integration 覆盖：所选列表和缺能力拒绝、人工／成员共享查询、草稿变化后的迟到结果拒绝、仓库重建证明、Read 权限与权限失败、成员来源／回执／重开、凭据恢复及取消结清、Workspace 配置兼容、远端身份／分支预检、错误目标、缺所选 Workspace 能力及克隆取消。所选仓库 reader 测试移除 Accounts 嵌入，只提供列表方法，直接验证收窄后的读取合同。

上述关键身份、迟到结果、所选能力、成员重开、凭据取消结清和 Workspace 预检／取消用例另经定向 race 验证通过。

代表复验命令（输出目录须尚不存在）：

```sh
go test ./internal/platform/scion/... ./internal/app/builtinplatforms/scion ./internal/workspace/... ./internal/architecture -count=1
go test -tags=integration ./internal/room -run 'Test(SelectedScionRepositoryReader|SelectedWorkspaceApplicationsRetainAccountCallsAndMissingCapabilityProtection|ScionRepository.*|ScionMember.*|ScionWorkspace.*|WorkspaceBackendPreflightBeforePlatformOrMutation|ScionNotification(CredentialRecovery|CancelSettlesPrivateCredentials))$' -count=1 -timeout=180s
go test -race -tags=integration ./internal/room -run 'Test(SelectedScionRepositoryReader|SelectedWorkspaceApplicationsRetainAccountCallsAndMissingCapabilityProtection|ScionRepositorySelection(ReadableWithoutAdminAndPermissionFailure|RejectsRecreatedAndChangedDrafts|SharedDirectoryAndImmutableRecovery)|ScionRepositoryCandidatesRecheckDraftAfterNativeRead|ScionNotificationCancelSettlesPrivateCredentials|ScionMemberUnknownSurvivesRestart|ScionWorkspace(RefAndIdentityPreflight|CloneCancelSettles|ConfigCompatibility))$' -count=1 -timeout=180s
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output .local/acceptance/platform-matrix-scion-excluded-new --platforms gitlab lark
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output .local/acceptance/platform-matrix-full-new --platforms gitlab lark scion
```

## 停止点

Scion 编译排除项已独立闭合；下一批是 2e.3 飞书。旧八组合失败记录保留，其余组合与全部适用业务证据留 2e.4，不将两个入口的 smoke 等同于完整联合验收。产品嵌入资源、归档与安装仍由 P5 证明。

本批没有真实平台／模型／浏览器、Linux 或发行包验收，没有部署、迁移日常数据或远端业务写入。新根没有账号／订阅，CLI 哨兵不追踪 `stat／LookPath`；有账号 worker、缺能力旧数据及程序探测的完整组合证据仍按原计划验收。
