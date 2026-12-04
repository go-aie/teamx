# M2c：飞书完整平台边界

状态：**已完成 M2c 本地阶段出口**。日期：2026-12-04。对应[模块化方案 M2c](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。基线为 HEAD `6b4dce0afe28156b06344cda28918a34930947cc` 加开工工作树；保留已有 M1—M2b 与其他未提交修改。本单元没有提交或部署，不修改日常服务。

## 实现与实际 owner

| 调用族 | 所选飞书应用 | 核心 owner 与完成围栏 |
| --- | --- | --- |
| 原消息／单条消息／保存目标读取 | `read_routes.go` 严格解释原 DTO，静态声明固定路径；原生 reader 继续解释内容、图片和分页 | `platform_tool_read_routes.go` 保留精确工具入口、成员身份、账号准入、Call 注册／结束和晚结果检查 |
| 聊天／人员目录与成员精确验证 | `directory.go` 拥有 native query、群聊／人员关系、原 `chat_id` metadata lookup、聊天参数／帮助和证据 codec；复用原 `QueryChats` | `platform_directory.go` 使用原人类／成员门、账号版本、30 秒 Call、门外执行和门内复查；Query 与 Verify 分开，不创建 Selection 或订阅 |
| profile setup／login／grant／logout、二维码和连接 | `profile_authorization.go` 拥有原生驱动绑定、严格输入、brand／origin、授权 target 校验、PNG 解码及登录权限观察；原生程序生命周期仍由 `ConnectionRuntime` 持有 | `platform_profile_*`、`platform_connect_profile.go` 只持有原操作准入与短期生命周期句柄；原失效、暂停、取消、等待物理完成、部分成功与提交围栏保留，二维码／URL 不持久化 |
| 平台／成员权限与工具准备 | `capabilities.go`、`tool_grants.go` 拥有 scope 依赖、权限缺口、能力投影、默认动作、授权比较和历史回执检查；Linux pin 限制作为所选静态贡献 | `platform_capabilities.go`、`tools_capability_configuration.go` 保留冻结身份、账号版本、工具修订、检查缓存和原 binding writer；数据观察使用中性 permission DTO，不引入第二个权限源 |
| 成员通知范围、条件与命令参数 | `notification_ranges.go` 拥有原生 groups／private、显式空值、mentions、成员 patch、精确验证请求与顺序；继续复用原生 settings 算法 | `platform_member_ranges.go`、成员操作／回执 owner 只传共同 header 与原生 JSON；门外验证后重查成员／账号／来源／操作预留，最终仍由原 writer 保存 |
| 通知配置、诊断与升级 | 所选 `Range`／`Settings`／`Upgrade` 拥有严格 native codec、默认值、view、原生诊断和历史转换 | `platform_notification_ranges.go` 保留 retire／cancel／wait／recheck 与物理完成；升级 owner 保留全目录预检、备份、原 journal 和原子发布；固定历史路径仅用于封套识别及恢复保护 |
| Agent 动作、图片／附件与历史重开 | `action_projection.go` 拥有发送目标／候选／需求、原生结果和回执投影；原生 image／attachment／reader 不复制实现 | 核心维持原策略、动作账本、unknown 恢复、材料预算、Call 及取消／账号／成员版本围栏；没有额外发送或下载路径 |
| 公共连接／成员／通知／onboarding UI | 所选飞书 settings、connection、capabilities、notifications 和 interaction cards 拥有 native 分支；历史默认 Selection Provider 和保留登录提示也随选择装配 | 公共控制器只调用所选固定 UI 能力，原 Room／Space 视图、草稿、请求与晚结果围栏保留；缺席平台不实例化 native DOM、请求或读取器 |

这些贡献位于内部 Catalog，没有扩展公开的第三方接口，也没有新增 Store、manager、任意执行／任意提交回调或持久注册表。工厂与 Catalog 构造不探测 CLI、凭据或账号。Catalog 复制新的嵌套声明并拒绝不完整／重复贡献；runtime 在原服务初始化阶段一次绑定，执行仍经过原准入。

## 删除与兼容

Room 的 `platform_lark.go`、`platform_lark_chats.go`、`platform_lark_auth.go`、`platform_lark_setup.go`、`platform_lark_authorization.go`、`platform_lark_capabilities.go`、`platform_lark_accounts.go`、`platform_lark_authorization_runtime.go`、`platform_connect_lark.go`、`platform_member_lark.go`、`platform_notification_lark.go`、`platform_notification_lark_view.go` 和 `tools_lark_configuration.go` 的原生处理被删除或按上述共同 owner 拆分。默认动作／grant 算法从 `larkauth` 移到所选应用，切断其对 tool 的传递依赖。

原生权限数据类型的定义改为数据叶包 `internal/platform/permission`；`larkauth` 保留类型别名，scope／授权算法仍在 native 包。旧成员字段、通知 `lark` 诊断、历史回执与 journal 的 JSON 名称和 schema 保持；Room 传递中性 header、权限观察和原生 JSON，具体解释来自所选应用。直接调用旧私有方法的测试使用 `_test.go` 适配，不进入生产闭包。只读的固定历史文件名不带入原生实现。

`NotificationConfig.Native` 只保存 Provider 字段，共同 header 在 MarshalJSON 时覆盖，避免 writer 更新接收起点后返回观察与重读观察不等；没有更换存储格式。群聊与人员证据仍按原顺序和原 ID 验证，没有通过删除 unknown、重开或账号变化断言来适配。

M1 残留清单已清空。新的 architecture 规则禁止 Room 生产代码直接导入飞书 implementation，包括 native types／settings／auth；程序矩阵将这些包全部计入飞书传递闭包，排除飞书时不再豁免。

## 验收记录

证据目录：`/tmp/teamx-m2c-start`。早期切片、失败重跑和最终日志分别保留。全部业务平台调用使用本地受控边界，未进行真实远端写入。

- `sealed-unit.log`：`go test ./internal/app/... ./internal/architecture ./internal/platform/... ./internal/web` 通过，包括严格 native import 边界和新增 Catalog 冻结／缺席平台元数据检查。
- `complete-web.log`：前端全套 1,092 项通过；其后默认 Selection／重置提示迁移的 57 项定向回归见 `complete-web-final-edits.log`。最终生成资源的真实浏览器验证另见四组合表，不用默认源码测试代替所选产物测试。
- `sealed-lifecycle-and-recovery.log`：授权／setup／login／logout、连接与原生 CLI 生命周期、权限失败／暂停恢复、onboarding、严格离线升级和所选能力回归，79 个顶层／132 个含子用例结果通过（144.756s）。
- `final-full-member.log`：成员配置、群聊／人员替换、unknown 回执重开、冻结准入与工具修订等 43 个顶层／119 个含子用例结果通过（140.994s）。最终缺 runtime、程序／个人凭据后端、执行凭据随 Catalog 选择、成员 CLI 和共享下载的 10 个顶层／12 个含子用例结果通过，见 `sealed-fixes.log`（49.705s）。
- `sealed-materials-and-tools.log`：模型图片／附件共享下载、生命周期／晚结果、发送材料、工具权限及配置回执重开，31 个顶层／116 个含子用例结果通过（68.647s）。原生图片独立进程恢复、CLI 发送和 dispatch guards 的完整 family 在 `complete-integration-v2.log` 内逐项通过；该扩大批次最终超时，不作为整轮通过。
- `sealed-race.log`：授权取消／关停、setup 保存后取消／关停、账号切换、撤权等待 Call 结清、读取晚结果拒绝及人员替换 unknown 回执重开，6 个顶层／10 个含子用例结果通过（22.136s）。
- 四组合实际程序：`testdata/platform-matrix/acceptance.py` 生成公开入口，检查真实依赖／符号、成员原生参数、CLI 与隔离 startup／shutdown。新 `m2c-lark-probe.json` 和 `smoke.m2c_lark_routes` 覆盖完整授权、权限、读取、目录和通知路径。飞书排除时，native types／settings／auth／runtime／application／public builtin 六个包全部不在闭包内，旧 Room 原生处理符号不存在；所选程序输入摘要在每次验收前后保持一致。
- 四组合实际资源：`build/resource_matrix.py` 使用最终所选 SDK 构建、实际二进制和构建记录，验证所有保留资源的服务字节与输入摘要一致、删除资源返回 404、专属资源／指导文本确实随二进制排除；桌面／移动浏览器均通过，且同一候选进入 `scripts/package.mjs --offline --accept-only`。没有把资源清单或单纯静态测试当作产物验证。

| 平台组合 | 程序证据目录 | 资源证据目录 | 实际嵌入资源 | 结果 |
| --- | --- | --- | ---: | --- |
| 空 | `sealed-matrix-none` | `sealed-resources-none` | 101 | 均通过 |
| 飞书单选 | `sealed-matrix-lark` | `sealed-resources-lark` | 109 | 均通过 |
| GitLab＋Scion，排除飞书 | `sealed-matrix-without` | `sealed-resources-without` | 122 | 均通过 |
| 原默认 GitLab＋飞书＋Scion | `sealed-matrix-default` | `sealed-resources-default` | 130 | 均通过 |

早期扩大回归发现并修复了静态 profile 声明过早拒绝缺 runtime 的兼容问题；缺 runtime 现在仍由原入口明确失败，不获取 native 资源。另修复测试夹具漏绑定所选 Profile、访问层夹具缺 Catalog，以及附件测试把通用 `oauth-token` Call 误当作模型材料 Call 的识别条件；成员归属、原回执、下载共享与不消费状态的断言保留，最终定向回归通过。

`complete-room-unit.log` 和 `complete-integration-v2.log` 两个未分组的扩大 Room 批次均触及总计十分钟超时，**不声称全量 Room 套件通过**；相关失败／未完成调用族改为上述分组验证。第一次 race 中 setup 进程夹具未在六秒等待内到达阶段，最终保留相同断言串行重跑六项全部通过。一次源冻结前的资源运行被工作树变化检查拒绝，最终四组合使用重新构建的冻结输入全部通过。保留这些失败记录，没有放宽生产准入、取消或物理完成规则来取得通过。

本地阶段出口不等于真实平台验收：未运行真实飞书账号、真实模型／DSH、现网归档安装升级或 Linux 服务验收。现有 Linux 与个人服务均未改动。M2d Gmail 和 M3／M4／G 不在本次范围。
