# P2r.2：八种平台组合联合入口验收

日期：2026-12-02。**初次扫描的联合出口未通过；最终 2e.4 已通过，见[联合结案记录](platform-matrix-closure.zh.md)。** 八组均可构建，静态声明、离线 help、新根启动、Room 打开和平台／工具发现均通过；七个裁剪组合仍通过 Room 引入未选平台原生运行实现。默认完整组合没有排除项，只通过了本轮入口 smoke，不据此声明全部业务验收完成。

后续进展：**2e.1 GitLab 编译边界已闭合**，排除 GitLab 的飞书＋Scion 入口与完整入口通过定向复验，见[实施记录](platform-gitlab-compilation.zh.md)。后续 **2e.2 Scion 编译边界也已闭合**，排除 Scion 的飞书＋GitLab 入口与完整入口通过定向复验，见[Scion 记录](platform-scion-compilation.zh.md)。随后 **2e.3 飞书编译边界已闭合**，排除飞书的 GitLab＋Scion 入口与完整入口通过定向复验，见[飞书记录](platform-lark-compilation.zh.md)。下文保留初次八组合结果；全部组合复验与完整业务联合证据已由 [2e.4 结案](platform-matrix-closure.zh.md)，下文不据后续通过改写初次失败结果。

## 范围与方法

基线为 `eba6b6886fd5498fa5f8d2ea7e46335871f0848d` 加当前工作树，包含未提交的 2d.1／2d.2；宿主 `go1.27.1 darwin/arm64`，个人部署模式。固定 DSH／文件存储基础，每组在独立 module 中仅导入公开 `extension`、`boot` 和实际所选 `builtin/platforms/{provider}`，以本地 replace 指向本工作树，`GOWORK=off`。无平台组显式 `extension.Compose()`，不导入内置全集汇总。

验收入口为 [`testdata/platform-matrix/acceptance.py`](../../../testdata/platform-matrix/acceptance.py)。每组执行真实 `go list -deps -json` 和 `go build`；保留生成入口、完整依赖图、最短 import 路径、构建记录和二进制摘要。二进制分别执行 `extensions check`、离线 `--help`，再用独立 HOME／配置／数据根、临时端口及隔离 token 启动普通 `serve`，通过 HTTP 创建和打开 Room、读取平台／工具目录并关闭进程。没有执行模型或连接平台账号。

对所有平台 CLI 使用隔离的失败哨兵，记录实际执行；静态检查／help 前后核对 HOME 为空，服务关闭后记录完整运行路径。未选平台的现有接口拒绝访问：飞书／Scion 返回 404，GitLab 沿原部署围栏返回 400 `request`，不将 HTTP 状态差异当作平台已编译排除的证明。

依赖门槛统计未选平台的 builtin／应用适配、原生运行、OAuth 实现及 Scion Workspace 后端。无 I/O 的 `settings`、`gitlabauth`／`larkauth`／`scionauth` 值合同不单独计作原生运行违例；在这一较精确口径下，七个裁剪组合仍全部失败。

## 结果

| 选入平台 | 构建 | 声明／help／启动／打开／发现 | 排除项依赖门槛 | 未选平台实现包数 |
| --- | --- | --- | --- | --- |
| 飞书＋GitLab＋Scion | 通过 | 通过 | 无排除项 | 0 |
| GitLab＋Scion | 通过 | 通过 | **失败：飞书原生运行包** | 1 |
| 飞书＋Scion | 通过 | 通过 | **失败：GitLab 原生运行及 OAuth 实现** | 2 |
| 飞书＋GitLab | 通过 | 通过 | **失败：Scion 原生运行及 Workspace 后端** | 2 |
| 仅飞书 | 通过 | 通过 | **失败：GitLab／Scion 原生实现** | 4 |
| 仅 GitLab | 通过 | 通过 | **失败：飞书／Scion 原生实现** | 3 |
| 仅 Scion | 通过 | 通过 | **失败：GitLab／飞书原生实现** | 3 |
| 无平台 | 通过 | 通过 | **失败：三平台原生实现** | 5 |

八个服务退出码均为 0，未记录到平台 CLI 执行，运行路径中没有未选平台私有目录。各组所选 extension、四来源的适用子集、codec 声明、平台 guidance 和工具 catalog 均与选择一致；没有发现通过默认全集工厂补齐未选 builtin／应用适配的情况。

