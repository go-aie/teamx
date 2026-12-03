# P6a：带账号只读工具接入

日期：2026-12-03。基线为 `7fd4b63` 加主方案的 P6 设计及当前工作树。仅覆盖 **P6a**；P6b 通知／受管动作和 P6c 独立作者／资源／交付联合出口另行验收。

## 调用与职责

| 入口／旧接点 | 本批路径与责任 |
| --- | --- |
| 添加、编辑、核验连接 | 可选 `Connection.ProfileSettings` 声明一个既有 CLI profile 引用编辑器；所选 Catalog 投影后，正常 Web 使用 `/v1/platforms/save`、`verify`。所属平台严格校验 profile、锁外核验原生主体；原 Registry 的 Plan／Commit、Begin／Query／Complete、版本、影响范围和 Call 结清保持 |
| 成员初次启用、停用与恢复 | 普通工具输入不再限定三个 Provider；实际准入仍核对所选 `ValidMemberAccount`。绑定类型、版本视图、重复启用和短开关恢复读取 Catalog 的 `ToolType`，不再假设它等于 Provider。原绑定 writer、成员身份、人类来源及持久回执保持 |
| 人类成员面板 | 无通知能力的工具平台通过原 `/v1/tools/bind` 添加并启用；设置入口使用现有工具面板，不进入 GitLab／飞书接入向导。默认三平台原生向导继续使用原路径 |
| 准确工具入口 | `platformtools.Host.Messages` → `readToolMessages` → 所选 `ConnectionRuntime.Reads.Messages`；固定账号／profile，原调用前准入、读取后版本／凭据／成员复查及读取失效 writer 保持。缺 reader 明确拒绝；请求载荷限 32 KiB，结果须为完整有效 JSON 且不超过 4 MiB |
| 旧飞书消息 HTTP | 转入同一个消息读取 owner，并保留飞书入口的 Provider 检查；原消息 DTO、读错误、cursor 及原生端更严格的输出限制保持。保存目标及文档入口维持原 owner |
| 工具发现与程序 | 可选 `Reads.Available` 仅投影原生读取就绪，不能作为授权，也不运行程序或读取凭据。无进程的 InternalOnly reader 不因不存在 CLI 文件而误报不可用；原三平台探测规则保持。连接环境的 ManagedProgram 直接来自受信任服务装配，不借 Scion 方法取得 |

`ProfileSettings` 是固定版本 CLIProfile 模板加一个 profile 引用标签；不是任意 JSON 表单、OAuth、HTTP 或 shell 框架。Catalog 深复制模板，未选／禁用能力不广告编辑器。新原生认证方式仍可沿后续实际消费者扩展，当前样例不需要原生登录步骤。

原连接登记、凭据绑定、账号版本、Calls、成员工具绑定、回执、关闭等待与业务健康 owner 均未转移。没有新增状态文件、权限缓存、凭据刷新器、Actor 或关闭协调器。

## 受控平台

样例位于 `testdata/account-platform`，工厂为纯声明，两个原生 profile 为 `alice`／`bob`。它使用受控原生端而非真实远端或 CLI，提供严格有界的消息读取、分页、Skill／help、正常连接 UI 和成员绑定。工具类型故意为 `<provider>-reader`，与 Provider 名不同；后端和 UI 用另一标识重复验证，不在共享代码出现样例 Provider 分支。

测试仅替换原生 Verify／Messages，模拟权限／凭据拒绝、主体变化、取消和晚结果。账号与绑定均走实际 HTTP／CLI／Web，不写入 registry／binding 文件来伪造接入。重开仅读取原 owner 保存的状态。普通读取不声明动作回执或通知能力。

