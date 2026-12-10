# 平台配置 C4 验收与修复

日期：2026-12-10。对应[方案](../PLATFORM-CONFIGURATION-CLI-AND-GUIDANCE-PLAN.zh.md)的 C4a／C4b／C4c。四个平台的 C3 都已经交付，均进入验收；本阶段没有新 HTTP 模式、writer、回执版本或运行数据迁移。

**C4 本机所选范围已通过。** 旧冻结 Session 的指引兼容问题先实际复现，随后按用户授权完成最小修复；最终候选的真实 DSH 原 Session 恢复和完整归档验收通过。下列轨道独立记录，保留首次失败及修复证据，不以组件测试替代真实平台证据。未修改正式订阅、初始化远端仓库、恢复历史协作或升级日常服务。

| 轨道 | 已取得证据 | 验证边界（非待验项） |
| --- | --- | --- |
| C4a 组合与模型 | 所选范围通过：四平台组件／原成员及选择回归、浏览器、帮助／示例、外部 module；飞书与 GitLab 新旧路径各三次真实模型通过 | Gmail／Scion 复用原阶段仍适用的模型证据；不扩大为调度器或真实平台验收 |
| C4b 真实平台 | 本机四平台配置链路、Scion 48 条实际接收／正式读取／独立进程恢复通过；另补正常／空仓库原生预检、三个真实克隆及离线重开通过 | 仓库链路的任务事实是合成数据、成员由受控 backend 承载；无远端 claim／发布，不扩大为真实业务任务执行 |
| C4c 产物与恢复 | 最终修复候选原生 macOS 四平台归档、13 项 full smoke、八例故障恢复及 schema 1–6 重开通过；旧冻结 Session 恢复及正式输入同代际续办通过；此前六次模型协作和真实仓库 launch 丢应答／重启同回执通过 | 逐成员／协作服务 owner 由进程内 fixture 重开，真实 service 进程重启另由归档 smoke 证明；不扩大为日常服务升级、Linux 实机采用或远端任务写入 |

## 交付的验收入口

- `TestPlatformConfigurationSelectionRealDSH`：真实 DSH／ACP、生产 CLI 和 execution credential，对飞书／GitLab 分别运行原完整编辑与选择薄入口各三次独立样本。测试驱动提供原 human 请求和已确认卡片；完整编辑提供预分配的稳定操作 ID，薄入口从结果派生。原服务端实际保存配置；校验精确来源／账号、唯一通知提交、工具不被启用、Todos 暂停、选择 acknowledge、原回执及公开反馈。它不证明平台真实接收或调度器自动唤醒。
- `TestPlatformConfigurationOAuthRealReadOnly`：复制准确现有账号的仍有效访问授权，仅允许限定实例的 GET；拒绝 refresh／revoke 和业务写入，源快照前后比较；真实目录、卡片和短入口仍走原保存链路。Gmail 保持暂停，GitLab 在一次性隔离状态中启用所选项目，不启动正式 collector。
- `TestPlatformConfigurationArtifactSelectionRecovery`：显式使用 `TEAMX_TEST_CLI` 指定已提取的可执行文件；不重新构建替代。服务端保存后关闭 TCP，另覆盖完成回执无法落盘；重开原存储后，原入口恢复同一个 completed／unknown 回执，设置／订阅身份／起点保持。Gmail／Scion／飞书／GitLab 分别保留原 schema 6／4／1／1。
- `TestPlatformConfigurationReceiptSchemasReopen`：原工具能力回执的 schema 2／3、原 Gmail 完整设置与选择绑定的 schema 5／6 重开后保持结果；结合上项的 schema 1／4 验证原六种格式。schema 2 使用当前 reader 仍合法的旧形状，不声称来自某个历史发行包；未引入 schema 7。
- `TestScionConfigurationRealSelectionCLI`：仅接受指定隔离浏览器验收树及其固定 fixture 身份；重新核对实际仓库后，通过短入口验证 `preserved`，逐字段比较原订阅及进度。其结果独立于该树是否取得接收样本。
- `TestPlatformConfigurationCollaborationRealRepository`：显式提供正常／空仓库和准确原生账号；精确提取的打包 CLI 调用原 plan／launch。仓库与克隆真实，任务 HTTP 事实合成，成员 backend 受控且不执行远端业务。空库返回 `repository_empty`、无 Room／Workspace；正常库在实际提交 launch 后丢弃 TCP 应答，关闭／重开原 manager 后，用同一 CLI 查询原 Room／Workspace／control 回执，逐字段一致且查询不改原文件。
- `TestPlatformConfigurationFrozenSessionRealDSH`：真实 DSH／模型、生产 backend 的原 Session 恢复路径。只把 C2 两段平台指引替换为先前正文，其他指引、模型、DSH、输入合同、身份及 cwd 保持相同。首次复现候选重算指引导致恢复失败；修复后预检及实际恢复均通过，保持同一个 native Session、私有 token 和冻结正文，不把轮换当作兼容通过。

