# M1：GitLab 项目读取的贡献式装配

日期：2026-12-04。基线：`6b4dce0afe28` 加开工工作树。对应[完整模块化方案 M1](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。已有文档／测试重构、未跟踪方案和测试文件保留；没有部署、修改日常服务、改变产品默认配方或执行真实平台写入。

## 实现与原 owner

GitLab 应用包的 `projects.go` 现在拥有项目请求严格解码、搜索／页码解释、成员返回投影和 CLI flag／帮助。`Definition.Queries` 将普通人类列表、成员列表和历史成员别名与同一个 `projects` 操作静态关联；该操作经 `BindAccountQuery` 的列表适配绑定已有 `Accounts.SelectionQuery`，继续复用 `ListProjects`、原生诊断、`SelectionAccess.Read` 和原 OAuth lease。原 M1 也将精确核验接入该列表贡献；后续有限收敛已将其移回成员配置流程，仍复用 `GetProject` 和同一核心账号查询围栏。

唯一 Catalog 校验声明、复制切片，并按选择提供路径和命令。公开 `account.Declaration.Queries` 通过现有 Extension 转换进入同一 Catalog；其 Bind 不暴露完整内部运行时。Space 的现有连接绑定阶段只绑定一次查询。未引入新的读取访问模型、选择记录、持久目录、凭据缓存或 writer。

Room 的 `queryAccount` 保留两个入口原有的主体准入、busy、账号快照／连接版本、40 秒上限、Call 注册和返回前复查；成员入口额外保留原成员账号复查。核心独立读取原请求的主体及账号目标，平台适配不能改写它们。底层读取和 lease 真正返回后才 Finish；取消、超时、成员变化或版本变化后的晚结果不会发布。普通查询不要求 SourceSeq、订阅、工具绑定或选择记录。

`Author`／`Caller`／`ServiceInfo` 的值定义归入中立 `internal/identity`，Room 保留薄别名，wire 和持久字段不变。此举使静态请求合同不反向依赖 Room。原 8 处 Author 位置字面量同步改为字段名写法，避免跨包别名触发 vet；附件／文件读取回归通过。

## 删除与复杂度

删除 `platform_gitlab_projects.go` 中的旧项目 handler、列表算法和专属准入函数；公共错误 writer 单独保留。移除 `management.go` 的专属项目路由引用、`platform_member.go` 的项目列表分支／分页解释，以及公共 CLI 中的项目帮助、flags 和路径分派。Room 的 GitLab native reader 接口不再声明项目搜索／列表／GetProject 方法。

新增的是一个普通查询静态声明族、一个复用 SelectionQuery 的宿主桥和一个 flag／HTTP CLI 桥；没有平台私有服务图。宿主桥仍区分原人类与成员准入，并保留其不同错误编码。后续迁移应按真实调用族扩展，不自动推广为所有平台流程的通用执行器。

## API、CLI 与排除范围

- 所选 GitLab 保留人类 `/v1/platform/gitlab/projects`、成员 `/v1/platforms/projects` 和 CLI `platforms projects` 的字段、分页、响应及错误。
- 历史 `/v1/platforms/member/projects` 仍能通过原直接管理入口进入；Agent 执行凭据继续只许可原顶层成员路径。
- 未选 GitLab：上述项目路由返回 404，命令不注册；HTTP 的共同认证和 same-origin 检查仍在前面。已编入但部署禁用仍由原服务端 gate 拒绝。
- 原人类项目入口继续使用普通 API 错误格式；成员入口继续使用平台查询诊断。没有借迁移统一或放宽二者。
- 空组合无项目应用适配和原生 ListProjects／GetProject 符号；旧 Room 项目 handler 在所有候选中消失。其他 GitLab 授权／通知及飞书／Scion 实现仍在明确的 M1 残留清单中。

`testdata/platform-matrix/m1-residuals.json` 保留实际残留文件／专属处理符号／值合同，探针同时输出观察值。共享消费者中的平台分支仍按方案属于 M2，不能由文件名清单或本批通过推断完整排除。

## 验证

定向用例覆盖声明冲突与快照、公开声明转换、空组合 API／CLI、搜索／分页、身份／成员／版本／busy、严格请求、原生错误、执行凭据围栏、取消／超时后的物理完成、晚结果丢弃、撤权、历史回执不查询重开及 Calls／Space 关闭回归。

以下检查通过：

```sh
go test ./internal/architecture ./extension ./platform/... ./internal/app/platforms/... ./internal/app/extensions ./internal/app/builtinplatforms/gitlab -count=1
go -C build test ./...
node scripts/generate-delivery-policy.mjs --check
node scripts/check-packaging.mjs
go vet ./internal/app/platforms/... ./internal/app/extensions ./internal/app/builtinplatforms/gitlab ./platform/... ./internal/room

go test -tags=integration ./internal/room -parallel=2 \
  -run '^Test(AccountQuery.*|GitLabProject.*|SelectedGitLab.*|GitLabMemberProjectReceipt.*|PlatformCallRevocation.*|PlatformMatrixPopulatedRecovery.*|SpaceRuntimeShutdownTimeout.*|PlatformMemberCurrent.*|PlatformConnect.*|SavedLarkUnknownAction.*)$' \
  -count=1 -timeout=5m

go test -race -tags=integration ./internal/room \
  -run 'TestAccountQuery|TestGitLabProjectPicker|TestSelectedGitLabReadRuntime|TestPlatformCallRevocation' \
  -count=1 -timeout=5m

go test ./internal/room \
  -run 'Test(Attachment|RoomAttachment|Storage|WorkspaceFile|WorkspaceMessage)' \
  -count=1 -timeout=3m
```

定向集成用例耗时 93.829 秒，M1 race 耗时 10.032 秒，身份类型相关回归耗时 20.797 秒。race 覆盖最终查询／访问逻辑；随后的 Author 字段名写法由 vet 和附件／文件回归验证。原有项目、OAuth lease、精确核验及历史回执场景继续通过。

独立公开入口的三份最终候选均为 `smoke-passed`，由现有验收器运行：

```sh
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output /tmp/teamx-m1-accepted-none-20261204 --platforms
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output /tmp/teamx-m1-accepted-gitlab-20261204 --platforms gitlab
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output /tmp/teamx-m1-accepted-default-20261204 --platforms gitlab lark scion
```

目录以 0700 新建，保存实际依赖图、未 strip 二进制、nm、API／CLI／进程烟测和生产 Go／embed 输入摘要；构建前后的输入逐项一致。每份顶层 `result.json` 关联组合及候选摘要，具体 `m1-query-probe.json` 列出实际符号和残留。空组合三个项目路径均为 404；GitLab 单选及原默认三个路径均为 405（仅支持 POST），受控组件／集成用例验证成功 POST 的业务结果。CLI help 随选择存在或缺失，静态检查与 help 不获取账号、目录或原生程序资源。

全量普通 Room 回归 `go test ./internal/room -count=1 -timeout=5m` 达到包级 5 分钟上限，不能报告全量通过；超时时堆栈位于原生授权等用例。`TestNativeAuthorizationRefreshCoalescesAndPreservesEvidence` 单独复验通过（0.860 秒），这只说明该单例可通过，不据此断言全量超时原因或整个套件健康。专项日志保留在本地 `/tmp/teamx-m1-final-{integration,race,vet}-20261204.log` 和 `/tmp/teamx-m1-identity-regression-20261204.log`。

实际归档、真实平台／模型、浏览器及 Linux 部署不在本批验收范围；前端与资源格式未改，产品交付默认值留 M4。M1 在本读取调用族的受控行为和三组合产物范围内完成。

## M1／M2a 后的有限收敛

2026-12-04，按后续阶段会复用的边界收窄当前实现：

- 公开 `account.Query`／`QueryResult` 改为普通搜索／分页和候选合同，不再别名 Selection 的输入、草稿、提交和项目／聊天证据类型。`QueryAccess` 继续复用已有已准入访问，不新增另一套访问模型。
- 内置 `BindAccountQuery` 只把普通列表适配到已有原生 `SelectionQuery`；GitLab／Scion 的算法、分页、诊断及访问实现保持。
- GitLab 精确项目核验由成员配置的 `verifyGitLabMemberProject` 发起。核心私有 `readQueryAccount` 复用原主体、版本、Call 和返回前复查，仅在锁外执行读取；不暴露提交／存储回调，不创建选择记录，也不要求普通列表贡献存在。
- Scion 的 `LegacyMember` 保留现有 schema 4 参数、配置和回执协议；CLI `Authentication` 保留自己的固定原生授权形状。账号访问机制和按来源选择的 Workspace 接点按主方案留给相关 M2 调用族，不在本批增加统一框架。

本次验证：

| 检查 | 结果 |
| --- | --- |
| `go test ./internal/app/... ./extension ./platform/... ./internal/architecture -count=1` | 通过，包含公开声明转换、各平台应用和依赖边界 |
| Room 定向 integration，`-parallel=2 -timeout=5m` | 通过，50.899 秒；覆盖 AccountQuery、GitLab 项目／核验／回执、所选 GitLab／Scion reader、Scion 授权／撤权／通知／Workspace、Calls 撤权和 Space 关闭超时 |
| Room 定向 race，`-timeout=4m` | 通过，9.510 秒；覆盖 AccountQuery、无列表贡献的精确核验、账号撤权、所选 Scion reader 和 Call 撤权 |
| 相关应用、公开平台包和 Room 的 `go vet` | 通过 |
| 独立公开入口：空组合、GitLab 单选、Scion 单选 | 三份均 `smoke-passed`；依赖、未 strip 符号、路由／CLI、原生调用围栏和源输入一致性检查通过 |

新增回归 `TestGitLabMemberProjectVerificationWithoutListContribution` 从正常成员通知入口验证：没有列表贡献时，项目 ID／路径不匹配仍拒绝且不保存配置；匹配时核验和成员提交成功，不创建 Selection，所有 Calls 结清。原列表的身份、诊断、取消／超时及晚结果检查继续通过。

独立入口证据位于 `/private/var/folders/kd/j6whw59n4qv4_7_0q7lzbz8h0000gn/T/teamx-query-convergence-qqhjidw3/{empty,gitlab,scion}/result.json`。本次结果只覆盖上述源码和候选；没有重跑完整 M2a 资源／浏览器矩阵、真实平台、归档安装或 Linux 服务验收，没有提交或部署。
