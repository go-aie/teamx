# M3.1：账号访问与独立作者贯通

状态：**已完成 M3.1 本地阶段出口**。日期：2026-12-04。对应[模块化方案 M3.1](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。开工基线 HEAD `338b8d2427167fbda3fbd91be5a71fa318a6c6f8` 加现有工作树；开工时方案、测试拆分文档及部分测试已有未提交修改，均保留。本批没有提交、部署或修改日常服务。

## 实现、准入与完成边界

| 调用族 | 平台／作者职责 | 原宿主 owner |
| --- | --- | --- |
| 普通 HTTP 查询 | 公开 `account.Runtime.AccountHTTP` 严格解释原生路径、参数、headers、输出上限和结果；受控作者真正访问本地 HTTPS 服务 | Extension 转换、唯一 Catalog、Space 绑定后，查询检查 Caller、Room／Member、账号及版本；HTTP 仍使用原凭据 lease 与 grant writer，完整读取／关闭 body 后释放 |
| 普通 CLI 查询 | 公开 `account.Process` 提供固定 Program、环境映射、Prepare、输出上限和错误转换；作者只从单次 QueryAccess.Execute 使用它 | 复用 `tool.Process` 的环境过滤、私有临时目录、进程组取消／等待和清理；查询／Selection 的原 Call 覆盖整个执行，不创建新执行服务或通知订阅 |
| Scion 查询／通知 | 所选 Scion ConnectionRuntime 的 AccountProcess 复用原 PrepareCredentials、错误解释和输出限制 | 普通查询保留自身身份／Target／版本准入；通知另行保留 Target、订阅启用及账号准入，并保留原通知 Call；两者共用一个受限进程机制 |
| OAuth 与恢复 | 原生 Authorization 与 Source／Use 分别保持 Refresh、scope、application use 等协议；Directory 继续使用原队列及 Query／Verify | 沿原 oauthFlights、oauthLeases、registry、唯一 grant writer 和 Calls 执行；本批不合并授权状态机，不新增凭据存储、权限开关或任务 owner |

查询的访问函数绑定到本次 Call 的 context；平台传入不同 context 也不能脱离原取消信号。进程每次使用还核对冻结账号，结果返回前继续由原查询／Selection owner 复查主体、账号及版本。取消只发信号；Call 在底层请求或子进程、输出以及私有凭据清理实际返回之后完成。账号切换和成员撤权沿原控制门取消并等待旧 Call，晚成功不发布。

公开 Process 只接收核验 profile、冻结 Account 与本次私有目录，不接收完整内部 ConnectionRuntime／Definition、Room manager、Store、writer、锁或提交回调。Program 的宿主环境来自原 Space 绑定，查询请求不选择任意程序或环境。缺访问能力明确拒绝，不回退其他平台或账号。静态 Compose、Catalog 转换、extensions check 和 CLI help 不解析程序、不访问账号或目录。

## 删除路径

- 删除 `platform_selection_execute.go` 与 `Selection.ExecuteSource`；Scion 列表不再声明或查找通知来源取得 Execute。
- 将 NotificationApplication.Process 移到 ConnectionRuntime.AccountProcess；删除 NotificationProcess 及其通知层复制／校验。共用执行在 `platform_account_execution.go`；通知文件仅保留本业务的准入和 Call。
- 删除无调用的 `notificationRetire[T]`，将仅由夹具使用的 `notificationInspect[T]`／`notificationConfigure[T]` 移入 `_test.go`；平台的原生 Inspect 和升级消费者保留。
- 删除 Source access、账号读取、项目核验和引用读取透传中的失效 secret 参数，以及没有职责的读取结果再包装。其他真实凭据字段和使用者保留。

原路由、CLI 参数、schema、ResultVersion、精确对象核验和重复／unknown 不重放合同保持。新增作者的普通列表没有 Selection、Source、Tool 或 Input 声明，不改变 Workspace 与通知同型贡献查找；这些属于 M3.2。

## 验收入口与证据

复用 `testdata/account-platform/acceptance.py --queries-only`，不建立另一套平台矩阵。它把 `queries.go` 和其余公开作者源码逐字导出到独立 `example.com/teamx-account-platform` module，构建公开 Compose／boot 候选和真实进程 helper，再用 Go overlay／私有 modfile 将实际 Room 消费者绑定到该外部声明。根 go.mod／go.sum 不变，也不复制宿主处理器、账号或任务 owner。

```sh
python3 testdata/account-platform/acceptance.py --queries-only \
  --output .local/acceptance/platform-modularization-m31-20261204-verified
```

该目录保留独立 module、候选、helper、正常／race 命令回执、源码摘要与 summary。作者 HTTP 使用正常 native connect/application/authorize 及原 writer，CLI 使用正常 save/verify；人类 HTTP 和成员 CLI 得到实际本地 HTTPS／受限子进程结果，独立候选 CLI 使用原执行凭据访问正常成员路由。覆盖两账号、错误身份／版本、缺能力、禁用部署、刷新、取消、超时、版本晚结果、账号切换、成员撤权、Call／lease 的实际完成、私有凭据清理及重开。

第一批普通 Room 回归通过（48.351s），包括 AccountQuery、GitLab 项目／精确核验、PlatformConnect、原生授权、外部账号／通知的重复和 unknown 行为。带 integration 标签的 Scion／OAuth／selected-reader／CallRevocation／SavedLarkUnknownAction 等分组通过（106.589s）。`internal/architecture`、`internal/app/...`、公开平台包与 Extension 测试通过。最终证据如下：

- `actual-access.json`：独立 module 的 8 个顶层实际访问／生命周期测试通过（9.484s），包括独立候选 CLI、账号切换后重开和成员撤权。
- `race-access.json`：相同独立消费者全部通过 `-race`（11.426s）。
- `scion-query-only-r2.log`：Scion 移除自身 Selection、Sources、通知 codec／指引后重开，仍通过正常仓库 HTTP 入口执行真实受限 CLI 查询（1.355s）。保留该已有状态夹具所需的其他平台 schema，不把无关持久账号缺 schema 的保护误作查询依赖。
- `unit.log`：最终架构／应用／公开包／Extension 回归通过。
- 前述 48.351s 普通 Room 与 106.589s integration 分组回执分别位于同名前缀的初次与 `-r3` 证据目录；补充 OAuthBusiness／selected-reader 回归也已通过（原组合回执中的唯一失败是移除声明的 Scion 新夹具，最终单独通过）。
- `input-sha256.json` 与 `completion.json` 记录本批最终源码摘要及证据关联；根 go.mod／go.sum 无变更。

早期失败属于新夹具接线：人类查询误用 live service epoch、macOS 临时根未解析真实路径、以及认证外层的 origin／身份上下文尚未正确接入。已沿原围栏修正夹具，没有扩大超时、删除断言或放宽生产准入。早期回执保留在同名前缀的先前证据目录。

本阶段不声称完整 Room 套件、真实平台账号／模型／DSH、浏览器、16 组合、归档安装或 Linux 服务通过。M3.2／M3.3、M4／G 独立；M3.1 仅完成两种实际账号查询访问及对应生命周期，M3.3 联合出口之前不冻结完整公共合同。