`TEAMX_TEST_CLI` 只影响测试中的 `productionFixtureCLI`，要求绝对、普通且可执行的文件；未配置时仍使用原构建入口。候选不支持所选平台时，原 parser／服务端明确拒绝，测试不移除 Gmail 绑定或替换成另一种写入。

## 验收发现及修复

1. Scion 的结构化 `PERMISSION_DENIED` 在 account process 边界先变为任务错误，选择 HTTP 因此丢失通知权限类别并返回 500。现在同时保留原任务错误因果链及 `permission_denied` 诊断；原选择回归恢复为 403。错误 schema／退出码错配仍不猜权限，不透传远端正文；任务 owner 仍可用 `errors.Is` 分类。
2. 飞书指引中的“所有 source edits 要求 operation ID”与短入口派生 ID 的规则冲突。改为只约束完整编辑；公共生命周期明确短入口省略账号／平台版本／操作 ID，成员回执只按 ID 或 source seq 之一查询。GitLab 把确认结果示例前移，先说明派生字段。原操作 ID 帮助明确 32 位十六进制。
3. 选择资源引用明确使用 `selection status --operation-id PICK_ID`；不把资源路径当作 `get --id`。公开反馈增加字面量 shell 引用及已提交消息不可改内容复用 ID 的说明。
4. 多平台正文一度超过原 64 KiB 上限；压缩公共入口重复说明，保留权限、观察、来源及恢复规则，未提高上限。
5. Scion 浏览器夹具在手机宽度下重复打开已可见的通知详情，被现有侧栏拦截。夹具现在复用已打开的详情，保留真实点击及桌面／手机／刷新检查，没有改产品 UI 或强制点击。
6. 真实 Scion 夹具原来写死旧仓库名；现在可用 `TEAMX_SCION_TEST_REPOSITORY` 明确指定原生规范路径。旧名不被当作服务故障，不自动选择或初始化其他仓库。
7. 实际来源有 49 条观察，原投递策略每秒一条；45 秒的夹具窗口只完成 44 条、尚余 5 条，最初“缺样本”的推断不成立。等待上限改为 90 秒，不改投递节奏。随后正式读遇到合成 MemberAgent 已建立的续办执行代际，与驱动的 `scion-read` 代际不符；接收夹具改为启动真实 Room／Input owner、由驱动独立执行正式读，不并行组装合成 MemberAgent。没有放宽生产身份或 continuation 校验，也不声称验证了调度器。

## 组件、浏览器与模型证据

私有原始材料位于 `.local/platform-configuration-c4-20261210-01/`；报告／命令／Session／凭据不纳入公开文档。工作区同时存在其他任务改动；归档使用单独冻结源树，原始及后续输入散列分别保存，未回滚其他修改。

组件集合覆盖平台 Catalog、全部内置平台、tool、architecture、guidance、extension。扩大 race 集合直接在工作区通过（265.471 秒），包含原成员、各平台选择、新旧薄入口、Scion 通知／Workspace、指引和第一段 launch／plan 回归，未排除此前既有的 Scion 权限失败。修复后该用例通过。后续仅指引／示例变动另行定向验证，不把早期扩大集合说成最终全仓测试。

前端六组 Node 测试通过。实际 Chromium 的飞书选择／默认助理接入、GitLab 项目、Gmail 标签卡片通过；Scion 桌面／手机／刷新及设置入口在夹具修正后通过（6.697 秒）。这类浏览器证据使用模拟平台，不等同真实账号接收。

飞书与 GitLab 均使用 `deepseek-v4.1-flash-1017`；正常样本不允许参数试错、额外通知写入、绕过版本或换 ID 重放。失败样本均保留：