本批采用方案允许的**同仓受控装配**：`testdata/account-platform/cmd/teamx` 经同一个 Compose／boot 构建独立候选，不加入默认 `builtin/platforms.Extensions()`。此入口不经过固定内置平台列表的 Build 配方，也不扩展交付 policy 的已知 keys，因此不需要在 P6a 改变旧默认组合或清单身份。P6c 的已知／默认集合分离、第四平台 Build 配方／静态资源／归档和公开作者合同仍须完成；当前同仓工厂不能冒充独立 module 作者验收。

## 验证

已通过的验证：

- 新平台后端 8 项顶层测试：两种 Provider 标识、两账号／两成员、真实成员 CLI／HTTP、发现／Skill／help、严格查询和分页、重复提交、旧版本拒绝、保存开关与重开、账号／主体变化、权限拒绝不切账号、取消／晚结果、缺 reader 和输出限制。
- integration＋race 定向复验 25 项顶层测试通过，无 race 报告；同时覆盖新平台、旧飞书消息／文档／保存目标、原成员回执／恢复、Scion 核验晚结果、准确入口和慢输出撤权结清。可选浏览器用例在这轮未设置开关而跳过，另行实际执行。
- `node --test internal/web/tests/web_*test.mjs`：1071 项全部通过；其中 5 项新增贡献测试覆盖另一个平台标识、保存／核验、卸载、服务切换晚响应和正常成员工具添加。日历等非 `web_*` 命名的独立脚本不计入此数量。
- Catalog／工具／飞书适配、架构边界及实际 Web embed 检查通过；profile 模板快照隔离／禁用不广告，以及原生 1／2／3 条分页和严格请求另外通过。`go vet ./internal/app/platforms ./internal/app/platformtools ./internal/room` 通过。
- 第四平台实际候选构建及依赖扫描通过：没有三平台原生实现或 builtin 应用适配；保留原纯值／认证合同／settings 依赖。默认入口反向检查不含受控平台。

真实 Chromium 联合验证已在 macOS ARM64 通过：1440／390 两种视口分别从实际嵌入页面新增并核验两个连接，为两个成员分别启用其账号工具；每种视口的两次 save、两次 verify、两次 bind 均为 HTTP 200。之后实际编译的受控候选 CLI 使用原服务签发的精确成员执行凭据，分别读出相同绑定的账号内容。最终独立一轮两个视口均通过，整个联合测试在 race 二进制运行，无 race 或页面异常；四张连接／成员页面截图已人工检查，未见横向溢出。默认入口与受控候选均实际构建，受控声明只存在于所选候选，不进入默认程序。

早期证据与修正：直接用相对路径执行测试二进制使既有模型夹具拒绝其 BinaryPath，改为绝对路径后同二进制通过；浏览器脚本补齐菜单／手机导航、桌面悬浮按钮及成员面板过渡／绑定完成等待；第一次 CLI 联合运行缺执行 token，被正常鉴权拒绝，随后沿原 access owner 签发并回收 token，未放宽鉴权。`.local/acceptance/teamx-p6a/browser-*-attempt.log` 保留相关失败轮次；最终两视口结果来自同一完整通过轮次，不拼接前几轮的成功片段。

主要收据保存在 `.local/acceptance/teamx-p6a/`，其中候选、依赖清单及浏览器 JSON／截图均使用隔离测试根；不读取或修改日常服务数据。

可复验命令见 [样例说明](../../../testdata/account-platform/README.md)。后端覆盖实际连接／成员／工具入口、两个账号和成员隔离、准确 entry／别名拒绝、严格参数和完整分页、重复提交／版本冲突、短开关保存意图、重开、凭据／主体变化、取消和晚读取／核验、缺 reader 及无效／过大输出。真实浏览器通过实际嵌入页面添加及核验两个账号，再分别为两个成员启用，随后实际编译候选 CLI 读取同一绑定。

## 停止点

**P6a 已完成**，只表示带账号只读工具扩展接入。P6b／P6c、真实 Gmail、任意新认证形状、通知、受管动作、独立外部作者和裁剪交付不从本记录继承通过状态。未部署、升级、迁移日常数据或调用真实平台／模型。
