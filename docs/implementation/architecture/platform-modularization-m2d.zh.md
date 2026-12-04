# M2d：Gmail 现有能力与公共边界对齐

状态：**已完成 M2d 本地阶段出口**。日期：2026-12-04。对应[模块化方案 M2d](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。开工基线为 HEAD `6b4dce0afe28156b06344cda28918a34930947cc` 加当前工作树；保留已有 M1—M2c 及其他未提交修改。没有提交、部署或修改日常服务。

## 实现与 owner

Gmail 已有原生 Authorization、账号读取、通知和公开账号声明；本阶段复用这些实现。M2b／M2c 已迁出的旧 Provider 判断不重新引入，公共连接路径显式检查所选 ProfileAuthorization、SourceConnection 或 Authorization，未匹配时拒绝。

| 调用族 | 所选 Gmail 实现 | 公共 owner 与完成边界 |
| --- | --- | --- |
| 连接参数／帮助 | `builtinplatforms/gmail/connection.go` 提供 Desktop OAuth 参数说明、工具／通知默认行为和部署限制；应用缺失提示由 Gmail 的 Authorization 声明提供 | CLI 按 Authorization 能力注册原连接 envelope 的参数；连接操作仍核对成员、原人类来源、稳定 ID 和版本，不依赖其他平台被选入 |
| 连接／取消／重开 | Gmail `Begin` 执行原生 loopback／OIDC；原生 session 的 `Wait` 覆盖协议完成与清理 | `platform_connect_native.go` 保持原操作 writer、临时句柄、Calls、取消／实际完成、候选保存、成员启用与重启恢复；平台不持有 manager、Store 或提交锁 |
| 声明／持久证据 | 选定 Authorization 提供固定 Origin、InteractionKind 和原 OAuth Schema | Catalog 拒绝同一连接混用 Authorization／Authentication／BrowserAuthorization／ProfileAuthorization；原 schema 3 证据同时匹配所选 origin 和 interaction kind，账号和版本核验继续由原 owner 执行 |
| 读取／刷新／引用 | 原 `Reader`、严格请求解释、原生 Refresh／Diagnostic、只读目标与内容转换 | 既有 `readAdmittedAccount`、`acquireAccountAccess` 使用原 oauthFlights／oauthLeases／grant writer 与 Calls；门外 I/O、发布前核验、撤权结清及迟到结果拒绝保持 |
| 通知／设置／资源 | 原 Source／Runner、NotificationApplication、native state／codec，以及五项 Gmail 前端资源 | 原 notification／输入 owner 保留订阅版本、pending、持久收件确认、暂停与恢复；selected/v1 静态装配决定资源与提示是否进入实际二进制 |

本阶段修复了一个可复现的独立交付缺口：Gmail 单选时没有 `--application-id` 和 `--account-username`，原先仅由 GitLab 的 CLI 贡献间接提供。现在 Authorization 本身即可声明这两个共同账号字段；与 GitLab 同选时沿用已注册字段，原 JSON 不变，不重复注册。`--only-platform` 和 `--notifications` 也仅在所选 Authorization 存在时注册；未选入 Gmail 的原三平台与空组合不再带 Gmail 专属帮助和默认行为提示。

新增合同仅为 Authorization 的两个可选静态文案字段 `CLIHelp`、`ApplicationRequiredMessage`；沿现有公开薄别名和 Catalog 复制路径生效，没有新运行接口、注册表、会话 owner 或持久格式。公共缺省错误为中性应用提示。Gmail 的原生协议、只读范围、INBOX 语义和个人本地授权限制保持，不增加发信、远端写入或 Linux 多用户授权。

## 删除与验收

删除公共 CLI 固定嵌入的 Gmail 说明、公共连接 owner 中的 Google 应用提示和无条件 native 参数注册；连接证据验证／公开投影／取消不再依赖兜底的 native 分派。Room 的生产文件没有 Gmail 原生或应用实现导入，新增 architecture 规则持续约束这一点。

证据目录：`/tmp/teamx-m2d-start`。只使用本地受控平台边界，没有真实 Google 或模型请求。

- `unit.log`：`go test ./internal/app/... ./internal/architecture ./internal/platform/... ./internal/web` 通过。后补的冲突声明测试在 `compatibility.log` 中通过。
- `gmail-room.log`：`go test ./internal/room -run '^Test(NativeAuthorization|NativeConnection|Gmail)' -count=1 -timeout=4m` 通过（11.400s）。覆盖正常连接／读取、严格字段、只读引用、取消／错误账号、并发刷新、保存失败不发 lease、显式复用、保留禁用开关、慢读撤权及晚结果、通知正式收件／暂停／重开、缺能力拒绝且保存树不变，以及本次独立 CLI 和证据校验。
- `compatibility.log`：Gmail 冲突声明、NativeConnection、PlatformConnect、GitLabConnect 等相关原入口回归通过（Room 50.281s）；本轮没有声称全量 Room 套件通过。
- `web.log`：前端全套 1,082 项通过。
- `final-race.log`：5 个顶层测试通过（4.945s），覆盖取消／错误账号、并发刷新、慢读撤权、保存失败和通知关闭后晚结果拒绝。

实际产物均经公开 Extension／Compose 入口，检查生产依赖、真实符号、所选工具／来源、CLI、隔离 startup／shutdown。`m2d-gmail-probe.json` 检查 Gmail 的 Begin／Refresh／Reader／Source 符号、完整原生包闭包和提示文本随选择出现或消失。程序矩阵支持显式选择 Gmail；省略参数仍保留原八组合入口，完整 16 组合联合出口留在 M3。

资源矩阵使用所选 SDK 实际构建的二进制及构建记录，逐项比较服务字节与实际 embed 输入摘要，排除资源返回 404；桌面／移动浏览器验证 Gmail 设置和消息贡献的有无，缺席平台不加载其前端资源或调用其原生 API。同一候选进入 `scripts/package.mjs --offline --accept-only`，未制作或安装归档。

| 平台组合 | 程序证据 | 资源证据 | 实际嵌入资源 | 结果 |
| --- | --- | --- | ---: | --- |
| 空 | `matrix-none` | `final-resources-none` | 101 | 均通过 |
| Gmail 单选 | `final-matrix-gmail` | `final-resources-gmail` | 106 | 均通过 |
| 原三平台，排除 Gmail | `matrix-without` | `final-resources-without` | 130 | 均通过 |
| 四平台全选 | `matrix-all` | `final-resources-all` | 135 | 均通过 |

初次程序探针保留了“应用参数只属于 GitLab”的旧断言，更新为 GitLab／Gmail 均可提供后通过。第一次资源构建在脚本仍有修改时被 source identity／工作树冻结检查拒绝；最终四组使用冻结源码重新构建，均通过。第一次 race 与并行构建重叠，刷新测试的连接夹具触及五秒等待上限；最终相同五项在构建结束后独立重跑通过，保留原断言、原上限及失败记录，没有调整生产取消或结清协议。

本地出口不替代 Gmail 自己的真实账号门槛。本轮未重跑真实 Google 账号／真实新到信、模型／DSH、归档安装升级、签名发布或 Linux 服务验收。原默认仍为 GitLab＋飞书＋Scion；M3、M4 和 G 尚未实施。