- `model-selection-01`：检查器最初误拒绝生成随机 ID；另暴露短入口附带操作 ID、成员 status 同时携带 ID／source，以及 GitLab 未保存默认 Todos 状态的夹具歧义。
- `-02`：预存暂停的 GitLab 来源，纠正只读 `operation_not_found` 被当成参数错误的检查器；仍保留实际参数混用和本地输出字段猜测失败。
- `-03`／`-04`：选择 `get --id` 猜测、完整编辑生成 64 位散列 ID，以及 GitLab 短入口参数混用；另有证据截断的样本，均不计通过。
- `-05`：前几例通过后，磁盘空间不足使 Session 结清及后续 fixture 写入失败；整组不计通过。只清理本轮可复建的重复解压目录／归档，保留二进制、接纳报告、哈希及失败证据。
- `-06`：飞书新旧路径各三例、GitLab 旧路径三例通过；GitLab 新路径仍有操作 ID 混用及公开反馈中双引号内反引号触发 shell 执行／改内容重发冲突，不能把实际配置成功当整例通过。
- `-07`：在 GitLab 示例前移、派生字段及公开反馈指引修订后，重跑该平台新旧路径，各三例全部通过（111.710 秒）。`send --help` 原有的 `flag.ErrHelp` 非零退出是合法帮助读取，检查器单独识别；实际失败 HTTP、参数混用和消息改内容重发仍拒绝。

最终模型请求计数如下（每格为三个独立样本，均只提交一次通知；包含 `send`，不含离线帮助与测试驱动操作）。薄入口减少卡片字段抄写，不承诺减少请求数：

| 平台 | 原完整编辑 | 选择薄入口 | 实际结果 |
| --- | --- | --- | --- |
| 飞书（`-06`） | 8／11／11 | 8／8／9 | 指定群保存，其他来源及工具不被启用，原结果已 acknowledge 并公开反馈 |
| GitLab（`-07`） | 7／8／7 | 8／9／9 | 选中项目活动开启，Todos 继续暂停，原结果已 acknowledge 并公开反馈 |

最后的指引／示例／schema 定向 race 通过（14.398 秒）。示例夹具改为根据实际声明参数准备相应选择，避免示例展示顺序影响原 parser／writer 验证。

旧路径预分配 ID 仅消除验收中随机 ID 生成方式的歧义；账号、项目／群、观察和原选择仍须模型实际读取。Gmail／Scion 既有模型证据按原阶段边界保留，不把新增飞书／GitLab夹具当成四个平台的全新端到端调度验收。

`TestExternalModuleLocalToolThroughPublicStartup` 通过（3.553 秒）。外部通知 module 初次失败于旧夹具从安装 ready 读取 Room `service_epoch`；现改为读取真实 catalog，并在缺 codec 的负例接受当前 Space 激活阶段的精确 `503 space_unavailable`，仍断言 JSONL 正文散列不变。busy 重试按结构化 code 判断、保持原 open ID。最终 `TestExternalModuleNotificationThroughPublicStartup` 通过（4.729 秒），正例包含真实独立 module 进程、交付及重启不重复。定向 `go vet -tags=e2e -composites=false` 通过；明确不代表既有 unkeyed literal 检查零告警。

## 真实平台及产物边界

GitLab 当前访问授权的 GET、项目证据、人类确认和短入口应用通过（4.215 秒），无 refresh 或远端业务写入。Scion 实际只读目录确认当前嵌套仓库；短入口 `preserved`、schema 4 及整个订阅状态保持通过（1.509 秒）。早期接收验收曾因 45 秒不足而在 49 条观察、44 条已入库、5 条待投递时提前结束；耐久状态及 JSONL 已核对，不是平台无数据。修正夹具等待和竞争输入代际后，`scion-real-05` 完整通过（60.280 秒）：本轮实际 48 条接收／成员隔离、正式读取并确认 1 条、同进程重开不重复、独立子进程恢复（1.86 秒）及恢复后的桌面／手机 UI 均通过。使用真实原生读取、没有创建远端事件；Room／Input owner 实际运行，MemberAgent／模型及调度器不在本用例的证明范围。