无平台组仍含以下五个实际实现包，七个失败组合分别残留其未选子集：

- `internal/platform/gitlab`
- `internal/platform/gitlaboauth`
- `internal/platform/lark`
- `internal/platform/scion`
- `internal/workspace/scion`

它们的最短路径均为：`独立入口 → boot → internal/room → 对应实现包`。Go 按包编译；即使相关方法没有执行、Catalog 没有该平台或链接器消除了部分函数，也不能通过这一门槛。

## 回归原调用族的收尾项

本轮定位到 Room 内 16 个生产文件直接引用上述实现，不能将这些问题归给已完成的 2d 保存／升级链或推迟为 P5 资源裁剪。

| 原调用族 | 现存接缝与代表位置 | 需要消除的依赖 |
| --- | --- | --- |
| 2a.1 账号运行与核验 | `management.go` 的 `*lark.ClientFactory`、`platform_lark_accounts.go`、`platform_lark_capabilities.go` | 所选工厂已控制运行实例，但原生客户端别名、账号／权限 DTO 仍使 Room 静态依赖飞书 |
| 2a.2 候选与选择，及其原成员／接入消费者 | `platform_gitlab_projects.go`、`platform_lark_chats.go`、`platform_scion_repositories.go`、`platform_member.go`／`platform_member_lark.go`／`platform_member_store.go`、`platform_onboarding.go` | 项目／Chat／Repository、保存候选和接入结果仍使用原生运行包类型或错误解释；需要沿现有所选严格投影／codec 消费，保持原字段和证据 |
| 2a.3 部署／OAuth 可用性摘要 | `platform_guidance.go` 通过 `gitlaboauth.Disabled` 判断可用性 | 只为类型判断导入整个 OAuth 实现；应消费既有中立部署／来源合同，避免摘要路径重新带入 OAuth |
| 2c.1 读取／工具与其派生展示 | `platform_gitlab_reads.go`、`platform_scion_reads.go`、`platform_lark.go`、`tools_agent_view.go` | 所选 Runtime 的本地接口仍列原生运行包 DTO／错误／Capability；运行分派已可选，不代表 Go 包依赖可选 |
| 2c.2 Workspace 平台适配 | `workspace_backend_config.go` 为 `Normalize` 导入 `internal/workspace/scion` | 纯配置校验与实际后端同包，使排除 Scion 的组合仍引入 Scion Workspace 实现 |

先消除上述直接回引，再用完整 `go list -deps` 核对传递路径。类型应按真实消费提取为纯值或交给现有所选解释，不把全部类型改为无约束 JSON，不新增第二份账号、凭据、订阅、writer 或恢复 owner。修复随所属调用族定向验证；最后重跑八组公开入口门槛。

## 证据与边界

最终本地证据目录为 `.local/acceptance/platform-matrix-20261202-final/`，包括汇总 `result.json`、`direct-room-native-imports.json` 和八个组合子目录。脚本因七组依赖门槛失败返回 1，这是本轮预期的验收失败结果。首轮曾把未选 GitLab 接口的 400 错判为必须 404，已核对原部署围栏并修正夹具；最终一轮使用实际存在的 `applications`／`status` 路径复验，生产未修改。

复验时选择一个尚不存在的输出目录：

```sh
python3 testdata/platform-matrix/acceptance.py \
  --teamx-root . \
  --output .local/acceptance/platform-matrix-next
```

本轮是完整八组合的入口与依赖扫描，**不是第 8.2 节全部业务验收通过**。新根没有平台账号／订阅，因此没有验证有账号的 worker、共享资源并发、撤权／凭据恢复或旧数据缺能力保护；这些链已有各批记录，但在依赖失败修复后仍须按计划核对适用组合。CLI 哨兵只证明没有执行程序，不追踪 `stat`／`LookPath` 等存在性探测。没有进行 Linux、真实平台／模型／浏览器或 P5 嵌入资源／归档验收。

初次扫描停止点：当时 P2r.2 联合出口未闭合，P5a／P5b 仍未实施。先按上表修复原调用族的编译回引，再继续联合验收；本轮没有修改生产代码、迁移日常数据或部署。