正式 Gmail 快照的访问令牌过期，首次 access-only 验收明确失败，没有刷新正式授权。随后从既有实施记录找到原 G1a 独立验收树，核对其刷新令牌不同于正式服务后，沿原 owner／目录锁执行 `TestRealGmailLabels`，真实标签读取通过（4.934 秒）。未读邮件、写远端或替正式账号重登。随后真实标签卡片和 Gmail 薄入口完成原 schema 6 应用（4.411 秒）；早期 real fixture 缺初始 native draft、误选不可作为筛选条件的系统标签，已按原 codec 合同修正，未放宽产品校验。

按用户明确选择在本机验收，飞书复用现有个人原生 CLI 授权，通过原 owner 核对准确身份、读取有界群目录、人类确认群卡片及 `replace` 薄入口（7.297 秒）。仅临时目录中的 TeamX 连接／卡片／订阅被写入；群、私聊通知保持关闭，工具未启用，无消息正文读取或飞书业务写入。没有新登录、登出、撤销或复制 Keychain 授权。这一轨道是本机验证，不要求另一台机器。

原打包器的原生 `darwin-arm64 standard` 明确选择四平台、`selected/v1`，归档及 quick 检查包括真实服务启动、登录资源依赖、认证 setup 和正常退出。早期及修订候选的完整归档通过；后续一次解压因磁盘满失败，不计入成功。较早归档的精确 CLI 保留并与接纳报告中的二进制散列核对；删除的只是本轮重复可复建归档，不依赖其临时解压目录。

提取 CLI 的四平台 response／receipt 故障共八例及 schema 重开测试通过；修订候选另以 race 验证通过（15.848 秒）；`package-final-03` 中的精确二进制按接纳报告核对 SHA256 后再跑同一集合通过（11.976 秒）。该归档 SHA256 为 `77f7dd39bd66782498a7e016dbebbcd477233251d2f483aac56b1022366283d6`。后续 GitLab 示例／公共指引修订另保留最新冻结输入和 SDK 构建；这个较早的归档不冒充含最终指引的最终归档。这是实际候选 CLI 加原生产 HTTP／配置 owner 的证据；服务 owner 重开由 Go fixture 完成。quick 的服务进程检查不证明逐成员跨版本恢复、协作 launch／Workspace／control 的完整产物组合或日常服务已经升级。

复验入口按轨道分别选择全新输出，勿重放正式状态：

```sh
TEAMX_CONFIGURATION_SELECTION_MODEL_CONFIG=/absolute/config.toml \
TEAMX_CONFIGURATION_SELECTION_OUTPUT=/absolute/new-output \
go test -tags=e2e ./internal/room \
  -run '^TestPlatformConfigurationSelectionRealDSH$' -count=1 -timeout=40m -v

TEAMX_CONFIGURATION_REAL_SNAPSHOT=/absolute/private/platform-connections.json \
TEAMX_CONFIGURATION_REAL_OUTPUT=/absolute/new-output \
go test -tags=e2e ./internal/room \
  -run '^TestPlatformConfigurationOAuthRealReadOnly$' -count=1 -timeout=5m -v

TEAMX_TEST_CLI=/absolute/extracted/bin/teamx \
go test -race -tags=integration ./internal/room \
  -run '^TestPlatformConfiguration(ArtifactSelectionRecovery|ReceiptSchemasReopen)$' \
  -count=1 -timeout=5m -v
```

最终产物：`package-final-04` 含最终生产指引和示例，归档 SHA256 为 `339315cfec31ef10cae60f875862754222b0c7b6208902e33647e260798035e1`，提取 CLI 的 SHA256 与接纳报告一致。其四平台故障／schema 重开 race 通过（20.159 秒）。该归档的 **full smoke** 13 项全部通过（109.88 秒），包括无宿主工具的原生依赖、首次启动、并发目录锁、丢失 token 不重建、模板／身份保持、真实服务 SIGINT／SIGTERM 重启、只读 bundle、固定 ACP prompt／close、输入及历史恢复和进程清理。没有改日常安装。

最终 SDK Build／Verify 的四平台组合通过，SDK CLI 同一故障集合通过（17.901 秒）；SDK 与随后归档各保留其独立构建记录，不能凭文件名相同互换哈希。最后真实 Scion 夹具的等待／owner 调整是测试文件变化，不作为一次产品部署。

工作区最终 e2e 编译曾被同步协作修改中的 `collaboration_control.go:26: undefined: collaborationLeadPreparation` 阻断；没有补写／回滚该协作现场。冻结源树包含本阶段生产代码及相应验收文件，其 e2e 标签编译通过（0.555 秒），最终 SDK／归档和上述故障 race 均从同一冻结基础完成。`git diff --check` 通过，不声称当前工作区全仓可构建或全量测试通过。

## 首次本机补验与旧 Session 失败

补充证据位于私有目录 `.local/platform-configuration-c4-followup-20261210-01/`。没有要求额外机器或另一份飞书授权。工作区本次直接回归又遇到同步任务中的 `internal/app/collaboration/execution.go` 缺 `DeliveryVersion`／`Acceptance` 等定义，保留失败日志；继续使用先前已编译的 C4 冻结源树，没有修补其他任务的类型定义。新增验收文件复制到该源树；此次未改变归档中的生产代码。

- 冻结源树扩大 race 回归通过（97.382 秒），包含 launch／plan／预检／恢复、preparation、DSH 恢复上下文，以及发行版本切换后 Room 冻结资源和安装身份保持。
- 同一最终归档提取 CLI 再跑 `TestCollaborationLaunchRealDSH`，正常／空库各三次均通过（102.449 秒，真实模型／DSH，平台任务事实仍合成）。没有改用临时重建 CLI。
- `TestScionRealWorkspace` 使用本机准确账号和原生可读正常库通过（13.473 秒）：三角色独立真实克隆、第二次克隆受控失败、保留第一份克隆、同操作显式恢复、成员原生 status／detach，以及原生依赖不可用时重启保留本地脏文件和完成回执。仅本机工作副本被修改。
- `TestPlatformConfigurationCollaborationRealRepository` 通过（13.342 秒）。正常库的原生默认分支和 changeset 经原 preflight 确认，再走实际 launch／Workspace／control；应答丢失后关闭并重开原 owner，原归档 CLI 查询同一个 `dispatch_enabled` 回执，Room、Workspace、control 和文件保持一致。实际空库经原 plan 和 launch 均明确阻断，没有初始化、创建协作 Room 或申请 Workspace。远端任务事实合成，不声称取得真实业务任务的 claim／发布证据。随后同一用例 race 通过（15.160 秒）。
- `TestPlatformConfigurationFrozenSessionRealDSH` 的最终 C2-only 对照失败（7.308 秒）。原生 Session 正常关闭，保留旧指引可恢复原 native SessionID 并记住私有 token；仅换回 C2 的两段平台指引后，候选生产 backend 恢复返回 `ErrRecoveryUnsupported`。失败前后原 `backend.json` 与 `home/AGENTS.md` 字节保持，没有消耗结清证据、重建或轮换。早期一次调用未复制测试文件导致 no-tests，另一次测试 hook 返回 typed nil 导致夹具 panic，均不计为验收结果；修正后仍实际复现，再用只变 C2 两段正文的样本排除其他协作指引变动。

阻塞原因已经定位：`room.componentOptions` 从当前内置正文重新拼接 Instructions；`dsh.configDigest` 包含整个 Instructions，`CheckResumeConfig` 还逐字核对已落盘的 `home/AGENTS.md`，因而纯指引更新也改变恢复合同。保留旧合法 CLI 命令只能解决执行入口兼容，不能解决这个 Session 指纹差异。此项不满足方案第 7.3 节；不能以原有安全轮换或 fresh Session 模型测试替代。

首次补验未通过放宽指纹、改旧文件或自动轮换来掩盖失败，C4 当时保持未完成。随后先说明冻结指引的来源及校验边界，用户明确授权按推荐范围修复，实施及最终结果见下节。

## 冻结 Session 的最小修复

上述失败随后经用户明确授权修复。DSH 的 `ResumeFrozenInstructions` 是一次恢复调用的显式选项，沿既有 `agent.Launch` 和原 factory 传递；普通调用默认仍要求传入 Instructions 与原配置一致。Room 仅在实际恢复原 Session 和两处原 Session 恢复预检启用它。新建或轮换后的新代际继续使用当前指引。没有新增平台分支、磁盘字段或回执版本，也没有修改已有 Session 文件来凑齐摘要。

`CheckResumeConfig` 与实际 `Resume` 共用原目录锁下的逻辑：有界读取该代际现存的 `home/AGENTS.md`，拒绝缺失、非普通文件、符号链接及超过当前输入上限的文件；用旧正文与待恢复的其余配置重新计算完整摘要，仍须等于原 `backend.json` 中的摘要。模型、凭据引用、能力、MCP、输入桥、DSH 二进制及执行身份等校验保留。不是先尝试新指引、失败后再回退旧指引。仅通过文字表达、但确实改变执行合同的升级，调用方仍须明确要求轮换，不能把它当作文案变化。

修复验证：

- DSH 回归覆盖同一 native Session 恢复、普通 API 仍拒绝指引变化、新代际采用新指引，以及缺失／篡改／超长／符号链接、输入上限、模型／凭据／输入桥／能力／MCP／Workspace／二进制变化和未结清记录的拒绝。预检或接纳前拒绝不消耗原证据。旧输入桥实现改变时，即使选择冻结正文仍要求安全轮换。
- `TestPlatformConfigurationFrozenSessionRealDSH` 修复后通过（10.600 秒）：真实模型和 DSH 先做旧指引同 Session 对照，再验证生产服务恢复预检及实际恢复均允许原代际继续，保留 native SessionID、私有 token 和旧指引。先前失败样本仍保留。
- `TestWorkContinuationRealRuntimeFailure/instructions-upgrade` 通过（28.580 秒）：真实 DSH、正式输入、原生 shell 和实际 service 重启，模型上游受控。本地原步骤只写一次，更新指引后在同 Session／代际续办，保留原 WorkID、输入确认和独立成员状态，完成剩余步骤。夹具现在按实际恢复意图选择 `dsh.Resume`；脚本仅计算本次续办之后的工具结果，适应原 Session 保留历史。初次修正后的夹具曾继续要求整个旧 backend 文件字节不变；实际恢复正确更新了运行／结清标记，该旧断言不适用于正在使用的同代际，现明确核对原 SessionID、配置摘要、二进制摘要、Workspace 与冻结正文保持。
- 恢复／准入／结清／原合同升级 race 通过（Room 31.288 秒）；DSH、agent 和架构组件通过（27.920／0.950／2.615 秒）。最终输入上限及 managed model 冻结／显式切换回归 race 通过（DSH 3.658 秒、Room 3.020 秒）。原输入合同升级夹具此前以任意 `turn_number=current_turn` 文本判为旧 Inbox 指引，误伤合法协作说明；改为精确检查原 `Inbox entry mode` 合同，仍验证真实合同变化必须新代际。

本次验证不启动或升级日常服务，正式账号和订阅不变。打包证据在以下最终候选记录中单独列出。

最终候选 `package-repaired-02` 来自原 C4 冻结源树加本次八个生产消费点的精确改动，未混入其他进行中的协作功能。生产输入散列与当前修复文件一致，另保存测试输入清单。原生 `darwin-arm64 standard`、四平台 `selected/v1` 的完整归档 13 项 smoke 通过（报告 66.47 秒）；归档 SHA256 为 `0f0508a28c35b89d2f0f3af0e0c1162e6d9830acd513fa32fb499ca0d0c23c24`。精确提取 CLI 的 SHA256 为 `2515718f61522edc680366ef0b7518cc10d19502b660a3cc53bdfcca2bda499c`，与归档接纳报告一致。

同一 CLI 的四平台八例故障恢复及原 schema 1–6 重开 race 通过（13.392 秒）；从同一冻结源树执行真实模型／DSH 冻结 Session 用例再次通过（11.769 秒），包括原 Session 对照、生产恢复预检及实际恢复。`go vet -tags=e2e -composites=false` 及 `git diff --check` 通过。`package-repaired-01` 的完整 smoke 也通过；随后补上按当前 `InputBytes` 上限读取旧正文的检查，使用新目录重新构建并验收最终 `-02`，不互换两个候选散列。

本机所选范围的 C4a／C4b／C4c 门槛已结清。Mac／Linux 日常服务均未采用本次构建；Linux 实机和真实远端业务写入仍不在这些证据的证明范围内。

提交前另从索引导出仅含 C2–C4 的隔离快照：组件测试、e2e 编译及真实 DSH 原 Session 恢复（10.681 秒）通过。扩大 race 首次发现 GitLab 能力帮助夹具仍按示例位置裁剪；快捷示例前移后该夹具删错了示例，现按参数识别移除，整组 race 复验通过（116.040 秒）。共享文档和 Workspace 测试仅选取相关部分，其他协作、执行改动及私有验收材料未纳入本次提交。
