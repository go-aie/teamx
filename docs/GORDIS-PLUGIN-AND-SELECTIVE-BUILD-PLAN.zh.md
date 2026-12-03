# TeamX 第二阶段：Gordis 进程内扩展与按需编译方案

状态更新：2026-12-03。**P2r.1a Skill／help 贡献闭环和 P2r.1b Agent／接入选择已实施，见[指引记录](implementation/architecture/platform-guidance.zh.md)及[能力摘要记录](implementation/architecture/platform-capabilities.zh.md)；P2r.1c 平台消息展示贡献已实施，见[消息展示记录](implementation/architecture/platform-messages.zh.md)，P2r.1 里程碑已闭合；P2r.2a.1 的三个平台切片已实施，见[飞书记录](implementation/architecture/platform-account-runtime.zh.md)及[Scion／GitLab 记录](implementation/architecture/platform-account-runtime-scion-gitlab.zh.md)，2a.1 整批已闭合。P2r.2c.1 三平台读取与普通工具执行已实施，见[读取与工具记录](implementation/architecture/platform-tool-reads.zh.md)；P2r.2a.2 三平台选择与候选查询已实施，见[选择记录](implementation/architecture/platform-selections.zh.md)；P2r.2a.3 三平台完整连接授权已实施，见[授权记录](implementation/architecture/platform-authorization.zh.md)，2a 成果组已闭合。P2r.2b 三平台四来源的通知应用已实施，见[通知应用记录](implementation/architecture/platform-notification-application.zh.md)；P2r.2c.2 三平台适用的引用、动作及 Workspace 平台适配已实施，见[引用与动作记录](implementation/architecture/platform-reference-actions.zh.md)。P2r.2c.3 原生图片／附件适配已实施，飞书／GitLab 使用所选实现，Scion 不适用，见[附件记录](implementation/architecture/platform-attachments.zh.md)。P2r.2d.1 codec 装配与普通离线读取已实施，见[保存内容记录](implementation/architecture/platform-saved-inputs.zh.md)；P2r.2d.2 旧升级路径依赖退场与兼容验收已完成，无新增格式迁移，见[升级收尾记录](implementation/architecture/platform-upgrades.zh.md)，八种公开入口已执行初次联合构建／新根启动扫描，七个裁剪组合当时仍有 Room 原生回引，联合出口未通过，见[八组合记录](implementation/architecture/platform-matrix.zh.md)；第 6.6 节 P2r.2e 的 2e.1 GitLab 编译边界已闭合，排除 GitLab 的公开入口及完整入口通过构建／新根启动，见[实施记录](implementation/architecture/platform-gitlab-compilation.zh.md)；2e.2 Scion 编译边界已闭合，排除 Scion 及完整公开入口通过构建／新根启动，见[Scion 实施记录](implementation/architecture/platform-scion-compilation.zh.md)；2e.3 飞书编译边界已闭合，排除飞书及完整公开入口通过构建／新根启动，见[飞书实施记录](implementation/architecture/platform-lark-compilation.zh.md)；2e.4 八组合联合复验已完成，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md)，P2r.2 里程碑闭合。P2r.2／P5 的目标和完成条件统一覆盖三个平台，不再以飞书代表全部。** P0 基线与交接、[P1a 公共目录解耦](implementation/architecture/platform-catalog.zh.md)、[P1b 外部工具装配](implementation/architecture/extension-assembly.zh.md)、[P2n 通知运行绑定](implementation/architecture/notification-runtime.zh.md)、[P2t 所选工具运行边界](implementation/architecture/tool-runtime.zh.md)及[P4a DSH 工厂](implementation/architecture/agent-factory.zh.md)已完成，不重复实施。P2r 已完成；P5 平台选择性交付的实现与 macOS ARM64 联合出口已闭合，其他正式目标仍按原发布门槛逐目标验证；P3 尚未完成；P4b 已有后续执行、恢复等可复用积累，但能力归属整理与完整出口未闭环。P0 历史证据见[交接记录](implementation/architecture/plugin-handoff.zh.md)，第一阶段范围仍以[模块边界方案](ARCHITECTURE-MODULE-BOUNDARIES-ANALYSIS.zh.md)为准。

2026-11-30 复核基线为 TeamX `3644910` 加当时工作树，范围及定向验证见第 9.0.3 节；2026-12-01 的 1c 设计约束对照为 `e7953bc` 加当前工作树，该次仅调整方案。本次在 `8eb9c13` 加既有工作树上完成 1c 消息展示；Room 应用依赖和产品选择尚未闭环。11 月 28 日的动态平台身份提示、交互卡片和包组装复核保留在第 9.0.1、9.0.2 节；其中旧提交哈希受仓库历史重写影响，不作为当前可解析版本。已有底层实现、公共目录、通知内核和卡片边界直接复用，Session 兼容与执行恢复成果按第 7 节保留，不能将这些准备计作完整 P2r 或代码／资源裁剪完成。

**既有选择性交付的四个里程碑保持 P2r.1 → P2r.2 → P5a → P5b。P2r.1a／1b／1c 已完成；P2r.2 按“平台流程各自保留、自然共用机制复用”调整设计，2a–2d 是成果分组，实际批次见第 6.4 节。P2r.2a.1／2a.2／2a.3／2b／2c.1／2c.2／2c.3（飞书／GitLab／Scion 适用能力）已完成，2d.1／2d.2 和 2e.1／2e.2／2e.3／2e.4 已完成，P2r.2 八组合联合出口已闭合，P5a.1a／1b、P5a.2 和 P5a.3 已完成，P5a 配方／入口矩阵／原流水线接纳闭合，见[入口构建矩阵](implementation/architecture/teamx-build-matrix.zh.md)、[TeamX 配方记录](implementation/architecture/teamx-build-recipe.zh.md)及[打包接纳记录](implementation/architecture/teamx-build-packaging.zh.md)，可在此停止；P5b.1a 依赖推导与缓存及 P5b.1b 交付消费者与升级边界已完成，见[供应与缓存记录](implementation/architecture/teamx-delivery-dependencies.zh.md)和[消费者与升级记录](implementation/architecture/teamx-delivery-consumers.zh.md)，P5b.1 闭合；P5b.3a 资源机制预验已完成，见[隔离资源记录](implementation/architecture/teamx-build-resources.zh.md)，P5b.2a Scion 和 P5b.2b GitLab 前端切片已完成，见[Scion 前端记录](implementation/architecture/platform-scion-settings.zh.md)及[GitLab 前端记录](implementation/architecture/platform-gitlab-settings.zh.md)；P5b.2c 飞书前端及共享接点结案已完成，见[飞书前端记录](implementation/architecture/platform-lark-settings.zh.md)，P5b.2 整体闭合；P5b.3b 完整资源生成与八组合排除已完成，见[所选资源记录](implementation/architecture/teamx-selected-resources.zh.md)，P5b.3 闭合；P5b.4 归档、安装与兼容联合出口已在 macOS ARM64 通过，见[联合交付记录](implementation/architecture/teamx-delivery-closure.zh.md)，P5b 在该目标闭合；Linux amd64 已按实际部署 standard／SRT 组合补齐关键差异功能验收，见[Linux 服务补验](implementation/architecture/teamx-delivery-linux.zh.md)，复用通用八组合证据；不代表全部正式目标均已验收。** P5a 保留配方／元数据、入口构建、流水线接纳三批，首批拆为 SDK 与 TeamX 两个执行切片；P5b 保留依赖／清单、前端边界、资源编译、安装兼容四批，细分交付合同、三平台前端和资源预验／完整生成。资源预验前置到前端拆分之前，升级拒绝已在交付合同批次落地，资源预验、完整资源生成及本机归档／安装联合出口均已通过；接缝见第 8.3–8.6 节，执行顺序及停止点见第 9.6 节。P5 是既有产品包组装的明确后续落点，本轮先贯通平台通知／工具及其依赖和资源，不要求其他差异内容同步插件化。P3 改为有实际生命周期收益时选择的独立支线；P4b 随第二后端需求收敛，不作为平台主线前置。

空间／多用户的发布顺序与验收状态仍由[空间方案第 11.2 节](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#112-唯一联合实施顺序)维护，本方案仅排列扩展支线内部顺序。S1／S2 已实施；后续认证、SRT 与 Linux 打包已有代码及不同层次证据，未关闭的真实组合出口按空间方案及其实施记录保留。无需重做这些实现，也不能用它们宣称 Gordis P3／P5 完成。两条路线不互设新增前置；共享文件／owner 的修改顺序协调，不同时改写同一接缝。

**P6：完整平台扩展接入闭环已完成。** P6a／P6b 的带账号工具及通知入口继续沿原 owner；P6c 已通过公开独立 module、16 选择＋默认入口、专属资源、代表归档及旧身份／保存保护联合出口，见[作者与交付记录](implementation/architecture/platform-author-delivery-extension.zh.md)。受控平台只在测试静态装配中选入，原三平台默认不变；真实 Gmail G0–G4 仍另行核验和实施。

## 1. 当前目标与范围

既有 P0–P5 主线集中解决三件事：飞书、GitLab、Scion 三个平台当前已有的能力全部经各自可选工厂解耦；所选扩展代码与资源可以按需编译交付；现有 DSH 经收敛的后端合同运行，为后续同样基于 ACP 的 Codex 接入留下边界。新增 P6 承接其成果，已补齐同类完整新平台的扩展接入出口。

**三平台全部解耦是既有 P2r／P5 主线目标。** 任意一个平台都应能独立选入或排除，未选实现不通过核心、部署装配、历史读取、Workspace 或共享应用目录回引。每个平台按实际已有能力及允许的部署模式验收，不要求三者实现相同功能，不改变现有部署禁用策略或开放未验收能力；一个平台先通过只表示其切片完成。第 6.4 节给出逐平台实施责任，第 8.2 节给出全部八种平台集合，第 10 节定义整阶段出口。

与 Space 共用已有显式装配及资源作用域，剩余工作优先收敛平台应用接缝和指引贡献，再按实际发行需要完成选择性构建。User／Space／Room、授权、目录与业务存储共享同一内核，不为个人／多用户各写一套插件化业务模型。

**近期范围与长期目标分开。** 当前优先平台通知／工具的插件化，以及其代码、指引、前端和运行依赖的可组装交付；长期目标是所有产品／部署的差异组装都能由插件贡献与显式配方表达。core／standard／full 是这一机制的实际消费者，包含平台之外的差异也不影响先取得平台部分收益。未插件化部分暂沿现有实现与打包规则组合，后续逐类迁入同一机制；不为本轮提前抽象所有模块，也不把不变的核心状态机机械包装成插件。长期完整插件化不等于动态安装、热替换或跨进程 RPC。

| 事项 | 本阶段工作 | 完成条件 |
| --- | --- | --- |
| 扩展入口 | 纯工厂、必要公开合同、显式 Compose；飞书／GitLab／Scion 全部既有能力按平台拆成可选包 | 默认三平台保持，三平台各自可独立选入／排除；最小外部 Go 扩展能参与装配 |
| 指引与展示 | 平台拥有 Skill、主题、工作流说明及专用帮助；共享指南只保留通用规则与发现入口 | 新扩展可贡献指引；被排除能力不再出现在有效指引和操作入口中 |
| Gordis 装配（可选） | 对有实际收益的选定服务使用进程内 Plugin，负责启动、Ready 和关闭排空 | 原关闭协议保持，重复装配／资源协调实际减少；无新增动态热替换入口 |
| 按需编译与产品包组装 | 复用 Gordis Build 和现有打包机制，以产品配方选择平台贡献及依赖供应方式 | core／standard 的平台部分实际接通，full 复用配方但保留自身发布门槛；八种平台集合及外部扩展组合独立验证 |
| Agent 准备 | 用 DSH 验证工厂、ACP 能力与生命周期边界 | 不新增 Codex runner、配置、进程或入口；DSH 行为保持 |
| 存储 | 复用现有本地文件存储；必要时显式转换阻碍解耦的操作／配置格式 | 正文、身份、Seq／消费、回执、owner 和恢复语义保持；格式确需变化时按第 6.5 节迁移并退场旧兼容 |
| 完整平台扩展接入（P6 已完成） | 补齐带账号工具、通知配置、前端贡献及交付的真实接缝，复用已有业务 owner | 受控第四平台从正常管理／成员入口接入；再增加同类平台只增加自身实现、贡献和外层静态装配／元数据，不增加共享业务处理器的 provider 分支或原生 DTO |

本阶段不做存储插件化、公共存储 Provider／Lease 或数据库替换，不做跨进程插件、RPC、运行时安装／卸载／热替换、插件市场或新 Profile 配置体系。若保留旧格式会制造复杂转换与长期双路径，允许第 6.5 节限定的一次性数据转换，不扩大为存储重构，也不授权修改日常数据。现有 DSH 和工具运行子进程的方式继续保留，它们不是本阶段要实现的通用进程插件机制。

Gmail 等真实新平台按具体任务交付。P6 先以受控平台验证与原生服务无关的完整接入合同，实际 Google 认证、CLI、邮箱增量和发送语义仍归 Gmail 方案。本方案不以真实 Gmail 账号或真实 Codex 接入为完成条件，也不以未来功能代替现有调用验证。

## 2. 两阶段关系与成本控制

第一阶段在现有功能和数据上形成领域、应用、传输及持久设施的真实包边界；本方案增加可选实现装配和构建交付。与 Space 的实施顺序统一后，按真实消费者穿插推进，避免先按全局单所有者完成全部插件化，再重做空间作用域；也避免多 Space 先复制初始化路径，之后再拆一次。领域状态机、存储和运行协议继续保持各自 owner，不一次全面改写。

当前采用按分支交接：P0 分别核对平台与 Agent 切片的调用、恢复、撤权和关闭链。未迁移的 Room／Inbox／Member／配置 owner 可以继续提供已验证的命令／查询适配，但其访问、锁和结清责任必须明确；若还需跨包直接改字段、转移第二个 owner 或重做持久证明，先限定并完成相应 R 准备单元。暂缓 R1b、R2、R4、R5b.2 或 R7／R8 不自动阻断，也不自动放行。此安排只改变所选切片的进入方式，不把第一阶段整体标为完成，不提前抽象全部文件存储。

P0、P1a、P1b、P2n、P2t 和 P4a 已完成，不重复实施。S1／S2 已通过普通 Go 工厂及原 manager 生命周期形成空间边界。P2r.1／P2r.2 及 P5 已按各自记录形成指引、应用和选择性交付成果，正式目标限制保留；P6 已补完整新平台接入，已有组合继续可用。P3 只有在选定服务确有重复资源装配或依赖协调问题、窄适配能实际简化它且保持原关闭协议时才开展，不因阶段编号或框架可用而包装已有 Manager。P4b 按第二后端需求独立收敛。

当前新增成本是隔离 Provider 的传递依赖、收敛真实跨包参数与运行绑定、必要类型归属调整，以及验证所选配置／codec 与产品组合。已有平台授权、取消和恢复机制继续保留，不能把其全部业务复杂度计作新增工作。外部作者确有消费者才公开最小类型；多存储一致性、通用 RPC 和第二后端真实接入不在本轮，不为这些目标建立空接口或预备实现。

收益以新扩展少改公共代码、所选实现可独立验证、未选择实现不进入相应依赖与资源闭包衡量。Gordis 只接管确有需要的服务生命周期；领域 Actor、Repository 和每个业务对象不机械包装成插件。

P6 是既有 P2r／P5 之后新增的扩展接入里程碑，不重开已验收的三平台裁剪阶段。其进入条件、当前代码缺口、实施切片及第四平台行为出口见第 9.6 节；推荐先完成当前目标的 P5 交付，再按 P6a／6b／6c 推进，P3／P4b 保持独立。各子项同时交付实际调用与验证，不先增加一轮没有消费者的公共接口。

## 3. 参考依据

最初源码对照：TeamX `633a0f2`、Qi `7a8e2f7`、Gordis `44c780f`，以当时工作区文件为准。P0 重新确认实际基线、版本与工作区差异；相邻仓库只供本地对照，不是发行构建的隐含依赖。

- [Qi Application／Extension](../../qi/kernel/boot/application/application.go)：能力描述与激活分开，工厂零启动，重复标识报错。
- [Qi 构建约定](../../qi/kernel/docs/building.zh.md)：构建选择决定进入程序的扩展，运行配置只启用已编译类型。
- [Gordis 类型与实例](../../gordis/definition.go)、[Host](../../gordis/host.go)：固定类型目录与服务实例生命周期分开。
- [Gordis Build](../../gordis/build/README.zh.md)、[自定义适配示例](../../gordis/build/examples/custom/buildconfig/adapter.go)：应用拥有装配规则，构建库提供解析、编译和交付。
- [现有 DSH ACP 接入](../internal/agent/dsh/session.go)、[输入桥接](../internal/agent/dsh/input_bridge.go)：ACP 通信与 TeamX 持久接收桥接需要分别识别。

不引入 Qi 的进程工具层或 Gordis RPC。普通领域模型与存储语义不依赖 Gordis，Key、贡献绑定与 Scope 留在插件集成侧。

## 4. 装配关系与运行责任

本章按职责区分核心、平台实现和装配层；当前部分平台职责仍位于 `internal/room`，不能用目录名直接推断职责已隔离。第 4.1 节记录现状，第 4.2、4.3 节定义目标交互与边界，第 4.4 节将差距映射到已有实施单元。目标不是已实现 API，Gordis 资源生命周期仍仅在独立 P3 通过后成立。

| 层次 | 内容 | 权威 |
| --- | --- | --- |
| 构建选择 | 工厂包、版本、工具与资源 | 配方／生成入口 |
| 静态能力目录 | Provider、来源、工具、codec 和配置描述 | 所选工厂与 Compose |
| 部署组合 | 身份来源、目录访问、原生／隔离执行、Computer 环境取得及资源策略参数 | 启动装配层；个人原生 DSH 无 SRT 前置，S3／S4 补轻量共享托管实现，精细硬配额后置 |
| 进程内服务 | 所选能力的启动、Ready、资源和关闭 | TeamX 装配与受限 Gordis 生命周期 |
| 业务对象 | Platform 连接、订阅、Room、Member、Session、Grant | 现有领域 owner 与持久合同 |

一个 Plugin 类型不等于一个账号，一个实例也不必等于一个 Room 或 Member。优先在平台实现服务等明确资源边界接入；订阅、成员执行和存储 owner 继续由原应用服务管理。服务设置和成员 Runner 配置仍是选择／绑定事实，不另维护一份 Profile。

先对静态选择好的进程内服务使用依赖、Ready 和清理能力，不开放插件重启、安装或热切换。已有业务启停继续走原命令，不等同于卸载实现。

启动失败清理已获取资源；关闭时封闭新准入，按既有合同取消或等待已受理工作，排空后再关闭底层资源。Scope 资源责任与领域提交、工具结果、后端持久接收证明分开，不能以框架停止替代业务结清。实际跨调用持有贡献时才使用 generation 租约，不给纯查询机械增加租约。

Plugin generation、RoomInstance、MembershipID、Platform Generation、Session generation 和 Grant 保持不同含义。应用服务接收必要的类型化合同，不接收全能 Host／Scope 或通用 service locator；不建立第二套业务 owner。

Space runtime epoch 也独立保留。插件类型及纯描述可以共享，连接、凭据上下文、通知运行资源、Computer 客户端及未完成操作按空间装配；同一个类型不意味着所有空间共用可变单例。S2 先用原生命周期验证空间独立，Host／实例布局到独立 P3 实施时再按真实资源范围验证；未实施时不创建预备 Host。Space 的创建／归档按业务生命周期实例化或停止所选服务，不开放运行中安装、任意插件重启或热替换入口。

SpaceRuntime 直接拥有一份现有 roomManager，后者继续管理 Room 集合及业务关闭协调；通知 Manager 等专项对象保留自己的 worker／排空责任。不再新增一层 manager 镜像 Room、Session 或未完成操作，不将整个 roomManager／Store 塞进插件，也不以插件逆序清理替代核心并行关闭协议。

个人与多用户的实现选择集中在启动层，业务调用只接收必要身份、SpaceContext 和窄能力。用户数上限、额度等优先做类型化参数；注册／Ready 不赋予空间访问权，个人入口也执行共用 owner 检查。多用户必需认证／隔离实现缺失时明确失败，不允许通过空插件或回退个人实现获得表面可用。Gordis Scope 的可见性不代替 User／Space 授权或 OS 文件隔离。

认证、用户管理和资源授权分别组合。认证模块的首次消费者、CSGClaw 源码参考及托管验证边界见[空间方案第 9.1 节](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#91-在统一用户模型上开放多账号登录与管理)：OpenCSG 实现只处理登录协议并输出受验证外部身份，本地 User 映射、会话、auth version、准入与撤权结清仍由共用宿主负责。完整用户管理界面通过同一命令操作本地用户状态，可配内置或第三方认证；认证提供商不能直接授予 Space 或部署管理权限。Room／Inbox／History／Agent 不判断提供商，不因替换认证而改其核心协议。

未来 Gordis 认证插件贡献实际认证工厂及必要资源，认证类型不强塞进平台通知／工具的 Provider 描述。静态注册与工厂校验零远端访问，真实登录时才使用配置固定的端点；实例与 Scope 仅管理实际持有的资源，不为了套用通知服务 P3 创建空 worker。宿主拥有登录尝试、身份绑定和会话持久状态，插件 generation 不替代用户 auth version。切换提供商按受控配置／身份绑定流程处理，不开放运行时热替换；未完成 Gordis 接入前不预建公共认证 API 或通用 Host。

个人／托管差异按能力合同组合，不各自包装整套业务插件。模块与策略的对照见[空间方案第 5.5 节](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#55-部署组合与按空间实例化)：认证来源、用户初始化／准入策略、GitLab 应用目录与 OAuth 交换能力、应用管理入口及执行环境分别选择。先用普通 Go 工厂满足真实消费者，后续 Gordis 薄适配只贡献相应工厂／能力和实际资源；额度或初始化规则可保持类型化策略，不制造空插件或通用服务定位器。

DSH 后端与执行环境分开：复用已有 `agent.Factory`／`Host` 及 ACP／Session 协议，S3b.1 在实际接点形成原生执行、SRT 执行的最小合同。个人默认原生 DSH，不检查或启动 SRT；多用户 Linux 选择经 S3 验收的 SRT，实现缺失或隔离不可用时拒绝，不回落个人路径。启动、运行检查、恢复、轮换和模型验证使用同一选择；执行模块持有进程／代理等实际资源，原 Session、Store 锁、输入消费与结果确认仍由原 owner 负责，不复制两套 DSH 后端或仅改启动命令。

后续 Gordis 执行插件只贡献工厂和实际资源生命周期，不把 Session 变为插件实例，插件 generation 不替代 DSH 本体、执行策略或 Session generation。复用 S3a.1 独立机制证据，在 S3b.1 的 Go 模块实际接入中闭合 DSH 兼容，不预建通用框架或等待 P3／完整 P4b。S3b.2a 只闭合首发工具、未选入口禁用及基础保护；S3b.2b 托管 Git 代执行独立后置，不能通过调用个人实现绕过。基础额度／超时保持类型化策略，精细硬配额后置，不制造空资源插件或弱化数据／执行隔离。

GitLab 的个人实现读取所属空间私有应用，托管实现读取控制面应用目录并经受限服务交换／刷新；公共编排固定 User／Space／应用版本与操作 ID，所属空间原 owner 校验并提交 grant。共同合同返回应用引用和公开元数据，托管 Secret 不返回空间或 Agent。应用管理权限由所选能力提供，个人自建／导入、授权与刷新路径定向回归；未选托管 GitLab 的组合不开放该入口，不借个人配置兜底。替换模块不要求改 Inbox／History／Agent／Room 核心协议，注册或 Scope 也不代替授权／结清。

GitLab 应用／纯 API（S4b）、核心代执行 Git 仓库操作（S3b.2b）与已验收沙盒内 Git 分别声明。S4b 不自动注册托管 clone／fetch／push 等能力；S3b.2a 按所选目录／能力策略关闭多用户的 UI、直接 API／CLI、自动仓库准备与工具转调路径，基本文件操作和个人原 Git 保留。S3b.2b 后续经真实正常入口适配与对应 S5 验收后才启用，授权、凭据租约和 unknown／结果 owner 继续共用；未来可作独立 Git 执行能力贡献，不复制平台账号或业务状态。

后续 S4c.2 作为独立迁移命令模块按需装配，未来可贡献 Gordis 命令入口，不创建常驻迁移服务，也不为首发预建迁移框架。命令仍调用原唯一 owner 的停用、结清、登记与恢复合同；它的可选交付不削弱普通版本升级和备份恢复。S4c.1 永久删除与 S4d 用户管理分别保留自己的状态责任，不并入认证插件。

### 4.1 当前平台与核心的实际交互

基线为 `3644910` 加工作树，验证范围见第 9.0.3 节。当前普通入口为 `cmd/teamx → extension.Compose → boot.Run → room.RunWithCatalog`；Catalog 负责所选静态声明，Room 仍聚合多项平台应用实现。当前关系可概括为：

```mermaid
flowchart TD
    E["显式扩展选择 / Compose"] --> C["Catalog：来源、工具、codec、引用能力"]
    C --> R["Room 装配与应用编排：仍含具体平台依赖"]
    R --> N["共用通知 Manager / 原持久 owner"]
    N --> S["平台 Source / Runner"]
    S --> X["平台原生客户端 / CLI / 远端 API"]
    R -. "专用 Reader、Execute、Prepare 依赖注入" .-> S
    R --> L["飞书内部 Tool Runtime / Host"]
    R --> T["GitLab、Scion 受管进程调用"]
    L --> X
    T --> X
```

图中是装配与调用关系，不是纯 Go import 图。注入的专用依赖可能继续回到 Room 方法；有 Catalog 和绑定入口不代表平台应用规则已全部迁出。

| 平台 | 通知现状及核心接点 | 工具现状及核心接点 | 尚未隔离的代表职责 |
| --- | --- | --- | --- |
| [GitLab](../internal/app/builtinplatforms/gitlab/definition.go) | events／todos 各有来源、进度与 codec；Room 经 `preparePlatformEvents`／`preparePlatformTodos` 提供专用准备，准入、配置和凭据恢复仍含原生分支 | `teamx-gitlab`／glab 走原进程调用；受管引用／动作另走原解析、图文准备及账本路径 | OAuth／应用选择、项目／过滤器配置、通知恢复、图片／动作准备；托管 API 与 Git 仓库执行保持既有区别 |
| [飞书](../internal/app/builtinplatforms/lark/definition.go) | messages 使用 SearchSource 及 BindRuntime；窄 RuntimeHost 供给账号／状态快照，Room 仍注入 ClientFactory Reader 并处理成员接收配置 | 内部 Tool Runtime 已隔离命令解析；Host 的 Read／FetchDocument 仍调用 Room 飞书方法，受管动作沿原核心入口 | 原生授权 session、群选择、权限／能力解释、读取／文档／图片实现和公共 DTO 中的 Chat 类型 |
| [Scion](../internal/app/builtinplatforms/scion/definition.go) | workitems 已有 Source／BindRuntime／codec；Room 注入 `executeScionNotification`，承担调用登记、目标重查和原生执行准备 | `teamx-scion`／scn 走原进程调用；程序依赖、凭据文件及运行准备仍在 Room 专用接点，不具有已开放的受管 ReferenceCapabilities | 原生登录／凭据、程序与账号准备、仓库选择及 Workspace 关联；不把现有 CLI 能力推导为受管动作能力 |

除上表所链能力声明外，源码核对入口为[通知依赖绑定](../internal/room/platform_notification_bindings.go)、[工具装配](../internal/room/tools.go)、[内部工具 Host](../internal/room/tools_builtin.go)、[Scion 通知执行](../internal/room/platform_notification_scion.go)及[选择记录](../internal/room/platform_selection.go)。这里列实际差异，不要求三个平台统一使用内部 Runtime 或统一改成 CLI。

当前已形成的共同边界应直接复用：

- 通知 Source 定义原生 State、查询及进度变换；共用通知 Manager／source owner 负责受控提交、原子保存、调度和交付。目标持久收件与来源 Acknowledge 是两次提交；后者是来源本地交付确认，不表示远端通知已读，更不表示 Agent 已消费／完成。
- 工具调用保留准确成员／账号准入、Call 和取消／输出结清；原生 CLI、内部读取和受管动作是不同路径。受管动作另有目标证据、图片 pin、最终 dispatch、幂等与 unknown 合同，不能把任意 CLI 的退出码当作动作账本回执。
- 连接／选择已分离部分平台处理器，但仍接收 `*roomManager`；公共记录包含原生类型，平台方法仍可能解锁远端读取再加锁重查。HTTP／CLI／卡片入口分文件不等于可跨包调用。
- 核心保留身份、成员／目标、输入存储和业务关闭责任；平台规则仍有一部分与这些责任交织。外部最小工具／通知已证明公开装配可用，不据此宣称外部作者已具备全部连接、授权、图片、动作或前端合同。

### 4.2 目标架构与交互（未实施部分）

#### 4.2.1 代码依赖与装配

下图仅表示目标 Go 依赖方向：

```mermaid
flowchart TD
    A["产品入口 / Space 装配层"] --> K["核心应用与原业务 owner"]
    A --> P["所选平台应用适配"]
    K --> I["中立合同与必要值类型"]
    P --> I
    P --> N["所属平台原生实现"]
```

装配层选择工厂并注入实例，不持有另一份账号、订阅或 Session 状态。核心经窄合同调用能力；平台实现可以使用受限宿主合同取得快照、访问 lease 或提交操作，但不能反向依赖 Room 包。中立合同不导入具体平台，核心不经默认全集工厂重新引入被排除实现。合同复用第 6.1 节的既有 Bind／Host／codec，按实际操作族补缺，不建立覆盖所有能力的大 Host。

构建配方与 Gordis Build 属于构建侧：选择工厂、生成入口和资源清单，产物启动后使用普通显式装配。P3 若有收益，只在装配侧管理选定资源的启动、Ready 和关闭，不成为每次业务请求必经的查找／路由层。平台注册、部署策略、账号连接和成员权限分别保持原事实来源。

#### 4.2.2 运行交互与提交顺序

以下步骤描述应保留的职责顺序，不是待重写的通用执行协议。平台自己的完整流程各自保留，共用机制沿既有核心调用；只调整真正跨包的接点，不强制使用一份请求 DTO、一种执行技术或统一授权状态机。完整调用族的当前 CLI／HTTP／后台／UI 入口接同一实际实现。

| 操作链 | 核心与平台之间的目标交互 | 提交与失败责任 |
| --- | --- | --- |
| 通知配置及启动 | 核心核验主体、账号、成员／目标和预期版本 → 平台解释原生配置与接收范围，返回候选 → 原 owner 重查并提交 → 原 Manager 按所选来源启动 | 平台定义配置／进度语义，原 writer 保存；未允许采集时仍可有纯本地历史读取，不创建第二个订阅表或 Manager |
| 查询到 pending | 原调度器经准入取得固定 scope → 平台 Runner 在锁外进行有界查询，构造经过原生校验的 State 候选 → StepHost.Commit 经原版本检查提交 | 平台只在 Commit 成功后推进自己的运行缓存；撤权、切账号、版本变化或保存失败拒绝旧候选，不写入新账号状态 |
| pending 到正式收件 | 原 Manager 从已提交 pending 取稳定交付 ID → 经目标门槛调用原持久收件 → 成功后在最新来源 State 上应用 Acknowledge 并保存 | 收件失败不确认；确认失败保留原交付身份并按原去重协议恢复，不推进 Agent 消费，不改成远端查询成功就确认 |
| 普通工具／读取 | 核心固定准确入口、账号、成员及 Call → 绑定所选内部读取或原进程实现 → 平台执行并解释结果 → 沿原传输输出及 Call 结清 | help 沿原零凭据路径；取消、撤权和慢输出继续由原调用 owner 等待。保留 CLI 与内部 Runtime 差异，不新增任意 CLI 写入的自动重试或账本保证 |
| 受管动作 | 核心读取原目标／动作身份和授权依据 → 平台完成原生目标、权限及材料准备 → 保留核心最终 dispatch 检查 → 原执行与账本提交／回执读取 | 原图片 pin、幂等、已知／unknown 和晚到结果均保持；远端成功、协议取消或网络错误不能单独决定本地业务终态 |
| 连接／授权／选择 | 核心接纳带原 source_seq 的操作，固定身份与版本 → 平台处理原生输入、账号核验和认证／远端读取 → 核心重查并沿原唯一 owner 提交／冻结回执 | 原生认证可能在取消或错误返回前产生效果，沿原操作核实／恢复；凭据 writer、flight、lease 和临时 session 按完整生命周期交接，不复制或隐式回滚 |
| 历史与展示 | 核心按保存的来源／版本选择 codec → 平台在本地严格解码并投影 → 核心保留正文、Seq、阅读／消费和公共容器；平台展示模块解释原生内容 | 不读取远端账号补正文；缺 codec 沿原保护拒绝，缺展示模块按已保存证据只读回退，不据此删除历史或继续未完成业务 |

以代表选择操作说明锁边界，图中远端读取不持有核心锁：

```mermaid
sequenceDiagram
    participant U as 原 CLI / HTTP / 卡片入口
    participant C as 核心操作 owner
    participant P as 所选平台适配
    participant R as 原生客户端 / 远端
    U->>C: 原操作 ID、主体、草稿及预期版本
    C->>C: 锁内准入，取得固定快照
    C->>P: 锁外调用，传精确请求与受限访问能力
    P->>R: 原生查询或核验
    R-->>P: 原生结果或错误
    P-->>C: 已校验候选、证据或错误
    C->>C: 锁内重查身份、账号和操作版本
    C->>C: 原 owner 保存结果及冻结回执
    C-->>U: 原操作结果或明确拒绝
```

这是查询／选择的正常成功路径；并发胜出、取消、凭据落盘和 unknown 等按对应原合同处理，不强行压成一个通用事务。平台不能接收 Lock／Unlock 或任意 Get／Set／Save 回调来模拟跨包 `roomManager`；若仍需要这些能力，先缩小操作族并收敛原应用边界。

### 4.3 核心、平台与装配层的职责边界

| 事项 | 核心／共用机制保留 | 平台实现负责 | 装配层负责及禁止越界 |
| --- | --- | --- | --- |
| 账号与准入 | User／Space／Room／成员及账号绑定、版本、部署策略和业务权限门槛 | 原生身份／实例、认证协议、所需权限和证据解释 | 选择支持的工厂与策略；静态注册或 Ready 不授予账号／成员权限 |
| 凭据与原生认证资源 | 原连接／凭据登记、代际、访问 lease、撤权及操作提交合同 | 需要原生格式的 token／配置访问、CLI 认证过程及所属临时资源 | 复用当前私有凭据供应及作用域；逐项固定唯一 writer、flight、取消与等待句柄，不笼统把全部凭据搬给任一方，不新建缓存或刷新器 |
| 通知配置与进度 | 订阅身份、目标／成员门槛、版本重查、共用调度及原子持久提交 | 原生接收范围、游标／时间窗／过滤器、State schema 和变换 | 绑定所选 Source 与其窄依赖；共用层不解码无校验 map，也不拼接不同来源的游标 |
| 收件与消费 | 稳定交付身份、pending 提交／确认协调、正式收件、已读／消费及任务状态 | 原生事件解释、内容／来源证据和局部去重语义 | 保持通知 Manager、输入 Repository 及原 writer；不让来源自行宣布 Agent 已消费或任务已完成 |
| 工具与动作 | Calls、绑定／授权、原动作账本、图片发布／pin、幂等、最终 dispatch 与结果结清 | 内部读取或 CLI／API、原生目标／权限／图片协议与错误解释 | 按能力选择执行方式；不强迫所有工具套用同一 Runtime，不给普通 CLI 自动附加受管动作保证 |
| 保存内容与类型 | 中立身份、操作头部、公共消息协议、格式版本、目录锁与存储健康 | 原生 DTO 的严格 codec、历史 schema 解释和业务投影 | 分别选择运行能力与历史只读能力；不能为消除 import 而把所有类型改成无约束 JSON |
| 指引与前端 | 共有规则、发现／摘要投影、消息容器、阅读状态、公共安全渲染和观察作用域 | 平台 Skill／主题、原生配置说明、卡片／消息／头像及 Markdown 原生解释 | 同一选择事实装配贡献；复用现有协调器，不新增表单引擎、权限 owner 或观察通道 |
| 关闭与恢复 | 原 roomManager 的冻结、取消、并行等待、持久结果及超时保留／重试权威 | 所属客户端、原生进程和临时授权资源的取消／释放及准确完成反馈 | 原生命周期优先；可选 P3 仅薄适配资源，不以 Scope 清理代替业务结清，不为 Session 增设插件状态机 |

所有跨边界值都应能说明固定身份、版本和有效期；快照是只读投影，lease／句柄是原 owner 的受限能力。核心只持有经校验的值／快照或窄接口，不直接操作平台运行时的可变内部对象；平台不持有 manager／Store／全能 Host。仅为消除品牌分支而改名为通用方法不算完成。字段、原生资源或状态责任确需迁移时，按第 6.3 节记录完整生命周期及旧格式证据。

### 4.4 当前差距、迁移单元与复杂度约束

| 当前接点／差距 | 目标及必须保留的 owner | 实际删除或收敛的内容 | 对应单元与可复核出口 |
| --- | --- | --- | --- |
| 全集 Skill embed、GitLab topic 特判及多处平台说明 | 指引随所属声明进入同一 Catalog；账号准入、部署限制仍由原 owner 决定 | 全局平台正文读取、重复示例及平台专用 help 分支 | P2r.1a：公开作者到真实读取闭环；1b 再处理 Agent／接入事实，资源字节排除留 P5b |
| 固定前端卡片装配，消息／Markdown／头像枚举平台 | 同一所选贡献集合注入现有协调器和公共渲染器；时间线／消费 owner 不变 | 各消费者的重复平台名单与原生解析，不重做已拆出的卡片 | P2r.1b／1c：未知 Provider 回退、两处消息一致和原安全保护；P5b 另查实际模块／样式资源 |
| 连接／选择处理器依赖 manager，共用记录引用原生类型 | 原接纳／重查／提交留核心，原生查询／校验归平台；凭据与操作 writer 不复制 | 固定业务分派、平台知识和该操作的原生 Go 类型回引 | P2r.2a：完整调用族、旧 JSON 往返、取消／并发／重启回执；类型不能拖到 2d 才统一处理 |
| Room 专用通知准入、配置／恢复和 Reader／Execute／Prepare 绑定 | 复用 Source.Bind／RuntimeHost／StepHost，原订阅与收件 owner 不变 | 三平台的原生准入／配置／恢复分支及非必要执行依赖回引 | P2r.2b：配置到持久收件后确认，版本／撤权／迟到／去重／关闭合同保持 |
| 内部 Tool Host 固定飞书读取，引用／图文及原生执行准备散落 | 所选适配完成平台执行，原 Calls、动作账本、pin 与 dispatch 不转移 | 代表调用族的固定读取、准备和错误解释分支 | P2r.2c：准确账号、输出结清、幂等／unknown、图片与撤权；覆盖飞书／GitLab 已有动作，Scion 的普通 CLI 与未提供能力按实际合同验收 |
| 历史 codec／投影与运行实现传递依赖，保存能力缺失需诊断 | 平台保留严格本地解释，原 Repository／writer／锁保留 | 历史读取的隐式完整工厂与阻碍解耦的兼容分支；必要格式转换独立执行 | P2r.2d：普通离线／升级／缺能力保护；独立历史产品按实际需求，相关调用族结案后检查八种平台集合的真实入口依赖 |
| 固定产品入口、辅助程序及 Web／Skill 资源清单 | 外层配方贯通生成入口和原流水线，业务 owner 不变 | 所声明平台范围的固定全集装配和重复输入盘点 | P5a／P5b：按第 8.3 节核对代码、元数据、资源、归档和旧数据，保留既有非平台固定项 |
| 现有 Manager 各自管理资源，尚无 Gordis Host | 有实际重复装配可删除时才选资源接入，原业务关闭权威不变 | 仅删除被新适配完整替代的重复启动／资源协调 | 可选 P3：若只增加 Start／Stop 包装或第二套状态协调则暂缓；不阻塞平台裁剪 |
| 完整新平台仍需修改连接／成员／通知的固定分派、工具读转接和默认组合假设 | 复用同一 Catalog 与原业务 owner，将原生配置解码、查询／核验及展示归贡献 | 新平台必增的共享 provider 分支、专用请求／视图字段，以及“全部已知平台就是默认集合”的耦合；外层静态装配继续显式维护 | 新增 P6：带账号工具、通知到 Inbox、前端／资源／交付分批闭合，以受控第四平台从正常入口验收 |

实施记录沿上述差距给出“旧调用 → 新调用、传递值、保留 owner、删除旁路、受影响验证”；第 5／6 章负责具体接点，第 9 章负责次序和停止点，不在此另排一套阶段。允许实施期间不同平台进度不同，但最终三个平台全部闭合；未迁能力必须明确列出，不能保留隐式全集兜底或双写。

每个单元按第 9.7 节评估收益，尤其检查三点：新增同类平台是否只需增加自身实现及外层装配；排除一个 Provider 后真实入口是否仍回引其实现／资源；核心是否增加了独立 registry、权限缓存、持久状态或第二个关闭协调器。若接口开始暴露锁操作、任意字段读写或大批内部回调，应缩小操作族，而不是扩大全能 Host。该总览只指导改进，不新增预研阶段，也不要求为统一形式改写全部平台。

“可选实现／可裁剪交付”与“完整新平台可扩展”分别验收。P6 使上述新增同类平台的收益标准成为可执行出口；不要求任意未知功能永远不改合同。构造全新业务能力仍需独立设计，已存在能力的新增平台不应反复更改共享处理器。

## 5. 扩展目录与作者入口

下列是职责形状，按真实迁移创建，不全仓公开 API：

```text
boot/                            外部生成 main 可调用的启动入口
extension/                       纯注册描述、Extension、Compose 与必要插件集成
platform/                        外部平台／工具实际需要的公开合同和值类型
agent/                           按 DSH 真实调用提取的后端合同与必要值类型
builtin/
  platforms/gitlab/              已有能力适配、进程内包装与工厂
  platforms/lark/
  platforms/scion/
  agents/dsh/                    DSH 工厂与适配，仍是当前唯一后端
buildconfig/                     Gordis Build 的构建期薄适配
internal/
  app/                          已归位及后续按需归位的应用服务
  conversation/                 第一阶段完整目标中的 Room 领域；本切片不预建
  inputstream/                  现有 Repository 与 JSONL 算法
  persistence/                  现有文件设施与健康围栏
  agent/dsh/                    现有 ACP／进程组件，继续由本 module 的适配复用
  ...                           传输、Web 及其他领域职责
```

不新增公开 `storage/` 或 `builtin/storage/`。输入／身份值类型仅在外部平台扩展实际需要时公开，不为未来 Codex 或存储预迁全部类型，不建立公共 `common/types`。

可选工厂包已导出 `func Extension() extension.Extension`；外部本地工具使用公开 `platform.Tool` 声明。`extension.Compose` 与 `boot.Run` 已接入普通入口，`teamx extensions check` 提供零资源静态检查。工厂不读取凭据、不启动 Host、Actor、连接或子进程；Compose 检查标识、能力、schema 与冲突，启动阶段才获取资源。

当前公开 Composition 主要承载平台、工具和通知贡献，不是 Gordis 运行容器；部署组合及 SpaceRuntime 已有独立内部装配。身份／目录／执行实现不强塞进平台 Provider 描述，也不提前公开整套用户管理 API。P2r.1 只补真实指引消费者所需的资源贡献合同；领域代码不反向依赖 Gordis，纯 Compose 仍不获取资源，不另建插件市场或第二份全能 registry。

现有公开无账号 Tool／Source 样例不代表带账号平台的完整作者合同已成立。P6 由真实受控作者用例牵引，只公开该用例需要的声明、不可变值和窄绑定能力；完整内部 `Definition`、Room manager、Store、凭据 writer 及锁不整体公开。P6a／6b 的普通产品路径先接通，P6c 再用独立 module 核验必要的后端公开合同，并以显式静态装配接入其前端资源，不建设运行时前端加载器。

默认 `cmd/teamx` 显式组合现有标准能力，自定义生成 main 组合所选工厂。`boot` 和通用服务不隐式导入标准全集。外部生成 main 不能导入 TeamX 的 `internal/app`，因此公开启动入口和注册描述必须一起接入；具体实现仍可复用本 module 的内部组件。

P1a 已将通用目录／解析留在 `internal/app/platforms`，内置汇总移至 `builtin/platforms`；通用 `SourceBindings` 已删除。P1b 公开子包的 `Extension()`，完整描述和专用查询绑定封装于 `internal/app/builtinplatforms`，不向作者暴露通知、图片或动作内部类型。受管、单 Room／Store、离线投影与升级传递同一外层选择，普通入口仍显式选择完整组合；最小外部本地工具已通过公开入口发现与执行。Room 和实际产品仍包含具体 Provider 依赖，尚未完成产品裁剪。

当前默认能力还包含已开放的飞书本人／指定群图文发送及 GitLab 图文评论／讨论回复。P1a 的工厂迁移应保持现有联合 schema、可选图片能力与通知投影，不按早期纯文字装配恢复旧定义；静态能力声明、运行权限观察和实际动作实现仍是三层不同事实。

### 5.1 指引、Skill 与展示的贡献边界（1a／1b／1c 已完成）

平台自己的说明应包含原生操作知识；共享内核不固定枚举平台或解释其差异。目标按以下责任划分，不建立通用提示词引擎：

| 资源 | 归属与选择方式 |
| --- | --- |
| 共享 Agent guide、默认助理角色、usage | 保留身份、授权、输入消费、目标确认、幂等、unknown／恢复及能力发现的通用规则；能力介绍来自所选能力，不要求介绍固定品牌 |
| 平台接入、通知／工具设置说明、Skill 及主题 | 由对应实现贡献不可变本地资源；按任务组装公共约束与所选平台正文，保持一次读取取得完整所需流程 |
| tools list 工作流、专用 CLI help、错误后的修复指引 | 由能力贡献所需描述／只读生成操作；共享层只传入准确入口和必要公开上下文，不按品牌 switch 或替换另一平台示例 |
| 前端接入入口与能力概览 | 从同一有效能力选择取得名称、支持项与可用入口；复用现有卡片工厂与平台授权模块，不要求生成任意 OAuth UI |

首次只公开外部工具／通知实际需要的 Skill、主题及必要发现描述，复用同一 Composition／Catalog；具体合同、接入链和预计改动见第 5.2 节，以下候选类型用于实施评审，不表示接口已存在。公开作者不得导入 internal，也不通过任意服务器路径、全局注册表或凭据回调读取资源。校验贡献标识、主题和冲突，已声明但资源缺失时明确失败；读取零远端访问、无业务写入。仅提供 executable／Description 不算作者指引合同完成。

“已编译”“部署允许”“已连接／成员已绑定”“实际权限就绪”分别表达。未连接但部署支持的平台仍应提供接入指导；部署不允许的能力可解释不可用原因，不推荐启动登录或执行；未编入平台不作为可接入能力介绍。历史只读 codec 可报告其读取范围，不据此推荐接入／执行。工具 Skill 继续核验当前成员及精确入口，平台设置指引仍无需既有账号或工具绑定。

固定指令只保留短发现入口，不一次注入所有平台全文。按需读取继续支持已知任务直达、已读内容复用，不增加强制先读索引的调用；通用安全与恢复规则不因压缩或裁剪丢失。平台指引选择不赋予业务权限，也不把静态描述当作远端可用性证明。动态平台身份映射属于已验证事实，不是能力广告或授权；复用现有本地快照、完整替换／空映射、成功供给后记忆与失败重供语义，停用工具不能自动被解释为账号身份消失。平台显示名称可由贡献提供并保留 Provider 名回退，不为去除品牌枚举改写这些事实合同。

已有 platforms 任务 Skill 拆分和交互卡片职责整理直接复用。卡片工厂按 `(provider, operationType, kind)` 注册，平台模块拥有字段、授权、分页与业务摘要，共用协调器／时间线继续拥有观察、作用域与稳定 DOM；P2r.1 只补其与有效能力选择的连接，不再造另一套卡片注册表、视图 DTO、观察通道或表单引擎。详见[交互卡片实施记录](implementation/conversation-interaction-cards.zh.md)。

平台结果摘要属于已保存业务事实，与接入指引分开。保留原 `source_seq`、原操作／结果版本、human-only submit、冻结 `RoomSummary` 和事件 ID／digest／Seq；不因选择改变而改写历史摘要、删除平台事实或重新触发接续。裁剪后的历史展示可保留只读结果／不可操作提示，不得用其他平台卡片接管未知操作；必须核实的未完成操作仍按 P5b 缺能力保护处理。

P2r.1 先闭合有效内容选择；包内未选平台资源的物理排除由 P5b 单独证明。默认角色、共享指南和恢复指纹的变更沿现有 Session／模型快照规则处理，定向验证原生／SRT 与新建／恢复；不偷偷改写保存的自定义角色、已冻结模型快照或绕过恢复检查。旧角色中人写的平台文字按既有数据保留，不承诺从历史／自定义文本中删除所有品牌名。

### 5.2 P2r.1 具体设计与预计改动（1a／1b／1c 已完成）

本节保留设计责任和接点，1a／1b／1c 当前实现分别见[指引记录](implementation/architecture/platform-guidance.zh.md)、[能力摘要记录](implementation/architecture/platform-capabilities.zh.md)和[消息展示记录](implementation/architecture/platform-messages.zh.md)；最初源码定位复核到 `101fede` 加当时工作树，当前差异见第 9.0.3 节。P2r.1 的改变是“能力同时贡献自己的指引，公共入口按实际选择读取”；不迁移账号、订阅、动作或授权 owner，不引入 Gordis Host。类型名允许实施时作小幅命名调整，依赖方向、字段含义、消费者和行为出口应保持。

#### 5.2.1 贡献合同与唯一来源

新增公开叶子包 `guidance`，只依赖标准库，定义不可变指引值；不依赖 `platform`、Room、HTTP 或具体平台，避免公共作者类型与内部工具包循环引用。贡献形状如下：ToolText／Tool／Platform.Setup 已由 1a 实现，平台名称／摘要／Onboarding 已由 1b 接入实际消费者：

```go
// guidance/types.go - implemented public contribution values
package guidance

type ToolText struct {
    Skill      string            // complete default tool Skill; empty means absent
    Topics     map[string]string // e.g. managed-send; optional independent documents
    Workflow   string            // short tools-list workflow
    ActionHelp map[string]string // provider additions for resolve/execute; optional
}

type Tool struct {
    Default    ToolText
    Restricted *ToolText // alternative for the existing restricted execution mode
}

type Onboarding struct {
    Label   string // button label
    Request string // ordinary human request; never an API action or executable JS
}

type Platform struct {
    Label      string
    Summary    string            // short capability description, not a readiness claim
    Setup      map[string]string // connect/notifications/tools/selection/configuration
    Onboarding *Onboarding       // only when a supported onboarding path exists
}
```

`platform.Tool` 增加可选 `Guidance *guidance.Tool`，公开通知 `notification.Provider` 增加可选 `Guidance *guidance.Platform`。内部 `platforms.Tool`／`platforms.Definition` 增加对应字段，`extensions.Compose` 将公开声明转入同一 Catalog。一个贡献归属于它本身的工具名或 Provider，不另新增 `Extension.Guidance` 全局列表，不建另一份可变注册表。只有通知、只有工具的扩展可以只提供其需要的部分；没有设置／授权实现的来源不因此获得这些业务入口。

每个平台在自己的实现侧声明静态正文、主题、工作流和展示元数据。`Default` 适用于通常执行；只有受限执行下说明确有差异时提供完整 `Restricted` 替代值，不逐字段拼接权限说明。未提供替代值表示原说明也适用于该工具所有已允许的执行方式；是否允许执行仍由原能力／部署策略决定。GitLab 当前 `sharedGitLabSkill` 必须迁成其受限说明，不能让受限执行收到仓库操作指引；飞书／Scion 保留各自真实支持范围。

正文只支持固定字面占位符 `{{ENTRY}}`，由宿主在解析准确工具入口后替换；正文里的 CLI 前缀保持既有 `"$TEAMX_CLI"`。不引入脚本、通用模板引擎、任意文件路径或访问账号的渲染回调。迁移原正文中的示例时显式改用占位符，不再靠全局替换 `tools run gitlab`／`--tool lark` 等原生命令片段猜测上下文。

平台资源迁入 `internal/app/builtinplatforms/{gitlab,lark,scion}/guidance.go` 及各自 `guidance/*.md`，由平台包 embed；公共 `internal/platform/tool/skills/` 最终只保留无平台知识的 usage、设置边界和共享任务／恢复说明。移动正文不代表对应资源已经能从二进制物理排除，后者仍由 P5b 验证。

#### 5.2.2 Compose、Catalog 和有效选择

Catalog 新增只读查询，如 `ToolGuidance(toolName)`、`PlatformGuidance(provider)`；返回快照，复制 map／可选值，调用者不能修改注册内容。 组装与渲染放在应用侧 `internal/app/platforms/guidance.go`：输入已选 Catalog、宿主有效选择快照和目标任务／入口，输出 Markdown 或公开摘要。`internal/platform/tool/skills.go` 只提供公共本地正文／纯替换辅助，不反向导入应用 Catalog 或 Room；公开 `guidance` 仅定义值。原 `Definition.Skill` 若仍为客户端兼容保留，只作为由新贡献推导的发现标识；真正正文和主题只查 Catalog，不再回退到 `skills.go` 的全局全集 embed。

Compose 同时校验：工具／Provider 归属和现有能力一致，已声明的 Skill／主题不为空，正文中的占位符合法，设置／接入声明与实际已提供能力匹配。工具主题由作者声明，键只作合法标识校验，不复用 `platforms skill` 的固定 topic 枚举；Setup 键限定为本合同支持的设置任务，ActionHelp 键限定为已有动作帮助入口。新增工具主题无需修改核心枚举，读取未声明主题明确拒绝。

重复工具／Provider 沿原冲突规则拒绝。候选 `Topics` 使用 map，只能表示最终唯一键集合；Compose 无法发现构造前已被覆盖的值。多份正文需要合并时，合并入口必须在写入 map 前检查重复并报错，不使用后者覆盖前者；单份 map 不宣称具备追溯重复声明的能力。使用本地 embed 字符串，资源缺失应在构建或装配时失败，不能到 Agent 读取时返回半份指导。各现有读取入口的输出上限保持；组合后超限明确报错，不静默截断流程。

宿主在现有 Space／服务装配中从 Catalog 和既有部署能力策略派生一份只读 `platformGuidanceView`，不持久化、不访问远端、不扫描凭据。它含平台公开名称／摘要、是否可接入及不可用原因、现有设置任务支持项、接入建议和允许展示的工具说明模式。已编译目录与有效部署视图分别保留，复用 `serviceConfig`／SpaceRuntime 的传递链，不能从已连接账号反推出可接入平台清单。

Catalog 描述可以随装配保存；部署允许状态在请求／turn 时从原 owner 作本地快照投影，不能再缓存一份自行失效的 enabled／权限状态。服务／后端可持有一个返回该只读快照的窄函数，约束同现有平台身份快照：只查本地状态、遵循原锁、不等 Actor／网络、不传出 manager。视图是静态声明与这些状态的投影，不是新的能力／权限 owner：账号、成员绑定、实时权限、CLI 安装与账号核验仍走原服务。被排除平台的资源直接请求应明确找不到；部署不允许的操作只给简短原因，不返回可继续授权／执行的流程；部署支持但没有账号仍可读接入说明。原设置指引不要求工具绑定的规则保持。帮助和资源读取不为检查就绪而启动 CLI 或读 token。

#### 5.2.3 后端消费链与 CLI 兼容

```text
builtin factory / public external declaration
    -> extension.Compose -> platforms.Catalog (including guidance)
    -> existing deployment and Space assembly -> platformGuidanceView
       -> platforms skill / skill usage / tool Skill and workflow / CLI help
       -> Session capability context / existing human UI responses
```

| 消费入口 | 具体变化 |
| --- | --- |
| `platforms skill [--topic notifications\|tools\|selection]` | 命令与参数保持。读取公共边界／本任务正文／共享恢复约束，再按稳定的 Catalog 顺序拼接有效平台的同任务正文。无 topic 时组装完整现有任务与所选平台 connect／configuration 等正文；共享段只出现一次，不先输出索引要求二次读取 |
| `tools skill ENTRY [--topic TOPIC]` | 先保留原成员／精确账号入口核验，再从该工具贡献选择 Default／Restricted 和正文／主题，替换 `{{ENTRY}}`。移除 GitLab topic 特判及 HTTP 中独立的 sharedGitLabSkill 快捷返回；不把没有主题降级成其他平台 Skill |
| `tools list` 的 Agent view | Skill 命令、`skill_topics` 主题列表和 Workflow 来自选中工具的声明与准确入口。只有默认 Skill 非空才推荐不带 topic 的读取，只有主题时推荐准确主题。现有账号、授权、权限观察和动作 schema 投影原样保留，P2r.1 不顺带迁这些业务规则 |
| 根 `actions` help／精确工具 action help | 通用语法、身份、幂等与 unknown 规则只保留一份；平台 locator、图文限制和示例由 `ActionHelp` 贡献。根帮助仅聚合所选平台，精确入口只取所属工具，不再先生成 GitLab 示例再剪切／替换成飞书示例 |
| `skill usage` | 读取公共 usage，再加入有效平台的简短 Summary 与正确前置，去除固定品牌列表和“Scion 无采集器”等漂移；无平台选择时仍能解释聊天、文件、日历和运行控制 |
| 平台设置帮助与错误修复提示 | 公共 `platform_cli_help.go` 只保留任务入口及共有命令合同；品牌特有例子／修复步骤移动到所属正文。原错误分类、reason／next_action 和 DTO 校验不变；P2r.1 迁说明，不改变错误所代表的授权与结果语义 |

为保持已知任务直达，topics 是声明中的可发现资源，不要求执行一次 `tools list` 后才能再次读取已知准确入口。原 CLI／HTTP 路由、成员身份、Markdown 返回和原操作恢复协议保持，只增补发现元数据字段；不新增独立 guidance HTTP 服务。离线 `--help` 仅使用入口已传入的静态 Catalog，不为帮助加载账号／服务配置；绑定上下文中的有效部署限制由原服务返回，不能用静态帮助声称当前已就绪。孤立测试若需要完整内置指引，应显式选入完整工厂，不通过隐藏默认全集补齐生产缺失项。

#### 5.2.4 固定提示词、动态事实与恢复

`prompts/agent-guide.md`、`prompts/assistant.md` 改成平台无关规则与发现入口，删除强制介绍某品牌和其专用操作说明；DSH 专用协作指南不改成平台目录。默认助理仍能直接解释一般能力，在涉及集成时按本空间公开摘要介绍，具体操作按需读对应 Skill，不把所有平台正文注入 Session。

通过现有 `serviceConfig -> service.memberBackend -> dshBackend` 传递只读能力视图，在原 turn 上下文中供给短的“当前支持的集成／不可用限制”事实；有实际平台需求才读长正文。该段不含 token、账号私有信息或授予业务写入权限。复用原供给／失败重供与 Session 新建／恢复语义，不能以正文已生成作为模型已接收证明，不新增消费游标或持久配置表。

Agent 只投影平台名称／Provider、能力摘要、接入路径是否可用及部署限制原因，不序列化 UI 的任务清单、按钮文案和建议请求；这些展示字段变化不触发模型重供。能力／账号／权限的区别由共享固定指南说明一次，动态段只带完整替换标记和当前事实；usage 保留同源短列表供独立读取，不再重复 turn 指令。完整工具 Skill 与发送主题共用精简后的完整发送流程，已读任一份即可复用，不为压缩正文增加索引或强制二次读取。

`platform_identity_context.go` 的已验证人类账号映射与能力摘要分开，继续保留停用工具后仍可能存在的身份事实；显示名从声明获取，没有声明的历史账号回退 Provider 名。新建默认角色使用新指南，保存的自定义角色和冻结模型快照不静默改写。旧角色／旧 Session 可保留原平台文字，当前能力事实必须准确；需要采用新固定指南时走现有兼容检查和受控轮换，不为“去品牌”绕过指纹或重建历史。

固定指令、动态能力事实和执行环境身份分别验证，具体复用第 7.1 节：固定指令变化沿原快照／兼容与受控轮换合同处理；动态事实沿原 turn 供给及失败重供，不改冻结身份；受管 SRT 宿主库变化只有通过现有兼容检查才可继续原 Session，不因完整摘要变化一律轮换，也不因本次指南调整恢复已退场的旧身份自动适配。

#### 5.2.5 前端接点

以下定义元数据与接入链，平台消息渲染、类型归属及设置接缝的完整分工见第 5.3 节；范围不止首页按钮和交互卡片。

在现有 `/v1/ui` 响应增加只读 `platform_guidance` 摘要字段，取自同一服务／Space 的有效视图；每项字段为 `provider`、`label`、`summary`、`allowed`、`reason` 和可选 `onboarding:{label,request}`。列表只含已编入的平台，`allowed` 仅指部署是否允许接入，不含账号／成员就绪承诺；不下发 Skill 全文、凭据、任意 HTML 或 JS。Agent 的 `/v1/platforms/list` 同样增补 `providers` 摘要，旧 Platforms 和专用兼容字段仍保留；两条路径调用同一投影，不各自维护名单。已有 manager 锁内的调用使用有界本地快照，不能重入同一锁。单 Room 和受管 Room 共用该投影；`/v1/rooms`、Space 目录的既有身份／授权能力继续保留，不把新字段当作准入证据。控制面需要相同摘要时复用同一投影函数，不复制平台名单。

`application.mjs` 把响应保存到当前空间／Room 作用域，`conversation.mjs` 按摘要渲染首页接入按钮和介绍，替换固定 `onboard-lark`／`onboard-gitlab`。 随现有 settings／platforms 观察更新摘要，继续使用同一 SSE／观察调度，迟到旧作用域响应不覆盖当前空间。点击仍沿原普通人类消息／草稿生命周期发送声明的请求，保留非空草稿保护；声明没有 Onboarding 时不捏造按钮或连接操作。

已有卡片工厂接口、授权模块和协调器继续使用。`application.mjs` 可以静态导入候选工厂，但在服务摘要加载后才按已编入 Provider 调用并注册；摘要未知时不回退到三平台全集。部署不允许的平台可以保留原历史卡片的只读呈现，禁止新授权／提交；原人类取消按已有服务端规则处理，不把 `allowed=false` 当成删除历史或强制取消业务的命令。切换作用域沿原 reset／dispose／reconcile 清理旧编辑器，未知平台／kind 仍只读提示，不能把历史操作交给别的平台工厂。现有设置组件和 API 中的服务端禁用门槛不删除；本项不重做所有设置表单。JS import 和 embed 的物理排除留 P5b。

#### 5.2.6 预计修改的位置与实施顺序

以下是预计入口清单，新增文件均为设计，不要求照列表创建空文件；实施时随实际调用合并，长期名称不带 P2r 阶段编号。

| 位置 | 预计改动 |
| --- | --- |
| 新 `guidance/types.go`；`platform/tool.go`、`platform/notification/notification.go` | 公开最小值合同，外部工具／来源能够贡献本地 Skill、主题和平台说明 |
| `internal/app/extensions/compose.go`；`internal/app/platforms/{catalog,guidance}.go` 及对应测试 | 传递贡献、静态校验、不可变查询及应用侧组合／渲染，不建平行 registry 或反向导入 |
| `internal/app/builtinplatforms/{gitlab,lark,scion}/definition.go`；新增各自 `guidance.go`／Markdown | 迁平台正文、主题、专用帮助、Workflow、受限说明和展示元数据，工厂只声明不启动 |
| `internal/platform/tool/skills.go`、`skills/platforms/*.md`、`skills/usage/SKILL.md` | 去除全集资源读取／平台特判，留下公共正文和复用的组合规则；原平台正文移交实现侧 |
| `internal/room/tool_entries.go`、`tools_http.go`、`tools_agent_view.go` | 读取所选贡献、准确入口替换、主题／Workflow 投影，移除重复 GitLab 读取分支 |
| `internal/room/platform_connect.go`、`usage_skill.go`、`cli_help.go`、`platform_cli_help.go` | 将现有资源与帮助入口接到同一 Catalog／有效视图，保留原命令、权限和操作协议 |
| `internal/room/host_tools.go` 及当前部署能力适配 | 只将其中 sharedGitLabSkill 等平台说明交还平台贡献；原限制／策略继续由现有 owner 决定，不借指引迁移重新设计隔离 |
| `internal/room/service_config.go`、`runtime_assembly.go`、`service.go`、`dsh_lifecycle.go`／`dsh_host.go`、`agent_roles.go`、`platform_identity_context.go` | 传递只读视图，连接短能力事实和名称投影；按需更新实际调用点，不挪动模型／身份／输入 owner |
| `internal/room/prompts/agent-guide.md`、`prompts/assistant.md` | 通用化固定指南，保留授权／恢复／发布等共有约束 |
| `internal/room/ui_http.go`；`internal/web/assets/{application,platform-contributions}.mjs`、`index.html`、`features/{conversation,inbox,platform-interactions}.mjs`、`markdown.mjs`、`avatars.mjs` | 1b 已提供摘要及卡片选择；1c 扩展现有贡献入口，迁出平台消息／Markdown／头像知识；其他设置业务和资源裁剪按第 5.3 节分期 |
| `testdata/external-tool`；`docs/extensions.zh.md`；现有 guidance／Skill／卡片测试 | 外部作者贡献及实际读取样例，明确主题缺失／未选／受限语义，更新为行为与选择验证 |

第 5.2／5.3 节描述 P2r.1 的总体设计，实际按第 9.1.1 节的 P2r.1a 指引读取、P2r.1b Agent／接入、P2r.1c 消息展示分别交付。每单元都包含其合同、生产接入、必要兼容和验证，不能先只交合同／资源目录，再把所有行为留到最后。只有三个单元均通过才声明 P2r.1。复用 K1／K2／K3 有效证据；不顺带实现 P2r.2 的全部运行依赖隔离、P5 的产品配方构建或资源物理裁剪。

### 5.3 平台前端贡献与 provider／type 归属（1b 装配与 1c 消息展示已接入）

前端解耦属于平台插件化范围。1b 已接通接入摘要及连接／选择卡片装配，1c 已处理聊天与 Inbox 中的平台消息，接口、迁移与验证见[消息展示记录](implementation/architecture/platform-messages.zh.md)。2026-12-01 对照 `e7953bc`，现有 `platform-contributions.mjs` 与 `application.mjs` 直接复用；早期接点及第 9.0.3 节保留为历史输入。1c 的目标是减少公共渲染器中的平台知识，同时保持信息、调用路径和维护入口清晰；不以文件拆得更多作为完成标准。

#### 5.3.1 类型按协议 owner 划分

| 字段／类型 | 归属与处理 |
| --- | --- |
| `provider`，如 gitlab／lark／scion | 稳定的实现标识，用于匹配所选贡献；核心可以校验／传递它，通用 UI 不维护只能有三个值的封闭枚举，也不把未知值默认解释成 GitLab 或飞书 |
| `channel`，如 events／todos／messages／workitems | 由来源声明及平台展示解释其名称和内容，公共层只做通用身份、路由与选择校验 |
| 平台交互 `kind`、原生对象／payload 的 `type` | 对应平台拥有含义、字段及适用渲染器；交互仍用既有 `(provider, operationType, kind)` 键，不能只按 kind 分派 |
| `operationType=connect/selection` | 已有公共操作合同，核心拥有身份／版本／终态／提交和取消规则；P2r.1 不扩展为任意工作流或新协议 |
| `message.type=event`、`author.kind=human/agent/integration`、Seq、Room／Membership、已读／消费状态 | 属于公共会话／输入协议，继续由核心定义和渲染，不因展示插件化搬给平台，也不改持久格式 |
| 动作 operation、标准化内容／参与者／上下文字段 | 公共合同和平台原生字段分别遵循原 owner，展示通过能力／平台适配，不以字段都叫 type 就合并枚举或强制新增平台改公共类型 |

已有空 provider 的旧选择记录仍仅在明确的兼容读取边界解释为飞书，保留对应测试，不把这条规则扩散为“未知平台等于飞书”。新增 Provider 主要增加实现和装配项，不要求修改通用 provider 列表；新增平台并不自动注册任意后端操作或授权能力。

#### 5.3.2 一处前端贡献装配，多处消费

扩展现有 `internal/web/assets/platform-contributions.mjs`，由 `application.mjs` 统一注入消息展示能力；现有 `createSelectedPlatformCards` 及其卡片／授权生命周期保持。每个平台只按需要组织本地实现，不强制新增 `features/platforms/` 目录，也不要求每个字段单独一个文件。1c 首版只增加实际消息消费者需要的普通函数，例如：

```js
// Proposed message hooks only; existing card factories stay in place.
const messages = { presentNotification, markdownOptions, avatarLabel };
```

函数名和输入／输出在开工时按真实调用确定，允许合并作用相近的小接口。标题／上下文、正文及头像适配应同步、只读，不访问网络、不读 Skill、不探测权限，也不修改原消息或派生独立缓存；图片下载仍沿原附件代理。只为 1c 新建平台 registry、订阅／权限状态或单独的观察调度均不在范围内。

`application.mjs` 按第 5.2.5 节已有作用域摘要装配同一组消息贡献，供 conversation、Inbox、Markdown 和头像消费。公共消费者不反向静态导入平台全集；平台可复用公共控件与安全渲染辅助。重复 Provider 明确失败，已有卡片键表及协调器直接复用。平台名称和支持范围取现有公开元数据，频道／原生字段由所属模块解释，不为 1c 重写设置模块或预建未使用的 settings 钩子。

平台消息适配只解释已保存内容和公开来源证据，输出标题／发送者／上下文等展示值、正文处理选项及受限附件引用。通用层保留消息容器、时间线、作者角色、时间、Seq、阅读位置、公共消费状态、Markdown 转义和安全链接／图片 DOM。原生图片引用解析、上传 URL 识别、原生 mention 与正文规整移到平台适配，不能只把 `larkImages` 等开关改个名字而继续在通用 Markdown 内判断 Provider。

这里的“统一”限定为业务事实的来源和平台规则的归属：后端沿现有职责提供准确身份、来源／目标、内容完整性及权限／消费等事实；前端所选平台模块保留必要的内容语法适配，公共渲染器负责排版、安全 DOM、时间显示和图片预览。展示适配只呈现后端已确定的事实，不重新推断身份、权限或办理状态，也不以显示结果替代 Agent 正式输入。不要求前端 JS 和后端 Go 共用格式化函数，或把全部渲染搬到后端。

聊天和 Inbox 可以有不同排版，但已有发送者、来源／目标、时间、回复关系、截断或未读取材料等信息不能因展示精简丢失或互相矛盾；已有详情／原操作入口保持可达，不补造缺失事实。Markdown 扩展以必要的结构化字段、受限解析钩子或 token 接入，通用层负责最终安全渲染；不开放任意 HTML 返回口，也不为迁移引入通用插件模板引擎。

现有少量文案解析可继续承担受限展示或历史兼容，不自动列为后续迁移任务。发现重复实现或实际信息不一致时，优先在相关调用族中复用已有后端能力，并以减少总复杂度为取舍依据；不为删除前端正则单独新增正文片段协议或完整富文本结构。此约束不新增实施阶段，也不扩大已完成单元及 P2r.2 的范围。

Go 的 `guidance` 值只携带说明和公开元数据，不承载 JS 函数或所有前端业务类型。前端贡献来自构建时选入的可信本地模块，服务不会下发可执行 JS／任意 HTML；平台渲染不得绕过原同源附件代理、来源／账号授权、转义和链接限制。后续外部前端模块如何随产品配方交付由 P5 的资源合同承接，不因公开通知 Provider 能贡献 Skill 就宣称任意第三方卡片已经可安装。

设置业务按第 5.3.3 节随 P2r.2 的完整操作处理，平台保持原生字段、校验与流程差异。1c 复用原单一 SSE／调度和 Space／Room 作用域，取消、敏感输入释放、晚到响应和原操作回执合同保持；不迁设置表单或新增通用表单 schema。

#### 5.3.3 当前平台知识的位置与阶段边界

| 当前入口 | 具体耦合 | 处理单元 |
| --- | --- | --- |
| `features/conversation.mjs` | GitLab events／todos 的作者标题和平台消息渲染选项；接入按钮已由 1b 接通摘要 | 1c 从消息贡献获取标题和正文选项；保留已完成接入选择与公共时间线 |
| `features/inbox.mjs` | 飞书／GitLab 的来源标题、发送者／群上下文排列 | P2r.1 平台消息适配提供展示数据，公共 Inbox 保留 Seq／消费及分页 |
| `markdown.mjs` | `notificationOptions`、GitLab 上传链接、飞书 image_key／原生 mention | P2r.1 迁出原生解析，公共 Markdown 继续控制转义、链接、图片和预览；代理授权后端不在此改写 |
| `avatars.mjs` 及平台样式 | 固定品牌缩写／标识和专用图标／样式 | P2r.1 由平台提供展示值，公共层保留稳定颜色、尺寸与通用回退；专用资源物理排除留 P5b |
| `platform-contributions.mjs`、`features/interaction-cards/*`、`interaction-view.mjs` | 1b 已有卡片选择、原工厂及旧记录兼容边界 | 1c 在现有贡献入口增加消息能力，保留原键表及生命周期，不重做卡片装配 |
| `features/connections.mjs`、`notifications.mjs`、`members.mjs`、`onboarding.mjs` | 平台字段、默认范围、能力选择、修改与结果分派 | P2r.1 先选择／展示贡献；涉及实际查询、配置和权限的完整操作随 P2r.2 迁移，不能为展示抽象复制 owner |
| `features/workspace.mjs`；`application.mjs` 中平台授权／通知观察列表 | 仓库／来源类型和平台观察分派 | P2r.2 随受影响的绑定／配置操作接入窄适配，复用原观察调度，不在 P2r.1 重写全部 Workspace |
| `application.mjs`、`internal/web/embed.go`、HTML／CSS／模块引用清单 | 静态导入或 embed 仍会带入未选平台 | P2r.1 新增模块须能正常服务；P5b 再按产品配方生成／选择前端入口与实际资源清单，并核对传递 import、样式和图标 |

P2r.1 覆盖消息与只读展示及有效注册，不要求一次重写全部设置／仓库业务；P2r.2 关闭飞书／GitLab／Scion 三个平台的剩余完整操作依赖；P5b 证明代码和资源物理排除。声明某个 Provider 前端已完整可选择时，必须把上表中该 Provider 仍可达的剩余接点一并结案，不能仅以交互卡片已分文件宣称完成。

#### 5.3.4 未知与历史内容的降级、验收

缺少平台展示模块时，保留通用容器和可读的保存正文、来源 ID、时间、已保存摘要；字段缺失明确显示未知，不补造头像身份或把卡片交给其他平台。格式化所需历史 codec 缺失仍遵循原启动拒绝，不以通用 UI 回退绕过存储保护。无法验证的图片／原生链接不加载；不因缺少展示模块修改正文、删除历史、推进已读／消费或触发操作。

部署不允许与未编入模块分别表达：前者可保留已编入模块的只读历史呈现，禁止新授权／提交；后者保留通用只读提示，未完成业务按缺能力保护。原合法取消仍由服务端决定。平台未知时保留完整 Provider／channel／type 证据，不能把状态猜成成功、取消或空消息。

消息展示能力与可执行能力分别使用同一选择事实：已选入 Catalog、具备本地展示适配的平台，即使 `allowed=false` 仍可解释原历史内容；新授权／提交沿原策略拒绝。不能直接复制卡片工厂按 allowed 过滤的方式隐藏历史消息展示。未选平台即使静态 JS 仍在资源全集中，也只走通用回退；不为显示历史自动启用平台或查询账号。

复用现有消息／Markdown／卡片测试，补以下行为：所选平台在聊天和 Inbox 的同一内容一致；不选飞书时无飞书可执行入口且历史正文可读；一个测试用新 Provider 不修改通用模块即可参与展示；同名 kind 跨 Provider 不串卡片；未知 Provider／kind／type 有准确回退；图片／mention／外链和作用域保护不退化。组件与受影响浏览器样本足够时不重跑整套平台验收；P5b 另查产物内容，不以 DOM 隐藏代替资源裁剪证据。

#### 5.3.5 1c 内部的增量交付与停止点

| 完整行为单元 | 同次交付与验证 | 独立停止点 |
| --- | --- | --- |
| 标题、上下文和头像 | 同一贡献接通聊天与 Inbox，保留原作者／来源事实、公共容器和未知回退 | 原生正文仍可使用原适配，只声明本展示行为完成；现有工具／读取流程和设置保持原样 |
| 原生正文解析 | 按平台及图片／mention 等完整行为逐项迁移，同时覆盖两个展示入口、代码块／链接上下文、代理与转义反例 | 每项保持默认完整产品可用，不累计到最后补安全测试，不声称其他平台解析已迁完 |
| 扩展性与剩余耦合核对 | 测试 Provider 无需修改通用渲染器；核对剩余平台分支、作用域切换、历史重绘与所选贡献集合 | 上述相关行为均结案才声明整个 1c 完成；物理资源排除仍留 P5b |

每项包含最小合同、真实消费及必要验证，不能先堆一组未使用接口。维护者应能从 `platform-contributions.mjs` 追到所属平台实现与测试；若接口／调用层数增加却没有减少公共平台分支，应合并函数或缩小单元。长期代码名称按行为命名，不增加 1c 阶段专用运行层。

#### 5.3.6 信息完整性与 Agent 输入约束

1c 原则上只调整前端呈现，固定指南、动态能力／身份供给、Skill 读取、正式输入读取和后端材料准备保持原合同。以现有 `dsh_host.go`、`dsh_materials.go` 及正式读取链核对输入来源；生产 Inbox 内容仍须经过正式读取，不为 UI 一致性将其提前塞入 turn。显示用精简文本不得回写保存正文或替代模型输入，前端也不根据显示结果宣布材料已读／任务完成。

验收使用同一业务来源的已保存样本，对照聊天／Inbox 展示与原正式读取／材料事实，保留各自的 Seq 和定位范围；核对身份、目标、正文及截断／未覆盖信息，允许排版和表达粒度不同。后端路径未改时复用其现有验证，前端补受影响组件与代表浏览器样本；不为检查展示建立第二套 Agent 上下文组装器。

纯前端 1c 不新增真实模型验收门槛。1a／1b 的任务指引选择、账号保持和能力／权限区分等真实模型判断证据单独记录，不由浏览器或离线 ACP 结果代替，也不作为无关 1c 展示单元的统一前置。若某项必须改变提示词、正式读取或材料输入，先另列具体范围和验证依据，再判断其阶段归属，不能计为纯展示迁移通过。

## 6. 平台可选装配与保存内容

第一阶段 R3b 静态描述继续作为唯一来源。本阶段把 Provider 专用工厂、来源／工具和必要应用适配隔离为可选包，公共合同不自行枚举全部内置 Provider。

工厂分别声明连接、来源、codec、工具、引用／动作和配置／展示入口，不要求每个 Provider 实现全部能力。注册不提供账号访问权；真实调用继续核验 PlatformID、成员绑定、授权、凭据代际与精确目标。

配置、诊断、展示也须有可发现入口，不能只抽采集器，却要求新增平台时修改多个通用 handler。优先复用既有 schema、操作和视图适配，不在本阶段建立能自动呈现任意 OAuth 的 UI 系统。后端与专用前端的支持范围分别报告。

P1b 已用最小外部本地工具验证公开装配与执行，见[实施与证据](implementation/architecture/extension-assembly.zh.md)；P2n／P2t 已接通已有飞书通知／工具的完整运行适配，见各自实施记录；P2r 复用这些成果，并处理飞书、GitLab、Scion 各自剩余的全部应用依赖。外部通知作者合同在 P2n 按实际需要验证，不用内部来源绑定测试代替外部可实现性检查。测试扩展不需要真实账号和远端业务写入。Gmail 等产品任务后续再验收账号、订阅、可靠投递、History 与展示。

停止采集、撤回工具和移除历史 codec 分开处理。当前 Repository 遇到已有分区缺少 codec 会拒绝打开，本阶段保留该保护并提供明确的启动前依赖检查，不能跳过分区、删除正文或重置消费。

确需分别裁剪时，把纯本地 codec／历史投影放在独立工厂，可保留历史读取而不选择采集／工具；若同包仍引用全部实现，就不能宣称依赖已裁掉。保存正文读取继续不依赖远端在线，不增加运行中卸载 codec 或未知来源预览的新协议。

### 6.1 P2r.2 的适配机制与依赖方向（2a–2e 已完成）

本节补齐 2a–2d 的实施设计，最初对照基线为 `a362caf` 加当时工作树，后续复核见第 9.0.3、9.0.4 节。整体依赖、运行交互与职责边界以第 4.2、4.3 节为准；第 9.1.1 节定义分组与出口，第 6.4 节进一步限定操作单。现有类型名不代表以下新增能力已经存在。平台模块化最终必须改变调用与依赖方向，不能只把 Room 中的方法搬到另一个同包文件。

```text
selected builtin factory
    -> Catalog: pure capability declaration and typed family binders
    -> existing per-Space assembly binds narrow core contracts
       -> provider application adapter / native implementation
       -> original core commands and repositories commit results
```

仅按实际消费者为现有 `platforms.Definition` 补所缺绑定。合同优先放在已有 `platformtools`、notification、platform 或实际消费者附近；确有跨包循环或多处相同消费时才提取最小共同合同，不预设一个统一 `platformops` 层。共同合同不导入 Room 或具体 Provider，具体 `app/builtinplatforms/{provider}` 保留各平台流程与原生类型。已有 `platformtools.Host`、`Source.Bind`、输入 codec 和 ReferenceCapabilities 直接复用，不为每种查询／动作各造 Host。合同先内部使用，外部作者有实际需要才公开最小部分，不预建完整账号管理 API。

| 能力族 | 应用声明／装配的具体落点 | 宿主交给平台的内容 | 仍由核心完成的事 |
| --- | --- | --- | --- |
| 连接／账号／授权 | 在现有 Connection 的纯配置描述外增加按需运行绑定；将选择处理器、账号核验与连接操作适配接到同一所选声明 | 固定主体／Space／Room／成员／操作身份、本地账号快照、原访问 lease，以及少量有版本约束的结果提交／资源登记操作 | 原操作接纳、source_seq 依据、版本栅栏、唯一连接／凭据 writer、授权撤销、业务关闭协调 |
| 通知配置与运行 | 复用 Source.Bind；仅补目前仍在 Room 的配置／恢复／能力查询适配，不新增第二个通知 Manager | 固定账号／配置观察、目标及版本、原共享客户端／执行绑定；平台返回经校验的配置候选或 query scope | 成员／目标准入、原配置提交、查询版本核对、pending 保存、正式收件及收到后确认 |
| 工具／引用／动作 | 复用 Tool.Bind／platformtools；补当前固定 referenceExecutor／resolver／binding evidence 适配的声明与绑定 | 已准入的 Call、准确入口／账号、目标和当前权限证据、短期访问与图片 lease、最终 dispatch 检查 | Calls 登记和输出结清、绑定／授权变更、原图发布和 pin、动作账本／幂等／unknown／晚到结果 |
| 保存内容与离线能力 | 复用 InputCapability／Source.Decode／Project／ReferenceCapabilities；原生解释由所选 codec／适配提供 | 已保存且有界的字节、版本、来源及身份，必要纯本地查询 | 原 Repository、writer／目录锁、存储健康围栏、正式消费与升级提交／中断恢复 |

Bind 只连接依赖、不执行网络或启动进程。调用远端或等待原生资源时离开核心锁，返回后经原 owner 重查身份／版本再提交。传入精确 DTO／命令合同，不传 manager、Store、全能 Host 或任意字段修改回调。暂态凭据只在原访问 lease／受管调用内交给需要它的实现，不能新增凭据缓存、私有刷新器或另一份权限结论。

平台专用非持久进程／auth session 只有其具体类型阻碍包边界时才随原实现归位，不为了插件化主动重做生命周期；核心保留原取消／等待和关闭协调，保持同一 Space 及原超时重试语义，不新增镜像表。涉及原生资源的归位必须覆盖原获取、使用、取消和结清；共享 token flight 继续由原 owner 管理，不能因平台解耦顺带改造其他平台凭据机制。

**原生 Go 类型与持久格式分别判断。** `lark.Chat`、`gitlab.Project` 等若从公共结构回引实现，按实际消费者收敛为必要中立头部与平台拥有的内容，原生校验继续用原实现。旧 JSON 自然可用时保持；若必须靠复杂自定义编码或永久双格式才能维持，则按第 6.5 节显式转换后只接受新基线，不要求永远保持原扁平字段。版本、未知字段、null／省略和证据关系须有准确的转换或读取规则，不用 RawMessage 绕过校验，不发明统一平台配置大 map。

旧空 provider 等历史含义仅在明确的旧读取边界或迁移工具内解释；转换后可直接要求显式 provider，正常运行不长期隐式推断。每条链列旧样本、目标格式和可删除分支，验证业务证据及中断恢复后再退场兼容。缺实现／未迁数据明确拒绝，不回退其他平台或初始化空记录；只改 Go 类型而磁盘表达已适用时不迁移。

### 6.2 P2r.2a–2d 的分项设计与修改入口

#### 6.2.1 P2r.2a：三平台连接与授权

**范围**：飞书、GitLab、Scion 的账号发现／核验、连接复用、选择及各自已有的授权／补权／刷新／撤销全部纳入 2a。每个平台按完整调用族分别实施；平台流程不同，不意味着可以从本阶段省略。2a.1／2a.2／2a.3 的具体分工见第 6.4.2 节。

| 平台 | 必须接入所选声明的实际能力 | 保留的原机制 |
| --- | --- | --- |
| 飞书 | profile 发现／核验、权限观察、连接复用、会话选择、setup／登录／补权／退出 | 原客户端、账号队列、Keychain／Space 私有 CLI 存储、auth session、同账号订阅恢复 |
| GitLab | 应用与账号发现、已有 grant／准确身份检查、连接复用、项目选择、自建／导入应用、OAuth／PKCE、刷新及撤销的原生调用 | 个人／托管应用 Source、User／Space grant writer、应用版本、token flight／lease 和候选清理；不改成 CLIProfile 登录 |
| Scion | profile／账号发现与核验、程序／私有凭据准备、连接复用、仓库选择、原生登录与退出 | wrapper／native scn 差异、凭据文件、原进程取消／等待、通知和 Workspace 的恢复关联 |

**预计入口**：公共 `platform.go`、`platform_member_accounts.go`、`platform_selection*.go`、`platform_connect*.go`；飞书 `platform_lark_auth.go`／`platform_lark_authorization.go`／`platform_lark_setup.go`；GitLab `platform_gitlab_applications.go`／`platform_gitlab_auth.go`／`platform_oauth.go`、应用导入／服务应用管理与其 CLI；Scion `platform_assembly.go`／`platform_program.go`／`platform_scion_auth.go`／仓库查询。设置、CLI、HTTP、卡片和后台恢复接同一平台实现，复用 K3 的现有版本重查／回执。

**接缝**：核心接纳操作并固定 User／Space／Room／成员、账号、source_seq 和版本；所选适配解释原生字段并完成远端／原生查询，返回已校验候选／证据。原 owner 负责连接／grant／凭据提交与更新发布。GitLab flight／lease 的共用等待与凭据 writer 可留核心，但其类型合同不能反向导入 GitLab 原生实现；交换、刷新、撤销和原生错误解释通过 GitLab 所选能力调用，不能再靠 Room 的固定原生调用兜底。

**必须证明**：三平台分别覆盖准确账号、版本改变、复用、重复提交、并发胜出、取消、晚到效果和重启恢复；GitLab 另核对应用轮换、共享账号跨 Space 隔离及撤销 unknown，Scion 核对退出前等待及凭据保留，飞书核对共享 profile 权限观察及通知恢复。原生 DTO 随本操作归平台，旧 JSON 自然可用则保持，必要转换按第 6.5 节执行。三平台的全部适用调用族通过才声明 2a 完成。

#### 6.2.2 P2r.2b：三平台通知配置到持久收件（已实施）

**操作链**：成员接收范围／开关 → 原订阅配置提交 → 所选来源加载／准入／查询 → pending → 正式收件 → Acknowledge，连同配置、诊断、恢复和 UI。飞书 messages、GitLab events／todos、Scion workitems 均在范围；复用 P2n 的 Source／Manager，不重写查询算法或输入存储。

**预计入口**：`platform_notifications.go`／`platform_notification_bindings.go`／`notification_runtime_host.go`、三平台的 `platform_notification_*`／`platform_member_*`／配置与恢复、`platform_gitlab_notifications.go`、`scion_notification_workspace.go` 及 `ui_update_notifications.go`；实现归各自 `app/builtinplatforms/{provider}` 和原生 Source。GitLab events／todos 可以分增量迁移，但保留原统一配置、两个独立进度和共同账号租约。

**接缝**：平台拥有原生范围、过滤器、默认值、State／scope 和恢复判定；核心保留成员目标、配置版本、订阅 writer、调度、pending 和持久收件后确认。RuntimeHost 仍在原锁语义下供固定观察，worker 使用 StepHost；不新增第二份订阅状态或平台缓存。Scion 的仓库与 Workspace 关联沿原业务命令，不让通知适配直接修改 Workspace 状态。

**必须证明**：三平台分别验证配置应答丢失、停用／撤权、凭据恢复、版本变化、晚到查询、持久收件失败不确认和重启去重；GitLab 保留 events／todos 的独立进度与共同历史起点，Scion 保留仓库证据及关联，飞书保留范围与回填起点。未选来源不注册 worker、不探测账号；缺历史 codec 的保护仍独立生效。

#### 6.2.3 P2r.2c：三平台工具、引用、动作及附件

**范围**：三个平台当前已有的普通工具执行／读取、引用解析、受管动作和图文附件全部按其能力迁移。飞书内部 Runtime、GitLab／Scion 受管进程是自然差异，不统一改造成内部 Runtime；Scion 尚无已开放的受管 ReferenceCapabilities／图文动作，不在解耦时补造这些功能。

**预计入口**：`tools_builtin.go`／`tools.go`／`tool_entries.go`、`platform_references.go` 及 GitLab／飞书各自 reference／action／resolver、`platform_oauth.go` 的受限 API 访问、`platform_program.go`／`platform_member_cli.go` 的进程准备；`notification_images.go`／`platform_attachments.go` 和原生读取。`workspace_adapters.go`／`workspace_platforms.go`／`workspace_git_cli.go`／`workspace_scion.go` 中的平台规则归本平台适配，通用 Workspace owner 和已关闭的托管 Git 能力不变。

**接缝**：核心固定入口、成员、账号、Call 和必要 lease，按所选工具／引用／执行适配调用。平台负责原生程序／环境、API／CLI 参数、目标校验、图片上传／下载及错误解释。核心继续拥有输出结清、图片发布／pin、最终 dispatch、动作账本、幂等、unknown 和 Workspace 提交；普通 CLI 仍不自动获得受管动作保证。

**必须证明**：三平台准确入口／账号、help 零凭据、程序缺失和替换、取消／撤权／慢输出结清；GitLab／飞书已有受管动作另验证固定账号、图片权限／预算、pin 释放、dispatch、重复 ID、unknown 及晚到结果。Scion 以现有 CLI／仓库／Workspace 行为验收，缺少动作／图片能力时明确拒绝且不串到其他 Provider。P2t 已完成的分发／内外 Call 直接复用。

#### 6.2.4 P2r.2d：三平台保存内容、离线打开与依赖联合出口

**操作链**：隔离根启动／离线打开 → 按保存 Provider、来源和 schema 选择 codec → Inbox／History／共享输入及来源投影 → 必要旧格式升级与中断恢复。三平台通知与已保存操作、目标和结果均按现有能力盘点；本单元不兜底 2a–2c 未完成的运行依赖。

**预计入口**：`openStoreWithCatalog`、`notificationAdaptersFor(nil, catalog)`、`notification_views.go`、`shared_input_reader.go`／`shared_inbox.go` 的平台解释、`input_upgrade*.go`／`notifications_upgrade_cli.go`／平台专用升级，以及各自 InputCapability／Decode／Project。公共 Repository、目录锁和 writer 不移动；纯本地解释不得经默认全集或运行时工厂拉回平台实现。

**接缝**：所选 codec 在本地严格校验版本和证据后读取／投影；缺 codec、schema 不支持或必须结清的操作能力缺失时，在修改业务证据前拒绝。普通已选平台的离线读取必须可用。独立“只保留该平台历史、无采集／工具”的产品仍按实际需求另验，不作为三平台完全排除各自实现的共同前置。

**必须证明**：三平台各自的旧样本、纯离线打开、必要转换恢复及缺能力不改数据。各平台相关 2a–2c 调用族结束后，按第 8.2 节的八种平台集合实际构建／检查公开产品入口的依赖和启动行为；残留回引归回原操作族消除。2d 完成同时要求三平台适用历史链和联合依赖出口通过，不能用一个“不选飞书”的样例代表全部完成。

### 6.3 每个操作单开工前的设计门槛

以上给出了架构和分项实施指导，仍不等于已完成每个具体调用族的类型化设计与风险验证。尤其 2a–2c 的运行 Host／DTO 应在实际调用链确定后收敛，不能凭上表创建大接口直接铺开。开工时在该项实施记录开头补一张可审查表，不新增独立预研阶段：

| 必须写清的项 | 放行依据 |
| --- | --- |
| 本次完整操作及所有入口 | 从 CLI／HTTP／后台／UI 追到真实提交或输出结清，明确排除的独立调用族 |
| 旧 → 新调用和数据流 | 对应第 4.4 节差距，列具体函数、包、请求／结果值、native codec 与需删除旁路；按第 4.2、4.3 节核对依赖及 owner，确认共用包不重新导入该实现 |
| owner、锁与资源 | 说明唯一 writer／flight／lease／Call，网络与等待在哪些锁外，远端返回如何重查，超时保留什么以及谁重试关闭 |
| 版本／格式／错误合同 | 旧样本、provider 缺省、schema、字段省略、unknown／取消、结果引用与发布对象前后可对照 |
| 最小验收与停止点 | 先列保留的原实现、要替换的调用和可删除的分支，复用原测试，只补新边界反例；明确平台／模型／浏览器边界，验证通过即停止 |

若某项还写不清这些内容，就缩小该项的调用族再补设计，不能把“阶段方向合理”写成“已可直接实施全部细节”。1a–1c 也遵守此门槛：1a 从公开作者到真实读取，1b 从摘要到 Agent／接入，1c 从保存通知到两个展示入口，均需完整闭合。

### 6.4 三平台按自然职责实施与分别验收（2a–2d 已完成，联合出口见 2e）

2026-12-01 在 `3499ae7` 加当前工作树上调整为三平台全部解耦。原来以飞书为代表的范围不足以满足目标，以下为当前执行依据；历史验证不扩大。**共同的是依赖方向、准入／提交／结清机制和所选装配；各平台保留自己的协议、DTO 和流程。**

#### 6.4.1 范围、状态与复杂度口径

编号仍按能力族保留：2a.1 账号与运行绑定、2a.2 选择、2a.3 连接授权、2b 通知、2c.1 工具读取／普通执行、2c.2 动作／引用、2c.3 附件、2d.1 历史和 2d.2 必要转换；联合验收后的 2e 编译依赖闭合见第 6.6 节。每批列飞书／GitLab／Scion 的进度，以“2a.1（飞书）”等记名，不新增另一套阶段编号。

- **批次完成**要求三个平台的全部适用能力完成；某一平台通过只声明该平台该调用族。仅确实未提供的能力可记“不适用”，并给出声明／代码及准确拒绝证据，不能因尚未迁移而记“不适用”。
- **现有成果**：P2r.1a／1b／1c 保持已完成，已有三平台贡献直接复用；P2n／P2t 的飞书准备和 2a.1（飞书）的验证保持。2a.1 的 Scion／GitLab 接缝现已补齐，见[实施记录](implementation/architecture/platform-account-runtime-scion-gitlab.zh.md)，整批完成；其余能力按后续调用族实施。
- **共同机制**：身份、版本、连接／grant／订阅 writer、Calls、动作账本、Workspace 和关闭协调保持原 owner，不创建第二份账号、权限、凭据或订阅状态。
- **自然差异**：GitLab OAuth／API 与进程工具、Scion 私有凭据／CLI、飞书客户端／权限各按真实需要绑定。现有 `ConnectionRuntime.Start／VerifyIdentity(CLIProfile)` 是飞书起点，不作为所有平台必须实现的完整合同；按真实消费者补最小能力，GitLab 不伪造 CLIProfile，Scion 不为对齐形式创建空客户端服务。
- **新增成本**只计算三平台的依赖倒置、必要类型归属、边界验证和确有必要的格式转换。三平台都纳入后，整体新增实现与联合验证为中高；原协议、查询算法、授权状态机和已有业务测试不重新实现。

共享文件／owner 顺序改动。最后一个消费者迁出时删除该平台旧原生字段、固定程序构造和恢复旁路；不留给 2d 统一补救。不同平台可以暂时进度不同，但共同批次及 P2r.2 的完成声明必须覆盖三平台。

#### 6.4.2 2a：三平台账号、选择与连接授权

| 批次 | 飞书 | GitLab | Scion | 共同出口与当前状态 |
| --- | --- | --- | --- | --- |
| **2a.1 所选账号核验与运行绑定** | 已完成 profile 发现／核验、权限检查、连接复用及同一客户端绑定，见[实施记录](implementation/architecture/platform-account-runtime.zh.md) | 已完成应用 Source／账号观察、已有 grant 身份／有效性检查、连接复用与程序／OAuth 账号访问依赖的所选绑定；复用原 Source／Use，不重做授权交换 | 已完成 discover／whoami、程序及私有凭据根的所选绑定；删除 `initPlatform` 固定核验分支与 Room 原生核验旁路 | **已完成，三平台切片通过。** 三平台核验各走所选声明，锁外调用／返回复查及原 Call 结清，未选平台不构造资源；短核验不顺带迁长授权 |
| **2a.2 平台选择与候选查询** | 会话／群候选、草稿与提交 | 项目候选、项目身份／过滤器和提交 | 仓库候选、仓库证据与 Workspace 关联候选／提交 | **已完成，三平台通过。** `Definition.Selection`／`Connection.ValidMemberAccount` 接中立合同，原生候选、校验与查询留各平台；核心保留草稿版本、source_seq、并发赢家、冻结回执及 Workspace owner，见[实施记录](implementation/architecture/platform-selections.zh.md) |
| **2a.3 平台连接与授权完整流程** | setup、登录、补权、退出及新建／已有连接 | 应用自建／导入／服务目录、OAuth／PKCE 回调、重新授权、刷新、撤销与候选清理；相关应用管理／CLI 入口随所选 GitLab 注册 | 原生登录／退出、共享 profile 影响集、凭据写入／删除与连接恢复；保持个人／受限宿主程序选择 | **已完成，三平台通过。** 授权驱动接所选能力，GitLab 控制面按所选声明构造，原 session／句柄、writer、flight／lease、取消／unknown／恢复保持，见[授权记录](implementation/architecture/platform-authorization.zh.md) |

GitLab 的身份／有效性观察沿已有业务入口，不新增每次调用的远端核验或第二份授权结论。

2a.1 复用 `Connection.Bind` 为装配入口，能力束按实际需求提供可选 `Start`、profile 核验和原生账号合同；静态声明与 Bind 不访问凭据或远端。Space 启动只绑定选中实现；运行请求携带 origin、准确账号／profile／grant 观察及预期版本，平台返回现有 Validation 或对应已校验账号事实。Scion 所需受信任数据根／程序描述和 GitLab 应用访问合同在实际消费处补最小输入，不传 manager／Store，也不把原生应用 Source 强塞成通用配置大 map。飞书的 `m.larkClients` 仅为当前同一对象的过渡引用，最后一个消费者迁出时删除。

2a.2 复用三平台原 draft／候选／result 严格校验；不发明统一 Project／Chat／Repository 模型。公共操作只持身份、版本和状态，平台 codec 校验自己的内容。选择不自动启用订阅，Workspace 预留／提交仍走原 owner；需要改保存表达时本批即确定格式与转换。

`space_server.go`／`service_config.go`／`service_gitlab.go`／`gitlab_service_applications*.go` 中的 GitLab 目录类型、构造、管理路由与 CLI、回调分派及恢复检查同属 2a.3；部署层仍选择个人／托管应用供应策略，但未选 GitLab 不能初始化该目录、注册其执行入口或通过配置类型传递导入原生实现。账户／应用访问本身在 2a.1 先接通，长授权与控制面生命周期在 2a.3 闭合，不转移 User／Space 的授权和关闭权威。

2a.3 的 GitLab 迁移包含当前 `platform_oauth.go` 中原生 API、错误及结果解释的倒置，并保留唯一 token flight／lease、应用 Use 和 grant writer；不新增刷新器、不把服务应用 Secret 交给 Space 或 Agent。Scion 登录／退出也必须迁，不再以“飞书批次”为由豁免；退出前等待调用物理结清，超时保留凭据和可重试句柄。飞书 auth session、原生取消后效果核实及连接成功／通知恢复失败的分开报告保持。

#### 6.4.3 2b：三平台通知应用到持久收件（已完成）

飞书 messages、GitLab events／todos、Scion workitems 已分别接入所选运行绑定、配置／成员范围、恢复和诊断／UI 投影；保留原配置与收件 owner，见[实施与验证](implementation/architecture/platform-notification-application.zh.md)。

| 平台／来源 | 必须迁出的应用接点 | 保留与验收重点 |
| --- | --- | --- |
| 飞书 messages | `configureLarkSubscription`、成员范围、加载／准入／恢复、通知视图和更新的原生解释 | 默认／指定／全部范围、不可变回填起点、同 profile 恢复及同一客户端 |
| GitLab events／todos | `platform_gitlab_notifications.go`、`platform_notification_gitlab.go`／`todos`、原统一配置／加载／准入与 Prepare、凭据恢复和更新 | 同一配置 owner、各自进度／pending、共同初始历史起点、OAuth lease；两个来源均迁完才算 GitLab 的 2b 完成 |
| Scion workitems | `platform_notification_scion.go` 的原生执行／配置／恢复、成员范围与仓库／Workspace 关联适配 | 原 repository evidence、订阅目标／版本、工作项进度与撤权等待；不将 Workspace writer 移入 Source |

复用已有 Source.Bind／RuntimeHost／StepHost／notification.Manager，不增加通知服务或三份公共机制。按每个平台的配置、运行绑定、视图／UI 分可审查增量，但每个增量都接真实消费者；原同步 Account／States 锁语义、worker 固定 scope、提交前重查、pending 落盘和持久收件后 Acknowledge 均保持。

三个平台分别通过启停、配置／范围版本、账号恢复、迟到结果、应答丢失、去重／重启和收件失败不确认，才声明 2b 完成。未选来源不建 worker／凭据根，原历史缺 codec 保护保持；只迁飞书或只在 GitLab 特判阻挡时处理都不能作为整批出口。

#### 6.4.4 2c：三平台工具、动作、附件

| 批次 | 飞书 | GitLab | Scion | 共同出口 |
| --- | --- | --- | --- | --- |
| **2c.1 所选平台读取与普通工具执行（已完成）** | `builtinToolHost.Read／FetchDocument`、文档、消息与保存目标读取，先复用已完成账号绑定 | `teamx-gitlab`／glab 原进程准备、准确账号 API 读取／项目及保存目标原生读取；取用 2a 原 OAuth lease | `teamx-scion`／scn 程序／依赖、私有凭据和仓库读取／普通工具执行 | 当前入口只调用所选实现，核心保留准确成员／账号、原内外 Call、输出和撤权等待；help 不取凭据，不为普通 CLI 补造受管写入回执 |
| **2c.2 平台引用、动作与 Workspace 平台适配（已完成）** | 原 binding evidence、grants、self／目标解析、Followup 和文字／图文动作 | 原 reference／resolver／Followup、MR／Issue 评论与讨论回复、图片准备／上传及原账号访问；Workspace 的 GitLab 身份／原生准备也迁出固定分支 | 当前仓库／Workspace 平台原生校验与执行准备接所选能力；未提供受管 ReferenceCapabilities，记录“不适用”并验证准确拒绝 | **三平台适用能力已完成**，见[实施记录](implementation/architecture/platform-reference-actions.zh.md)；原 ActionSession／ImageLease／dispatch／账本与 Workspace writer 保留，动作／普通仓库执行分别按原协议结清；不开放原来受部署策略关闭的托管 Git |
| **2c.3 原生图片与附件适配（已完成）** | 消息／会话的图片定位、关系核验与下载 | 上传引用／评论图片定位、账号／项目关系核验与下载 | 未提供原生图片／附件能力，记录“不适用”；未知附件不转交其他平台 | **适用能力已完成**，见[实施记录](implementation/architecture/platform-attachments.zh.md)；聊天／Inbox 代理与 Agent 材料使用同一所选实现，核心保留保存来源匹配、预算、pin、Call、读后重查和消费 |

普通进程和受管动作分开：前者沿现有过滤环境、程序依赖、凭据 lease／临时文件和进程结清；后者另保留固定账号、原生 pin、最终 dispatch、幂等及 unknown／晚到结果。跨平台自然相同的调用／输出机制继续复用，不为每种读取结果新建 Runtime，也不因同属 2c 就合并成一个动作状态机。

`tools.go`、`platform_program.go`／`platform_member_cli.go` 中 GitLab／Scion 的固定原生准备，`platform_references.go` 的固定 maps，以及 `workspace_adapters.go`／`workspace_platforms.go`／`workspace_git_cli.go`／`workspace_scion.go` 的平台原生规则都必须归位；核心可以保留通用执行／Workspace 协调，但不能继续通过这些文件传递导入未选 Provider。平台应用文件在 Room 同包内改名不算完成。

前端随该调用族迁移剩余设置／工具／Workspace 接缝，不重做 P2r.1 消息呈现。Agent 的工具发现、Skill、请求／错误、正式读取和图片材料只按实际影响核对，保留原正式输入、消费与权限结论来源；不为换包重写提示词。

#### 6.4.5 2d：三平台普通离线读取与必要转换

| 批次 | 三平台实际范围 | 独立出口 |
| --- | --- | --- |
| **2d.1 codec 装配与普通离线读取（已完成）** | GitLab events／todos、飞书 messages、Scion workitems 的 InputCapability／Decode／Project；同链保存目标、共享输入、操作回执及本地原生解释 | **已完成**，见[保存内容记录](implementation/architecture/platform-saved-inputs.zh.md)。三平台已选内容可离线读取；共享输入消费所选 codec；缺必需 codec／unknown 动作能力在恢复／清理前拒绝且不改正文／Seq／消费／回执。联合产品依赖出口仍独立待验 |
| **2d.2 必要旧格式迁移与退场（已完成）** | 三平台本轮无新增磁盘格式变化，无需新迁移；已有通知／input upgrade 保留，飞书历史解释消费所选升级贡献，GitLab 旧设置复用所选订阅投影 | **已完成**，见[升级收尾记录](implementation/architecture/platform-upgrades.zh.md)。离线入口不绑定账号／通知运行能力；旧样本、缺能力不改证据、备份／中断恢复与重跑已定向验证；八种平台集合联合出口已由 2e.4 验收，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md) |

Source 同时要求 Decode／NewRunner，但普通离线打开已不绑定运行或访问远端；不预先修改 Source API。完全排除任一平台时，不要求交付“仅保留该平台历史”的另一产品；后者有实际需求且依赖仍拉回运行实现时，再单独拆纯 codec 包／工厂。两种能力组合与资源声明分开。

2a／2b／2c 的保存类型和必要转换随所属批次确定并验证，不延期到 2d。旧共享输入中 GitLab 解释归 2d.1，在线 reference／维护调用归 2c；服务应用目录／管理入口归 2a.3，Workspace 的平台规则归 2c；剩余依赖必须回到这些原责任批次处理。

**P2r.2 联合依赖出口**：按第 8.2 节八种平台集合，从独立 module 仅使用公开 Compose／boot 构建并核对传递依赖。每个组合的 core／boot／通用服务不得带入未选平台的 builtin、app、原生运行包或平台 OAuth 实现；未选平台不做 CLI 检查、不建私有凭据根、不注册专用执行 handler／worker。所选平台的账号／通知／工具及原数据行为仍可用；依赖缺失时在修改业务证明前拒绝。原生 UI 资源字节、辅助程序和归档闭包由 P5 另验。

#### 6.4.6 状态、推荐顺序与局部验收

旧“代表 Provider”口径停止作为当前完成条件。原阶段编号保留，新增第 6.6 节 2e 收尾阶段；原飞书 2a.1 成果记为 **2a.1（飞书）完成**，共同 2a.1 随 Scion／GitLab 切片补齐完成；其他历史成果仍按其原证据范围引用。

推荐接续如下，各步都是可独立验收的完整平台调用族，不要求一次改三个平台：

1. **2a.1（Scion → GitLab，已完成）**：Scion 先验证另一个 CLI／私有根消费者，GitLab 再复用其 Source／Use 形成 OAuth 账号访问边界；飞书已有绑定保留。共同接缝允许按真实差异修正，受影响的飞书证据定向复验。
2. **2c.1（飞书 → GitLab → Scion，已完成）**：以现有飞书读取接通，再完成两个进程工具／原生读取的同一运行依赖；每项只依赖所属平台所需的 2a.1 合同，不要求其长授权先整体迁完。
3. **2a.2（飞书 → GitLab → Scion，已完成）→ 2a.3（三平台已完成）→ 2b（三平台已完成）→ 2c.2（三平台适用能力已完成）→ 2c.3（三平台适用能力已完成）**：每批均列三平台适用项，默认按飞书、GitLab、Scion 顺序小步迁移；可按已明确的本链依赖调整，但不得将另两平台移为未排期后续。GitLab 通知查询若依赖 2a.3 的原生刷新边界，先闭合该段；附件仅依赖实际账号／来源合同。
4. **2d.1／2d.2（已完成） → 2e.1／2e.2／2e.3 编译依赖闭合（已完成） → 2e.4 八种平台集合联合出口（已完成） → P5a → P5b**。2d.1 纯离线部分可提前做；必要转换在所属批次即设计／验证。可以提前验证单个平台的排除组合，但三平台均闭合才声明 P2r.2。

| 调用族 | 可复用的三平台验证入口举例 | 必补的新边界反例 |
| --- | --- | --- |
| 账号／选择 | `TestSelectedConnectionRuntimeConsumesAccountFamily`、`TestGitLabProjectPickerDiscardsRevokedAccount`、`TestPlatformSelectionRejectsForeignReceiptEvidence`、Scion 仓库／profile 原用例 | 三平台所选工厂实际消费、准确账号／应用／程序／Space 根、读后版本重查、缺绑定不回退 |
| 授权与凭据 | `TestLarkAuthorizationRejectsRevisionChangeDuringOAuth`、`TestGitLabAuthPKCEAndAtomicAuthorization`、`TestServiceGitLabRefreshAndRotationFenceLateResult`、`TestScionLogoutWaitsBeforeDeletingCredentialsAndRejectsConcurrentEdits` | 原 session／flight／lease 只一份，取消物理结清、应用轮换、撤权 unknown、凭据保留和重启恢复 |
| 通知 | `TestLarkAccountChecksRecoverSharedProfileSubscriptions`、`TestGitLabUnifiedChangeDrainsOldQueryAndRejectsConcurrentSave`、Scion workitems 的原配置／恢复用例 | 三平台来源均走所选适配，GitLab 两来源分别结案，持久收件失败不确认，旧进度与关联不重置 |
| 工具／动作／附件 | `TestLarkDocumentToolRejectsUnboundMembersAndRevokesInFlightRead`、`TestPlatformEntryBuiltinSlowReaderRevocationSettles`、`TestScionCallLifecycle` 及 GitLab 图文／引用原用例 | 内外 Call／慢输出、固定程序与账号、权限／dispatch、pin／unknown；Scion 未提供能力不误路由 |
| 离线／组合 | `TestInputUpgradeUsesSelectedCodecAndCanResumeAfterMissingCapability`、`TestNotificationsUpgradeFailureBoundaries` 及三平台保存样本 | 无远端仍能读，三平台缺能力不改证据，八种实际入口依赖与声明一致 |

只对实际变动的接缝补 integration／race；不把本表的历史用例当作已通过新边界。前端改变时补对应组件与代表浏览器路径，Agent 请求／错误／材料改变时补代表任务，原生账号／资源绑定或时序改变时明确所需真实平台验收。共同机制的有效证据可以复用，但不能用飞书成功替代 GitLab／Scion。

**停止点**：可在任一“平台＋完整调用族”验收后停止并继续使用默认完整组合；须记录剩余平台／操作。三平台的全部适用批次、必要转换和联合依赖出口通过后才声明 P2r.2。此设计调整不授权继续实施、迁移日常数据、部署或远端业务写入。

### 6.5 必要数据迁移与兼容退场（可选、未实施）

保持文件存储、正文和业务身份，不再把“所有历史磁盘字段永远不变”作为 P2r.2 硬约束。迁移是否值得，以实际删除的旧分支／转换层／校验组合衡量；只改 Go 包或类型归属而不改 JSON 时不迁移，也不把原生 schema 差异统一成一个平台大 map。

- **先固定新边界**：公共层只保存其需要的操作头部，平台保存／解释自己的原生内容；列旧 schema、空 provider、扁平字段与操作证据如何无损映射。新格式可使用清晰的 provider／schema／payload，具体形状由本调用族决定，不预建跨平台配置协议。
- **显式转换**：一次性工具位于正常 server 之外，按已有目录锁、备份、摘要／journal、分阶段发布和版本围栏实现；复用机制而非复制升级框架。迁移前停止服务并结清在途资源，转换可重复、可中断恢复。明确支持的旧版本和回退方式，旧二进制不得继续写新格式。
- **不改变业务证明**：保留 Room／Membership、Seq、消费位置、操作 ID、冻结回执、授权依据和 unknown 状态，不通过迁移补造成功或重新发送。证据不足时拒绝相关转换；归档 Space、旧备份与待恢复操作同样纳入支持范围盘点。
- **正常运行单基线**：确认目标安装的数据均已转换后，删除对应运行时旧读取／写入／推断分支；未迁旧数据给出明确升级错误。迁移工具按其支持窗口单独保留，恢复旧备份先转换，不让 server 长期双读／双写。
- **旧调用另行处理**：内部调用随适配一次切换；现有 CLI／HTTP／Agent 工具不是旧数据，默认继续使用同一业务入口。确需删除命令或改变 schema 时，核对真实调用方并同步客户端、Skill／help 和任务验证，不因数据已迁移就自动删除。

这部分仅放宽设计选择。当前尚未选定需要迁移的记录、schema 或实际数据集合；各批先给出“直接复用”或“转换后可删哪些兼容”的证据。迁移不会消除凭据共享、并发版本检查和外部 unknown 等现有业务责任，也不要求为所有旧格式补造通用迁移层。

### 6.6 P2r.2e：联合出口的编译依赖闭合（2e.1–2e.4 已完成）

2026-12-02 的[八组合验收](implementation/architecture/platform-matrix.zh.md)证明：所选 Catalog 已约束声明和运行分派，但七个裁剪入口仍经 `boot → internal/room` 引入未选实现。本阶段专门闭合这一差距，位置为 **2d.1／2d.2 → 2e → 八组合完整联合验收 → P5a／P5b**。2e 是已有 2a／2c 责任的补齐阶段，不新增平台能力，不把残留交给保存链或资源打包处理。

原 2a–2d 的“已完成”保留其已验证的行为／所选运行绑定范围，**不再推导为相应原生包已可排除**。2e 的设计完成与实施验收分别记账；2e.1／2e.2／2e.3 的实现与局部验收分别见[GitLab 编译边界记录](implementation/architecture/platform-gitlab-compilation.zh.md)、[Scion 编译边界记录](implementation/architecture/platform-scion-compilation.zh.md)及[飞书编译边界记录](implementation/architecture/platform-lark-compilation.zh.md)；2e.4 的八组合依赖、新根启动、受控资源隔离、有状态 worker 恢复与旧数据缺能力联合证据已完成，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md)。

#### 6.6.1 代码诊断与实际修改范围

八组合中的五个阻塞实现包为 `internal/platform/{gitlab,lark,scion}`、`internal/platform/gitlaboauth` 和 `internal/workspace/scion`。初次扫描的 16 个直接引用文件是审计起点，不是修改文件上限；下表保留该次问题定位，三个平台项现已分别按 2e.1／2e.2／2e.3 解决，完整联合复验已由 2e.4 结案，历史扫描不改写。

| 链路／原责任 | 当前直接或相邻消费者 | 已有可复用接缝与问题性质 |
| --- | --- | --- |
| GitLab 项目／账号访问，2a.2／2c.1 | `platform_gitlab_projects.go`、`platform_gitlab_reads.go`、`platform_member.go`／`platform_member_store.go`；相邻 `platform_oauth.go` | `ConnectionRuntime.Native` 已选择 `Accounts`，`SelectionQuery` 已提供项目列表和精确 ID 重查；但旧查询接口仍以原生 `Project／ProjectPage` 签名。`ReadAPI／APIResponse` 实际已是 `gitlabauth` 纯合同别名，无需复制传输模型 |
| GitLab 可用性摘要，2a.3 | `platform_guidance.go` 的 `platformGuidanceReader` | `gitlaboauth.Disabled` 实际是 `registry.UnavailableOAuthApplications` 的别名；改用现有 Registry 合同即可切断该处 OAuth 回引，不必新建 availability 服务 |
| Scion 仓库／输入来源，2a.2／2c.1 | `platform_scion_reads.go`、`platform_scion_repositories.go`、`platform_member.go` | `SelectionQuery` 已封装仓库搜索／重查，`Binding／QueryScope／RepositoryEvidence` 已归 `scion/settings`；剩余 `Repository／RepositoryPage` 和读取接口仍经运行包。该读取接口的 `PrepareCredentials／NativeErrorCode` 不属于仓库列表的实际消费 |
| Scion Workspace，2c.2 | `workspace_backend_config.go`；相邻 `workspace_config.go` 和 `internal/workspace/scion/adapter.go` | `WorkspaceApplication` 已提供所选运行适配；阻塞来自自由函数 `normalizeWorkspaceBackend` 为纯 URL／分支校验导入包含 Clone／Check 的后端包，不是缺少另一个运行分派器 |
| 飞书账号／权限／展示，2a.1 及其派生消费 | `management.go`、`platform_lark_accounts.go`、`platform_lark_capabilities.go`、`tools_agent_view.go`；相邻 `platform.go`、`platform_connection_runtime.go`、`platforms_http.go` | 账号接口的 `Discovery／PermissionCheck` 和工具 `Capability` 已有 `larkauth` 纯定义；真正客户端泄漏是 `larkClients` 字段及 `Clients() *lark.ClientFactory` 桥。其生产消费者只剩聊天查询及 `ManagedProgram()` 展示 |
| 飞书聊天／成员收件配置，2a.2 | `platform_lark_chats.go`、`platform_member_lark.go`、`platform_member.go`／`platform_member_store.go`、`platform_onboarding.go` | 新群选择已走 `SelectionQuery`，旧人工／成员查询仍取 `m.larkClients.New`，并在 Room 中执行聊天搜索、人员关系补查和原生错误分类；必须保留人工查询、群、人员私聊及准确 ID 的不同准入 |
| 飞书旧消息读取／错误投影，2c.1 | `platform_lark.go` 及上述查询／接入的错误消费 | `Reads.Target／Document／Diagnostic` 和 `platformtools.ReadError` 已存在；旧 messages／message 路由仍在 `Runtime.Native` 接口中列 `lark.MessagesRequest`，`writeLarkReadError` 还解释原生 DocumentError。仅删除客户端字段不能关闭这一依赖 |

#### 6.6.2 类型与合同的归属决定

优先使用已有定义，只有实际类型闭包仍拉回运行包时才提取新纯值包。建议新增包名限于下表的真实消费者；实施时可合并到同等明确的既有纯合同位置，但不得把一整套原生 SDK 搬进公共层。

| 类型／规则 | 设计归属与消费方式 | 不变的约束 |
| --- | --- | --- |
| GitLab HTTP 访问、飞书账号／权限／错误、Scion Binding／QueryScope／来源 ID | Room 直接消费已有 `gitlabauth`、`larkauth`、`scion/settings` 及 `lark/settings` 定义；原生包可继续提供指向这些纯定义的别名 | 别名方向是“运行实现 → 纯合同”；核心导入原生别名仍不合格。不能因换包复制账号身份、权限缓存或 token flight |
| GitLab `Project／ProjectPage`；Scion `Repository／RepositoryPage` | 各自提取最小 `internal/platform/{provider}/types` 纯值闭包，供原查询实现、HTTP 分页返回和冻结成员回执共同使用；Scion RepositoryEvidence 及原名称规则下移至 types，settings 保留原 API 别名／委托，避免 types 经 settings 回引通用进程包 | 保持原 JSON、分页含义及精确 ID／路径、仓库创建证据；项目校验、原生响应解码和远端查询继续由平台实现负责，不造共同 Project／Repository 模型 |
| 飞书 `Chat／ConversationRelation`、聊天页／warning／查询参数、`MessagesRequest` | 提取 `internal/platform/lark/types` 中实际跨边界的纯值与确定性校验；关系校验复用同一 Origin／账号合同和原 ID 规则；Origin／NativeID 下移 types，larkauth／settings 保留委托，避免 types 经 larkauth 的工具配置引入通用进程包，客户端关系补查留在平台运行实现 | 保持同账号／应用 namespace／tenant／instance、peer 非本人证明、字段长度、时间和分页上限；不把搜索候选当作成员关系或消息权限 |
| 飞书 `Capability／PermissionCheck／Error` | 复用 `larkauth`，不在新 types 包再定义一份；错误 HTTP 投影复用所选 `Reads.Diagnostic` | 原诊断 JSON、状态码和 `Cause` 保留；账号失效仍由核心在原版本重查后调用既有失效处理 |
| Scion Workspace `Normalize`／名称规则 | 提取 `internal/workspace/scion/config` 纯校验包，由 Room 配置校验和 Scion 后端共同消费；后端保留兼容委托以减少内部改动 | 核对当前 HTTPS、大小写、路径、分支及无 Git 后缀规则；自由函数不为静态校验启动 Catalog／账号／执行器。运行时缺所选 WorkspaceApplication 仍按原 gate 拒绝 |

新增纯包只允许纯值、确定性校验及中立合同依赖；不能导入 Room、builtin／应用适配、原生运行包、OAuth 实现、进程／网络执行或后端 Adapter。保留现有字段名、null／省略和严格旧样本校验，本阶段基于现状**不预设任何磁盘迁移**。原生结构若继续作为平台私有值使用，无需全部提取；`SelectionEvidence` 的既有严格 RawMessage 表达不改成另一套序列化。

#### 6.6.3 查询、读取和客户端归位

**查询保持原入口，收敛同一平台实现。** 人工项目／聊天／仓库查询、成员候选／精确验证和已有 Selection 不互相冒充授权上下文。它们可在各自原核心接纳／Call 下调用同一所选平台查询实现，不为人工浏览创建持久 Selection，也不要求人工先绑定成员。

- GitLab 和 Scion 的旧窄读取接口改为纯值签名，复用已经选中的 `Accounts` 方法；`Accounts.SelectionQuery` 与直接查询共享同一原生列表／重查函数。GitLab `ReadAPI／VerifyProject` 继续使用 `gitlabauth` 传输合同及原 `acquireGitLabAccess`／finish；不再另建一种 HTTP Response 或获取 token 的旁路。
- 飞书在现有 `ConnectionRuntime` 对应对象上增加窄方法 `QueryChats(ctx, registry.Account, larktypes.ChatQuery) (larktypes.ChatPage, error)`；查询值仅包含 `Audience(human/member)`、`Type(all/group/p2p)`、`Query`、`PageToken`、`ChatID`、`VerifyIDs`，Audience 由核心固定，查询值不携带账号／成员替换或写入能力。平台实现拥有 `.New(profile)`、群／人员模式、`NotificationChat` 补查和 warning 分类；人工／成员用途由核心准入后固定，不能由未受信请求自行选择更宽的访问模式。现有 groups Selection 复用该原生查询实现，不把它的“仅群”能力直接当作人工 all／人员私聊的全集。
- Scion 从仓库列表读取合同移除不消费的方法；`PrepareCredentials` 在 `platform_notification_execution.go` 的既有中立执行合同中仍有真实消费者，必须保留该调用与结清。不能为了删除 `scionReadRuntime` 顺带删除通知凭据准备或把它移进查询代码。

所有链继续为 **原核心接纳／固定身份与版本 → 原 Call／lease → 锁外所选平台查询 → 核心重新核对账号、成员、订阅／绑定版本 → 原 writer／冻结回执**。平台只返回校验过的结果，无保存和重新选择账号的权限；取消、撤权、迟到结果和 CLI 输出结清留在原协议。

**补齐旧消息读取，再删除客户端桥。** 在现有 `platformtools.Reads` 补一个可选 `Messages` 回调，建议的内部参数为 `MessageReadRequest{MessageID string, Messages *json.RawMessage}`，另传现有账号／profile，返回 `json.RawMessage`。两种请求必须恰有一个；外层 HTTP 仍按飞书纯 `MessagesRequest` 严格解析，核心只把这一有界原生查询对象编码给所选实现，实现再次严格解码／校验 ID、时间、页数和 cursor。共享 `platformtools` 不导入 `lark/types`，不接受任意 URL／方法／命令，RawMessage 不代表跳过校验或可转交另一平台。`readLark` 保留精确工具入口、成员／账号 gate、Call 和读后重查；缺回调拒绝，不回退 `m.larkClients`、原生包或默认全集，saved-target／Document 合同保持。

`writeLarkReadError` 的原生 DocumentError 分支归入已存在的飞书 `Reads.Diagnostic`，调用方通过现有 `writeToolReadError` 或其等价的共享传输投影使用它；普通请求／身份错误仍沿核心 APIError。GitLab 查询的错误不能送去另一平台解释。对取消、超时、补权和文档访问错误分别比较原状态码、JSON 与原因链，不只比较函数名或字符串。

聊天查询与旧消息读取迁出后，删除 `roomManager.larkClients`、`bindLarkNativeConsumers` 及初始化／启动时的桥接调用；`platforms_http.go` 的 `lark_managed_program` 改为从**同一个所选运行对象**读取无副作用的 `ManagedProgram() bool` 观察，缺平台返回 false。该观察不能调用 Program／ResolveExecutable 或探测 CLI；不为展示值新建 ClientFactory、凭据根或缓存。

#### 6.6.4 按平台交付的实施批次

本阶段按“一个平台的全部剩余编译回引”交付，原 2a／2c 仍拥有各自业务责任；共享文件按平台小步修改。推荐 GitLab → Scion → 飞书，便于先验证较小的纯合同和查询边界，不是三平台之间的技术依赖。

| 批次 | 完整范围／依赖 | 可单独验收的出口 |
| --- | --- | --- |
| **2e.1 GitLab 编译边界闭合（已完成）** | 项目纯值、旧项目／成员查询及冻结 Project、HTTP 读取接口、OAuth 可用性摘要；复用已有账号／lease／Selection | `飞书＋Scion` 公开入口不含 GitLab 原生运行／OAuth／builtin／应用适配；GitLab 所选项目、成员旧回执、原 token lease／版本变化及缺能力拒绝定向通过 |
| **2e.2 Scion 编译边界闭合（已完成）** | 仓库纯值／旧查询与来源常量、Workspace 纯 Normalize；复用已有运行／凭据和仓库创建证明，不依赖 2e.1 新状态 | `飞书＋GitLab` 不含 Scion 原生运行／Workspace 后端／builtin／应用适配；Scion 仓库与成员配置、Workspace 原规范化／预检、错误目标及缺能力保护通过 |
| **2e.3 飞书编译边界闭合（已完成）** | 可内部按“账号纯合同 → 聊天查询与成员回执 → 旧消息／诊断 → 删除最后客户端桥”顺序提交；只有全链关闭才声明本批完成 | `GitLab＋Scion` 不含飞书原生运行／builtin／应用适配；账号观察、人工／群／人员聊天、精确重查、旧消息及 saved-target／文档、Agent 能力展示与原错误语义通过 |
| **2e.4 八组合联合复验与结案（已完成）** | 前三批完成，并检查传递依赖是否出现新的回引；按第 8.2 节补齐入口 smoke 之外的适用业务证据 | 八组公开入口依赖门槛均通过，受控未选资源隔离、七组有状态恢复与三平台离线／缺能力链已验证；P2r.2 闭合，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md)，后续进入 P5 |

2e.1／2e.2 可以在飞书仍有残留时独立证明其**自身排除项**关闭；该局部证据不冒充整个组合已通过。若一个纯值提取发现需改磁盘格式，先在所属批次明确旧样本、目标基线和原升级机制，再调整开工合同，不能边实现边静默引入新迁移。

#### 6.6.5 验证、验收器与设计停止点

复用实际存在的 `TestGitLabProjectPickerDiscardsRevokedAccount`、`TestSelectedGitLabReadRuntimeUsesOriginalLease`、`TestSelectedScionRepositoryReader`、`TestSelectedWorkspaceApplicationsRetainAccountCallsAndMissingCapabilityProtection`、`TestLarkChatPickerResolvesSelectedMetadataOutsideDirectory`、`TestPlatformMemberCLISelectedGroupAndSeparateTool` 和所选账号／读取／发现用例；它们是验证入口，不是本阶段已通过的新证据。变动 Call、lease 或客户端并发时补定向 race；HTTP／卡片／Agent 请求与返回改变时按原入口补对等验证，不把纯换包演变成 UI 或指导文案重做。

- 为纯合同包和共用包检查实际 `go list -deps`，防止只改 native 别名仍传递回引。新增 `types`／`config` 不可仅按目录名被信任：验收器只显式接受已验证为纯闭包的包，仍拒绝 builtin、应用适配、原生运行／OAuth／Workspace 后端；不能为使结果变绿而放宽整个平台前缀。
- 复用 `testdata/platform-matrix/acceptance.py` 的独立 module 和证据保存方式；随新纯合同调整分类的前提是检查其真实传递依赖。架构检查要覆盖核心生产消费者及新纯包，不能只扫描一份旧文件清单或以 grep 为空代替公开产品依赖。
- 补原验收缺口：以受控绑定／解析哨兵和原平台启动／进程测试证明未选平台不进入 Program／程序解析、Start、专用 worker 或私有目录获取；原执行日志只证明 CLI 未执行，不能声称已经追踪 `stat／LookPath`。保留实际公开入口新根启动及文件树对比，将内部哨兵证据与二进制行为证据分别记录。
- 默认与三个单平台组合分别核对账号、通知／工具、离线保存链；双平台定向核对共享资源与排除；三平台缺 codec／必要未结操作能力的隔离旧样本比较拒绝前后的正文、身份、Seq、消费和回执。只有能证明同入口、同能力集合、同合同的历史证据才复用，不机械执行全部无关测试，也不以全量声明过滤替代有状态业务验证。

**设计与实施边界**：本节设计未新增能力框架或迁移格式；2e.1–2e.4 的实施及验收分别见对应记录。上述查询范围、精确验证 IDs 与 messages 二选一参数均由现有消费者确定；方法名可随实现统一，但不得扩大能力范围或让共享合同导入平台纯类型。只补覆盖真实旧入口的最小合同，不预留未来 API。各批开工先列最终纯类型闭包、要删除的桥及旧样本清单；业务 owner／授权／恢复保持第 6.1 节，P5 仍单独负责物理资源和归档。

## 7. 多 Agent 准备：以 DSH 验证 ACP 边界

后续 Codex 按用户明确的 ACP 路线单独接入。本阶段只准备后端构造与能力入口，不新增 Codex runner、配置、进程或业务入口，不修改 DSH 持久格式，不支持运行中切换后端。

| 准备面 | 本阶段工作 | 后续 Codex 任务 |
| --- | --- | --- |
| 工厂与选择 | DSH 经明确工厂构造，仍仅接受当前 DSH 配置 | 注册 Codex，接入其进程、配置与核验 |
| ACP 基础 | 区分通信／初始化／能力与 DSH 特有行为，记录复用点 | 核对实际 ACP 能力、错误与通知差异 |
| 私有状态 | DSH 状态解释集中于适配，成员算法经必要合同使用 | Codex 自有引用、恢复、关闭与轮换 |
| 执行与证明 | 保留取消、结清、图片和正式输入持久接收行为 | 验证实际接收证据和恢复，不以同用 ACP 代替验收 |
| 模型与观察 | DSH 模型验证、活动投影集中于适配 | 按真实能力实现支持项，不强求参数全集相同 |

已有 ACP 组件的全部行为并非都属于 ACP 通用保证。TeamX 输入桥接、持久摘要匹配和部分会话扩展仍须按实际实现验证；成功返回 ACP 响应或 MCP 结果不能单独确认消费。

只按 DSH 的真实调用提取最小工厂、生命周期和能力合同，不预建通用多后端框架。没有第二个真实消费者时，不要求把 `agent/dsh` 整体改名为 ACP 内核或复制一套通信；必要共用通信提取可在 Codex 任务确定后完成。

沿现有 DSH 执行、取消、恢复、轮换、观察和关闭路径验收。成果称为后端／ACP 边界已准备，不能称已支持 Codex 或已完成双后端兼容。

R5b.1 已在原 Room 包接通私有生命周期合同；P4a 承接真实工厂与跨包调用边界，P4b 补齐能力归属和实际后端验收，不重做已经稳定的状态机。`storedSessionBackend` 与正常成员构造必须来自同一所选工厂，关闭 Room、恢复及模型应用不能旁路硬编码回 DSH。只迁实际需要的值类型和能力，保留当前只接受 DSH 的配置与持久字段。完整成员状态机搬迁 R5b.2 不是本分支的自动前置；合同不足时先完成明确的依赖收敛。

P4 交付后端扩展边界，不自动表示 DSH 已由 Gordis 管理。若后续采用 Gordis 管理 DSH 实现服务，复用 P3 的完整生命周期验收方式另列切片；Member／Session 的业务 owner 与持久接收证明仍由原实现负责，不能把每个 Session 机械转换为插件实例。

### 7.1 已有 Session 运行环境兼容合同

复用 `agent.CheckExecutionCompatibility`／`CheckRuntimeCompatibility`、模型执行投影及 DSH 恢复链，见[兼容方案](SESSION-RUNTIME-COMPATIBILITY-PLAN.zh.md)和[旧身份适配退场记录](implementation/session-runtime-cleanup.zh.md)。这些已是生产规则，P2r.1b／P4b 不重新实现摘要算法或维护旧身份映射。

- kind、版本和策略摘要继续严格比较；双方都有兼容摘要时必须相同，不回退完整摘要。一侧缺少兼容摘要时拒绝，即使完整摘要相同；双方都没有时仍按完整摘要比较，原生零身份不匹配隔离身份。
- 受管 SRT 格式 2 在固定程序、宿主闭包、路径及权限等原检查通过后，可容许宿主库内容变化；自定义执行配置仍按严格完整摘要比较。兼容不等于忽略程序变化、ACP 身份、模型验证或正常关闭证明。
- 已有 generation 及已准备操作目标保持冻结；新建、模型应用、工作区切换和轮换从已准备的执行身份构造目标。旧描述转换、旧收据自动补齐及基线备份导入已删除，缺必要身份走原升级／恢复预检拒绝，不由扩展装配补造或改写。

P2r.1b 至少分别覆盖固定指南变更、动态能力供给及失败重供、新建／保存 Session 的采用路径；修改执行接缝时再覆盖相关兼容／拒绝用例。复用仍有效的真实库更新及恢复证据，不要求每次指引迁移重复完整 Linux 矩阵。

### 7.2 已有执行结清与失败恢复合同

复用[执行恢复记录](implementation/execution-recovery.zh.md)及现有 Factory／执行器，不将这些已完成行为列为 P3／P4b 的新实现目标：

- 正常 end_turn 允许合法后台任务存活，最终 Close 仍须收回归属执行。不能增加每个回合都等待全部后代退出的统一屏障。
- 内部子任务在途取消尚不能保证原 Session 正常复用；取消失败后须保留原 Stop、物理退出核验和结清记录，结清后才可换代。Scope 清理返回不授予 Resume／Reset，也不替代 Calls、unknown 和用户意愿检查。
- 配置及状态准备通过后的启动前 context／进程观察失败，沿原清理 owner 写 `settled.json` 并释放锁；观察失败保留首因及 `ErrUnavailable`，Room 经原退避与安全换代继续恢复。历史目录完全缺失不能凭错误文本补造证明。
- 升级盘点对缺 `backend.json` 的失败打开，仅在准确 opening／settled 记录、原锁及 Factory.CheckReset 等原检查通过时接受已结清状态；不据此授权原 Session 恢复或业务重放。

已有回归入口为 `TestPrelaunchFailureRetainsSettlement`、`TestSessionRecoveryAfterPrelaunchFailure` 和 `TestExecutionInventoryHandlesSettledOpenWithoutBackend`，完整边界及真实执行证据见上述记录。仅当适配触及对应调用链时定向补测；已通过的退出安全用例不扩大为内部子任务正常取消成功。

## 8. 按需编译与交付

空间主线的 [S5.0 打包与安装接入](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#s50-实施单先交付可验收的安装包)先扩展既有 standard 归档、SRT 固定依赖及安装校验，复用已有 Node；辅助程序随包／宿主前置和实际路径在该单元闭合。个人原生 DSH 不因包中包含 SRT 而承担其运行前置。此项不要求本节 Gordis Build／生成 main、全平台 SRT 矩阵或可选依赖裁剪，后续 P5 的代码／资源闭包出口保持独立。

复用独立模块 `github.com/RussellLuo/gordis/build`，已在独立 `build/` module 提供 TeamX 薄适配和 `teamx-build` 最小生成入口，见[配方与元数据记录](implementation/architecture/teamx-build-recipe.zh.md)；八组合及外部扩展已由 P5a.2 验收，P5a.3 已接通[原打包接纳](implementation/architecture/teamx-build-packaging.zh.md)。应用拥有工厂、默认组合、元数据与资源规则，构建库负责解析、编译、记录和交付。参考 Custom Adapter，不复制 Qi 历史构建引擎；构建期库不进入产品运行依赖。Build 的自定义入口生成不要求运行时采用 Gordis Host；仅当所选产物实际使用 Gordis 服务时要求对应 P3 证据。SDK 已固定可获取版本 `v0.0.0-20261202100700-2752aefedf05`；P5a.2 已另验已发布 TeamX v0.0.5 的无映射解析及候选构建；当前 HEAD 尚未发布，未声称其已完成无映射发行构建，本地相邻源码／临时 replace 只用于开发，不能成为发行隐含依赖。P5a.1b 的 TeamX 源映射及干净标签发行取值夹具均明确保留本地事实，不作为发布模块解析或正式包证据。SDK 与打包的具体接缝见第 8.3 节。

P5 复用现有 `scripts/package.mjs`、依赖锁、`bundle-files.json`、manifest、校验和及安装机制：产品配方解析平台贡献，生成入口及所选资源／辅助程序清单接入原流水线，不重写下载、缓存、签名和部署链。现有 core／standard／full 是随包依赖组合，不等同于平台 Go 依赖和嵌入资源已经裁剪；它们是统一组装的实际落点，不增加与其竞争的运行 Profile。第一批仍固定文件存储与 DSH，不顺带要求认证、Computer、SRT 或后端全部可裁剪。

### 8.0 产品配方与渐进插件组装

目标链路为：**core／standard／full 产品配方 → 所选平台通知／工具贡献与依赖供应规则 → Go 入口、辅助程序、Skill／帮助／前端、运行依赖及许可证清单 → 原 manifest／校验／安装包。** 同一选择事实贯穿能力、指引与交付；版本和下载来源继续使用既有依赖锁，不在插件描述中维护另一份版本权威。

配方区分三个维度：选择哪些能力；运行依赖随包提供还是依赖宿主；部署允许开放哪些操作。core 不附带平台 CLI 不自动表示不编入平台能力；standard／full 也不因带上程序就获得账号权限或自动启用托管 Git。保持当前包名、默认安装及平台支持语义，变更能力范围需单独声明并验证升级／旧数据，不能由打包档位名称推断。当前内容见[安装说明](installation.zh.md#下载与校验)和[依赖锁](../packaging/dependencies.lock.json)。

| 产品包 | 现有基线 | 本轮组装接入 |
| --- | --- | --- |
| core | TeamX、Node／DSH 和模板，平台 CLI 依赖宿主另行提供 | 显式保留所选平台／codec 的能力与依赖供应方式，指引准确说明前置；不擅自改成“无平台功能版” |
| standard | core 加 glab／lark-cli／scn，当前默认安装与推荐发行档 | 由所选平台贡献推导平台辅助程序、运行依赖和指引／前端资源；其他固定内容沿原规则保留 |
| full | standard 加 Git，当前不在默认正式发行范围 | 复用同一组装机制；Git 等未插件化部分先沿原打包规则叠加，不将其全部插件化或现有发行阻碍作为平台改造前置 |

近期允许“平台插件贡献＋既有非插件规则”的过渡配方，但同一产物由一条流水线汇总并校验闭包，清楚记录哪些已插件化、哪些仍为固定项。长期再把后端、执行、认证、Git、Computer 等实际差异逐类变为贡献；具体合同和实施单由真实消费者确定，不在本轮创建空插件或通用容器。

固定 scn 及许可证／校验已接入 standard／full，当前实现可由依赖锁和 `scripts/package-platform.mjs` 核对；P5 复用这些现有依赖装配，不把“随包提供 Scion CLI”重新列为待实现插件能力。现有包内有 scn 仍不表示平台代码／指引已能按插件选择裁剪。

不同档位的平台代码和嵌入资源集合相同时，可以复用同一 Go 产物，差异仅体现为附带依赖；不为三个包名强行构建三种不同二进制。反过来，三档产品包可用也不能单独证明代码可裁剪，仍须按第 8.2 节逐平台排除、单平台和空选择的全部集合检查真正的依赖隔离。

本文“默认完整组合”指当前默认扩展能力集合，不等于名为 full 的随包依赖档位；能力选择与包档位分别记录，避免用相同字面词扩大发布声明。

当前固定基础包括文件存储和 DSH 所需运行能力，可选编译先面向平台通知、工具及相应 codec／资源。本阶段不要求交付完全不含 DSH 的可运行产品；将来接入 Codex 后，再验证相应后端选择与裁剪组合。

构建选择决定进入程序的原生代码，启动配置只启用已编译能力。`enabled=false` 不等于未编译。聚合工厂引用的全部实现进入依赖闭包，独立裁剪的实现须有独立工厂包，无需每包独立 Go module。

### 8.1 交付要求

- 默认组合显式选入当前正式能力，普通构建和原 CLI／HTTP／MCP 保持；自定义组合只导入所选工厂。
- 应用适配、前端入口、工具程序、Skill、嵌入资源随选择列出。通用 Web 可保留，能力项按实际目录展示；无法裁剪的专用资源如实记录。
- 有效 Session 指令、默认能力介绍、平台／工具 Skill 及主题、CLI 帮助和 UI 引导不得推荐被排除平台；“未向用户／Agent 暴露”和“字节未进入产物”分别提供证据。
- `boot`、通用服务和公共目录不通过默认工厂重新引入被排除实现，编译器不替应用消除显式传递依赖。
- 装配检查不启动模型／采集，不读取凭据，不修改数据；公开依赖版本与临时本地源码验证分开，不要求相邻 checkout。
- 运行配置与现存数据的能力依赖在启动前检查；构建不能预知未来所有数据。缺少旧 codec 时明确失败，不初始化空数据来掩盖问题。

### 8.2 三平台能力组合与验证矩阵

以 DSH 和文件存储为固定基础，三个现有平台各自可选，共八种集合。此处的“空选择”仅指不选平台，不要求裁掉固定后端；也不等于现有 core 包档位。以下集合是 P2r.2／P5 的必需出口，不再只用排除飞书证明三平台可选。

| 选入平台 | 主要验证目的 |
| --- | --- |
| 飞书＋GitLab＋Scion | 默认完整行为及三平台共享资源／owner 的回归基线 |
| GitLab＋Scion | 飞书可完全排除 |
| 飞书＋Scion | GitLab 可完全排除，含 OAuth／服务应用管理和间接启动依赖 |
| 飞书＋GitLab | Scion 可完全排除，含 scn 凭据／Workspace 关联与通知执行依赖 |
| 仅飞书 | 飞书独立可用，不借 GitLab／Scion 初始化或资源 |
| 仅 GitLab | GitLab 独立可用，个人／托管应用供应策略仍由原部署选择 |
| 仅 Scion | Scion 独立可用，账号／程序与仓库／通知能力不借其他平台 |
| 无平台 | 核心／公开 boot 不隐式依赖任一平台，不初始化平台凭据、目录或 worker；旧数据缺必需能力时准确拒绝 |

**P2r.2**：八种集合在独立 module 中仅用公开 Compose／boot 入口，实际构建、检查 `go list -deps`、隔离根启动及 help／发现／配置注册；对未选平台逐项断言无 builtin／app／原生运行／OAuth 包回引、程序探测和平台私有资源获取。默认及三个单平台组合验证相应账号、通知／工具和离线链；三个双平台组合定向验证共享资源与排除，已有等价业务测试不机械重复八遍。缺能力旧数据使用各平台隔离样本，启动失败前后比较业务证据，不在日常数据上试错。

**P5a**：同一八种集合通过配方生成实际入口并构建、核对版本元数据／输入与输出摘要；另构建一个所选平台组合加最小外部工具及其 Skill 的扩展组合。外部扩展不代替三个既有平台的独立性证明。

**P5b**：同一八种集合检查实际嵌入／交付资源、前端传递 import、Skill／帮助／许可证、辅助程序和 manifest，实际制作归档并在隔离根运行安装 smoke，不能只比较逻辑清单。包档位与平台集合正交：core／standard 分别验证宿主依赖与随包供应，full 复用解析但保留自身发行门槛；不要求把八种集合与全部档位／OS／授权模式做无差别笛卡尔积。既有正式目标与受影响的依赖供应差异按原发布门槛验证，证据需注明平台集合、档位和目标；八种集合的某一目标通过不自动声明全部正式目标已通过。

只有实际验证的产物进入发行清单。八种集合证明当前三平台选择完整，不对任意第三方组合、未来能力拆分或独立历史产品作保证；体积和启动速度以实测报告。

### 8.3 P5a 的 Build SDK 与打包对接要求

2026-12-02 实施前复核：Gordis Build 的 `Request`／`Adapter` 当时无构建 flags 参数；`nativeEnvironment` 固定当前宿主 GOOS／GOARCH、`CGO_ENABLED=0` 并清空 GOFLAGS，编译使用固定 `go build -mod=readonly -trimpath`，随后执行候选程序验证。后续 **P5a.1a 已交付 `LinkerVariables` 及固定可获取版本**，见[实施记录](implementation/architecture/gordis-build-linker-sdk.zh.md)。TeamX 的源码盘点仍固定查询 `cmd/teamx`、`tools/gitlab`、`tools/scion`，打包仍按 `bundle-files.json` 重新编译。因此“生成入口”和“原流水线接纳该产物”必须分别交付，不能假设环境变量会自动接通两者。

| 接缝 | 选定方向与验收责任 |
| --- | --- |
| 构建器边界 | TeamX 适配负责配方、入口生成和候选检查；Gordis Build 负责解析、编译、记录和交付。构建命令使用独立 Go module，不把 Build 或 Gordis Host／Scope 加入产品运行依赖；固定可获取版本，另验不依赖相邻 checkout 的发行解析。相邻 README 的“尚未发布”说明不能当成已解决的发行依赖 |
| 版本元数据 | 优先为 Build 补最小、受控且进入构建记录的链接参数支持，沿用原 `-ldflags -X` 及 `distributionVersion`／`distributionCommit`／`distributionDirty`，不先新增运行时 setter 或第二份版本来源。参数按进程 argv 传递并验证取值，不通过 GOFLAGS 或 shell 拼接绕过。该 SDK 增量须先单独验证并固定版本，不能在 TeamX 复制编译引擎；若不能以窄改动实现，则停在 P5a.1 重新限定方案，不自动扩大为通用构建钩子 |
| 元数据语义 | 版本不仅用于 `--version`，还参与现有多用户部署等准入判断。最小候选与最终包都核对版本／提交／dirty，覆盖开发和发行取值及原门槛，不以生成 main 自身的 VCS 信息代替 TeamX 来源 |
| 原生构建 | 继续使用现有目标的原生 runner；保留 Go 版本核验、取消／超时、离线设置和发行环境限制，不新增跨平台编译或缩减支持目标。候选用 `extensions check` 做零业务资源装配检查，依赖／帮助／启动及业务证据仍分别验证 |
| 真实输入盘点 | 按生成入口、所选辅助程序、实际 Go／embed 输入及扩展模块盘点，关联生成源码、解析版本、配方摘要、输入摘要和二进制摘要。SDK 记录与发行 manifest 各保留其责任，以摘要关联，不合并成新的运行时配置系统 |
| 打包接纳 | `scripts/package.mjs` 接纳 Build 的确切二进制及记录，并验证目标、来源、组合和摘要；移除该路径对原固定入口的重复编译。辅助程序按同一解析结果构建；继续复用原下载、缓存、签名、归档和安装，不保留两条可分歧的发行构建路径 |
| 签名后的身份 | 保存 Build 交付时的编译摘要、签名后的包内摘要与最终归档摘要及其关联；不要求签名修改后的字节仍等于编译摘要，也不能用签名后的文件反写原 Build 记录 |

P5a.1–P5a.3 的批次与停止点见第 9.6 节。P5a 只交付代码构建与原流水线接纳，不将未完成的资源／安装／旧数据校验计作可发行裁剪包。

### 8.4 配方、组合身份与交付校验（P5a／P5b，配方合同、依赖供应及交付消费者已实施）

P5a.1 已完成下述最小配方、组合及关联字段合同，见[字段、身份算法和使用说明](../build/README.zh.md)。`composition` 版本为 1；`manifest-link.json` 关联规范化 `recipe.json`、SDK `record.json` 及编译 binary 的 SHA-256，保留 profile／channel／target 与实际元数据。P5a.3 已接通原发行 manifest 和所选 Go 辅助程序计划，P5b.1 已接通依赖供应、交付消费者及安装／升级／恢复组合边界，见[消费者记录](implementation/architecture/teamx-delivery-consumers.zh.md)；普通默认配方保留 `legacy-full/v1`；P5b.3b 新增显式 `resource_variant: "selected/v1"`，按相同平台集合自动生成隔离资源并接入打包盘点，见[所选资源记录](implementation/architecture/teamx-selected-resources.zh.md)。资源变体进入组合身份，未知值拒绝；自定义 selected/v1 归档及本机安装联合出口已由 P5b.4 完成，见[联合交付记录](implementation/architecture/teamx-delivery-closure.zh.md)。

配方在构建侧解析一次，形成不可变结果。只记录本轮实际消费者需要的扩展包及固定版本、平台集合、包档位与依赖供应方式、元数据、辅助程序和资源归属；不维护运行时能力副本，不在贡献内复制依赖下载版本。默认平台集合仍为三平台，`core` 仍允许所选平台依赖宿主 CLI；所选能力、依赖供应与部署授权三个维度保持独立。

| 事项 | 具体规则 |
| --- | --- |
| 组合身份 | 对规范化扩展入口、平台／能力及资源变体生成稳定组合标识，拒绝重复／冲突；固定模块版本、TeamX 提交及工具链进入配方／构建摘要，版本更新本身不算跨组合，否则无法执行同组合升级。不把临时路径、凭据、时间或 map 遍历顺序加入组合标识。构建缓存核对真实输入／生成器和工具链，依赖缓存按实际供应集合计算；包档位本身不能代替这些选择 |
| 命名与碰撞 | 默认正式包保留既有名称；自定义组合使用带稳定组合标识的独立名称、输出锁和证据路径。当前 `teamx-${version}-${target}-${profile}` 不能区分同版本／目标／档位的不同平台集合，必须在接纳自定义包前解决 |
| 配方与 manifest | 在既有可扩展 manifest 中增加带版本的组合描述和关联摘要，核对实际 `extensions check`、辅助程序及资源；最终字段在 P5a.1 固定。旧 manifest 按原全集规则解释，未知描述版本拒绝。只保留有明确消费者的兼容分支，不为新组合复用旧全集含义 |
| 依赖与校验 | 由所选平台贡献及档位供应规则推导期望依赖，继续从原依赖锁取版本／来源。`checkManifestProfile`、`checkBinaries`、smoke、doctor 和服务归档校验必须消费同一合同的投影，验证缺项、额外项及摘要，不能仅相信 manifest 自报或删掉必需检查。doctor 不探测未选平台程序；所选平台依赖宿主时保留按需准入及缺失／补齐提示，编入能力不等于要求服务启动前安装所有平台工具。原默认包的漏包检测仍需通过反例证明 |
| 缓存 | `preparePackageDependencies` 及 CI 缓存纳入实际依赖供应集合和对应输入；不同平台集合不得借同一 profile 混用整份依赖缓存。实际依赖相同的组合允许复用，原下载缓存及校验机制继续使用，不新增另一套缓存服务 |
| 安装与升级 | 组合信息随归档验证、安装记录及原升级／恢复路径传递；同组合升级核对旧配置、绑定、codec 和未结操作能力。组合记录和拒绝规则在 P5b.1b 实现并局部验收，P5b.4 负责真实归档联合验证。跨组合替换本轮默认明确拒绝，除非另有显式授权及专项兼容验收；不能静默补回全集或丢弃旧能力。旧包缺组合描述时按原全集处理，`service upgrade` 的在线默认渠道仍服务原默认组合，自定义组合优先使用精确离线归档，不新增全部组合的在线分发渠道 |

安装范围沿用现有产品约束，不因八组合验收顺带增加 core 常驻服务安装或所有组合自动升级能力。core 验包及隔离 init／启动验证宿主依赖语义，standard 覆盖原安装路径；需要扩大的入口另行声明。旧安装器／CLI 的固定程序检查不会因新 manifest 自动更新：裁剪归档须使用支持新合同的安装入口，既有实例需要时先经默认全集过渡版本；不放宽旧校验或承诺任意旧客户端直接接受新组合。manifest 描述的是静态交付事实，运行时业务继续以已编入 Catalog、原配置和授权 owner 判断能力与准入。

### 8.5 前端边界与实际资源编译（P5b.2／3 已完成）

当前平台卡片／消息及三平台设置已接入同一静态贡献装配点，P5b.2a／2b／2c 已闭合。专属表单、聊天／项目／仓库选择、样式及挂载／清理归各平台，未选时不提供专属设置 DOM，见[Scion 前端记录](implementation/architecture/platform-scion-settings.zh.md)、[GitLab 前端记录](implementation/architecture/platform-gitlab-settings.zh.md)及[飞书与共享结案记录](implementation/architecture/platform-lark-settings.zh.md)。`application.mjs` 不再直接构造平台连接；`connections.mjs`／`notifications.mjs` 保留共享协调，经可选平台方法处理专属控件。`internal/web/embed.go` 已由显式清单生成；保存于源码的默认生成物嵌入全集，P5b.3b 的 `selected/v1` 配方从同一平台集合生成专属 HTML 模块、静态 JS 装配、CSS 引用及准确 embed。八组合真实资源排除已验收，完整归档／安装已在 P5b.4 通过本机联合验收，见[记录](implementation/architecture/teamx-delivery-closure.zh.md)。

1. **先收敛自然边界。** 平台持有自己的连接表单、通知设置、专用 DOM／样式及挂载／清理入口；外层装配按同一平台集合选择贡献。共享导航、弹窗、消息协调器和作用域 reset／dispose 继续复用，不引入通用表单 DSL、第二套前端能力 registry 或动态插件加载器。逐平台迁出混合模块并复验默认全集；允许无平台选择不提供平台 DOM，共享挂载不得访问缺失节点。共用样式、图标和真正跨平台的授权控件可保留并明确归属，不要求清除所有品牌字符串。
2. **再生成真实编译输入。** 默认采用构建侧的隔离源码视图：从精确版本或提交的受控源码导出可编译输入，以明确片段和固定规则生成前端装配入口、所选 HTML／CSS／模块树及准确的 embed 声明，保留业务 Go 源码不变，再交给同一 Build 流程。不按品牌做全文删改，不建立任意源码改写引擎。默认生成物随源码保存并校验与同一规则一致，普通默认源码构建继续可用。不得修改日常 checkout／模块缓存，也不直接复制包含凭据或运行数据的整棵工作树；Go `-overlay` 不能覆盖模块缓存中的文件，不将它当成现成的无成本替代方案。
3. **保留派生输入证据。** 上游版本／提交、原输入摘要、资源生成器版本／规则、变换清单和最终 Go／embed 输入摘要关联到同一组合。隔离视图如通过显式本地映射交给 SDK，必须如实保留其本地映射事实，并证明它仅由固定源与确定性变换产生；不把派生源码冒充未改动的已发布模块，也不允许任意开发 replace 混入发行。原 manifest 源码盘点改为核对原输入及派生输入各自的来源，不能继续只对照日常 checkout 的同名文件。
4. **验证字节和行为。** 检查传递 JS import、CSS 引用、HTML 资源与实际 embed 文件及内容；服务期过滤 FS、隐藏 DOM、模块未注册都不证明未嵌入。沿用平台拥有的 Skill／主题／help embed，实测未选平台专属资源不进入所声明产物。共享 Web／DSH／Node／SRT 资源按真实消费者保留，不能裁掉共享依赖来追求表面体积；独立模块与共享模块的归属写入验收记录。

**P5b.3a 已完成**，见[隔离资源机制与实际候选证据](implementation/architecture/teamx-build-resources.zh.md)。现有 Build 可显式选择隔离视图，只导出真实编译／规则输入；默认生成 embed 已保存并与旧全集对照。默认和一个旧通配符下新增未归属资源的受控样本通过同一 SDK／候选检查，原／派生摘要和本地映射分别保存。3a 当时只生成 embed 声明；后续 **P5b.3b 已完成**，见[所选资源记录](implementation/architecture/teamx-selected-resources.zh.md)：八组合及两组外部工具的实际编译／字节／HTTP／Chromium／Skill 与打包接纳通过，默认与普通编译输入完全一致，原／派生输入分别盘点。legacy v1 机制预验仍不进入打包，selected/v1 的 v2 派生记录已接纳。

隔离源码视图是资源编译方案，不是新的发行器或运行时插件机制。P5a.2 完成后即可执行 P5b.3a 的小规模机制预验，最迟在 P5b.2 前通过：仅用已独立资源验证默认与一个受控差异样本的隔离生成、实际 embed 变化、Build 输入记录和候选检查，不依赖三平台前端全部拆完，不宣称完整平台资源排除。P5b.2 完成后，P5b.3b 再验证完整默认／排除组合及全部八组合。若需要复制业务实现、重写 SDK 源码解析或增加运行期可变资源 owner，则停止扩大资源编译范围，重新限定机制；预验失败不阻挡 P5a.3 的纯代码／默认包交付。只读历史 codec／展示若必须保留被排除平台实现，应另列受限组合，不能混入“完全排除该平台”的八组合出口。

### 8.6 复杂度边界与成本判定

P5a 预计中等复杂度，集中于构建合同与打包接纳；P5b 预计中高，主要成本是混合前端拆分及交付消费者联动。这是当前源码下的工程判断，不是耗时或缩包收益承诺。实施按第 9.6 节逐批验收，允许在 P5a 或 P5b 的已验收批次停止，停止时保留未闭合的资源／产品包声明。

- **领域核心不扩责。** 账号／OAuth writer 与 lease、Room／Member／Inbox、通知 pending／正式收件后确认、输入 Seq／消费／回执、动作 unknown、Workspace 与关闭结清保持原 owner。若需迁移这些 owner、持久协议或新增可变状态副本，另定准备单元，不将其计入 P5 打包适配。
- **生产改动限于有消费者的接缝。** 允许调整静态前端装配和 manifest／doctor／安装校验，复用现有缺能力保护；不让业务按 core／standard／full 分支执行，不新增全能 Host、运行时 Profile、资源热切换或平台权限镜像。组合描述不参与 Session 的第二套授权或恢复决策。
- **权威不重复。** 配方拥有选择与供应方式，依赖锁拥有版本／来源，原 Catalog 拥有编入能力，原业务 owner 拥有运行状态，manifest 与 Build 记录保存可核对的投影。Go／JS 或构建侧／运行侧需要同一规则时生成窄的静态描述或固定序列化合同，不各自维护平台全集表。
- **交付机制复用。** 不重写下载、缓存、签名、归档、备份和部署；不要求 P3、第二 Agent、存储、认证、Computer 或 Git 全部插件化。新平台完整账号／授权／UI 的共用扩展接点由后续 P6 单独补齐，原生协议和真实功能归对应平台任务，不由 P5 顺带解决。
- **验收按变化扩展。** 八组合完整验证平台选择，core／standard 验证实际供应差异，full 保留原门槛；正式目标按原发布要求及受影响差异验证，不机械展开所有 OS／档位／授权模式的笛卡尔积。复用 P2r.2 保存链与结清证据，新增资源浏览器、漏包／错包、安装与升级边界测试；不以 fixture 结果代替真实平台／模型验收。

每批记录替换的固定列表／旁路、保留的共用机制、改动消费者与实际产物证据。若只增加适配层却不能删除对应重复路径，或将小规模资源选择扩展成长期框架，先缩小该批。缩包、构建耗时和启动变化以可比产物实测，不作为新增框架的预设收益。

## 9. 推荐实施单元与依赖

保留 P0–P5 的职责编号及技术合同，P2r 分为指引／展示与应用依赖两个里程碑，再按第 9.1.1 节细分实施单元。扩展路线内部的推荐顺序见第 9.1 节，空间发布里程碑仍见[空间方案第 11.2 节](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#112-唯一联合实施顺序)，不互设完成前置。每项记录具体入口、可变状态、唯一 owner、合同、关闭／恢复、清理及停止点。生产文件与类型按长期职责命名。

### 9.0 历史源码复核（2026-11-21）

以下保留当时事实，不能据此重新开展已完成的单元。复核基准为 HEAD `9025d94` 加当时工作树，包括未提交的 GitLab 图文注册、动作投影和测试调整；不是仅复核提交代码。P0 证据保留，不覆盖其哈希。**当时推荐 P1a → P1b → P2n → P2t，现已完成；后续按空间方案的当前进度及联合顺序推进。** 每项开工记录实际提交／相关 diff 并核对受影响调用点；只有 owner、同步或证明合同改变时才重审该项进入条件。

| 单元 | 当前判断 | 本次明确的调整 |
| --- | --- | --- |
| P1a | 方向与优先级保持。通用目录和产品入口仍传递依赖全部内置 Provider，来源参数仍列举具体实现 | 保存最新图文 schema、codec／通知投影及工具单能力场景；拆专用构造参数不顺带迁通知准入 owner。描述仍零启动，绑定后的来源 ID／schema 等一致性仍须核验 |
| P1b | 方向保持。正常入口仍为 `cmd/teamx → internal/room.Run`，尚无外部作者启动合同 | 先用本地、无平台账号／Workspace 的最小工具验证公开装配；独立工具贡献不强塞进要求 Provider 身份的现有 Definition，成员绑定和授权仍保留。保留 CLI 请求文件／stdin、帮助和 Skill 行为；纯 Compose 检查不得构造 manager 或启动后台资源 |
| P2n | 原 notification Host、来源 owner 与收件合同仍可复用 | 保留飞书 SearchSource、账号／配置版本及回流分类：本人自聊排除、群内本人消息含图文仍为 context_only；保留已保存图片读取和历史 codec，不因抽工厂建立第二份目录、预算或来源进度 |
| P2t | 调用族边界保持，但 actions 已包含正式图文，验收基线须扩大 | 连同当前 Agent 投影／字段诊断、Room 原图源保护、上传权限观察、最终动作复核与回执恢复一起接入；图片和动作账本 owner 留原处。不以迁出 CLI／HTTP 分发就判定整条执行生命周期完成 |

图文与测试变更的依据见[飞书正式开放](implementation/lark-image-send-s4.zh.md)、[飞书 Agent 合同](implementation/lark-image-send-agent-simplification.zh.md)、[GitLab 正式开放](implementation/gitlab-image-send-s3.zh.md)、[Room 附件读取](implementation/room-image-attachments-reading.zh.md)和[当前测试约定](testing.zh.md)。记录中的真实验收只支持各自准确范围，不表示本次重新执行了真实平台、模型或浏览器验收，也不表示日常服务已采用这些源码。

测试分层与夹具已调整，后续按当前测试名／标签选择局部模块测试及受影响 integration／race。**当前 Room 包完整测试及全仓回归较慢，默认仅跑相关测试，不因子单元或阶段结束自动扩大为整包／全仓回归**；仅在影响范围或明确验收出口确有需要时扩大并说明原因，统一遵循[空间方案第 11.1 节的实施备注](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#111-需要专门覆盖的反例)。完整 integration 已包含 core，不重复顺序运行两套全仓基线。沿用现有并发／超时上限，诊断性长跑另列，不能把单次诊断通过当作默认预算达标。P0 的飞书组件积压超时和当时用例清单仅作历史证据，不能不经复验直接沿用为当前失败或已修复。

本次实际复核：`go list` 确认 `app/platforms` 与 `cmd/teamx` 仍包含 GitLab／飞书／Scion 依赖；`go test ./internal/app/platforms ./internal/architecture -count=1` 通过。Room 的选定 integration 命令以 2 分钟上限通过（包耗时 72.446 秒），覆盖 Agent 动作合同、过期代际 help／执行差异、图文最终检查／账本失败释放／字段诊断、Room 图片动作上下文、搜索投递、双 Provider 重载和无账号工具。只证明这组当前本地合同；未重跑 P0、完整回归、race、真实模型／平台或浏览器，也未开始 P1–P5 实现。

### 9.0.1 历史源码复核（2026-11-28）

开工对照为 `a23316b` 加工作树，后续补核 `8f35840` 的动态平台身份提示；交互卡片最初按工作树／暂存区复核，期间已提交为 `c646917`，收尾已核对提交范围。当前对照为 `c646917` 加相关工作树，仍不宣称是该提交的隔离快照。此次只更新方案；以下代码位置是开工核对入口，不冻结文件名、测试名或其后续工作树变化。

| 现状 | 接缝与后续归属 |
| --- | --- |
| 公共目录和通知内核已有隔离，各平台底层实现不互相编排 | 保留已有合同与 owner，不重做 P1／P2n／P2t |
| `platform_notifications.go` 通用准入仍处理 GitLab 配置；`platform_notification_bindings.go` 提供三个内置来源专用依赖 | P2r.2 将原生规则归入适配，核心保留 Room／成员及持久接收门槛 |
| `tools_builtin.go` 的 Read／FetchDocument 实际调用飞书；`tools.go` 处理 Scion 专用准备及托管 GitLab 策略 | P2r.2 区分平台运行适配与部署能力策略，不只给方法改通用名字 |
| `platform_references.go`、`notification_images.go` 等仍含平台运行装配、提交校验与原生解析 | P2r.2 补齐所选 Provider 的引用、图片、投影及升级依赖，不把静态 Catalog 当作全部运行能力 |
| 共享 assistant／agent guide、platforms／usage Skill、CLI help、tools Agent view 和首页引导包含固定平台知识 | P2r.1 接入实际指引贡献；`skills.go` 的全集 embed 和 GitLab topic 特判由 P2r.1／P5b 分别处理有效内容与物理资源 |
| usage 仍称 Scion 无通知采集器，而已有 `workitems`；外部 `platform.Tool` 尚无 Skill 资源贡献 | P2r.1 首项修正文案漂移并用外部作者闭环验证，不将旧场景测试通过等同于事实一致 |
| `8f35840` 新增 `platform_identity_context.go` 和按需身份映射供给，显示名仍枚举平台 | P2r.1 区分动态身份事实与静态能力指引；保留映射验证、完整替换和失败重供合同，仅按贡献收敛显示知识 |
| `c646917` 的 K2 已形成平台卡片工厂、共享协调器、视图规范化及授权模块；`application.mjs` 仍显式导入并注册三平台 | P2r.1 复用已有前端边界并接入有效能力选择，P5b 再验证模块／资源物理排除，不重复 K2 |
| `c646917` 的 K3 已分离连接／选择的平台处理器、公共生命周期与账号准入，平台文件生成原生结果摘要 | P2r.2 复用已有操作边界；仍需处理固定分派、共用结构的原生类型及跨包依赖，不以同包分文件宣称可裁剪 |
| SpaceRuntime、认证、SRT 与打包已有实现；根模块没有 Gordis 依赖、没有选择性生成入口 | 复用现有成果，P3／P5 独立记账；P4b 不重复已有后端证据 |

前序同日审阅中公共合同／目录／适配／架构定向测试、公开工具与通知启动验收、DSH 工厂进程及限定核心平台规则检查通过；内置目录仍有把 Scion 视为纯工具的过时断言。这些是当时工作树的局部证据，不能替代 `a23316b` 的完整验收或新 P 单元测试。此次编辑没有重跑业务、真实平台／模型／浏览器验收；开工先核对相关差异，不将暂态编译问题或历史失败直接定为当前缺陷。

### 9.0.2 11 月 28 日后续增量的复用与剩余边界

[交互卡片方案](CONVERSATION-INTERACTION-CARDS-REFACTOR-PLAN.zh.md)及其[实施记录](implementation/conversation-interaction-cards.zh.md)已记录 K1／K2／K3 的代码与定向本地证据；本次先核对实际暂存代码，再核对其提交 `c646917`；已拆分的生产代码与该提交一致，未将其他仍在修改的测试文件计作其成果。已有呈现／处理器边界作为 P2r 的准备成果复用，不重做对应拆分，也不新增必须先跑完该方案全量回归的前置。其整体本地回归未全通过、真实平台／模型专项未复验的限制继续保留；文档所列测试不能替代当前源码快照复验，后续只补相关变化或未解决缺口。

- **前端已分离，选择尚未贯通。** `platform-interactions.mjs` 接收工厂，平台卡片互不导入；`application.mjs` 仍选入三平台。`interaction-view.mjs` 仅在读取边界把旧空 provider 选择解释为飞书。P2r.1 接通所选能力与现有工厂／入口，保留未知种类只读提示和原兼容语义；P5b 另查 JS 传递 import 与 `assets/features/interaction-cards/*.mjs` 的 embed，不把工厂未注册等同于资源未进入产物。
- **后端已按职责整理，依赖仍在 Room 内。** 飞书连接已移入 `platform_connect_lark.go`，选择的原生校验／查询／核验分在三个平台文件；`platform_selection_lifecycle.go` 共用版本重查、终态提交，`platform_member_accounts.go` 承接原公共账号准入。`platform_connect.go`、`platform_selection_handlers.go`、`platform_operation_summary.go` 仍固定分派，公共选择结构仍引用原生 Chat／Project／Repository／Filter 类型。P2r.2 处理这些剩余装配和 Go 类型依赖，不再把平台流程拆文件列成待办。
- **结果协议与指引分别迁移。** 平台负责准确业务摘要，核心负责保存、冻结和原交付；现有 JSON／CLI／HTTP、旧记录与 `ResultRef` 保持。后续提取能力不能因统一命名丢失取消期间已发生效果、远端返回后重查、并发胜出回执及保存后才唤醒的语义，也不能将展示摘要当作新授权或业务已完成。
- **主路线与阶段状态保持。** Skill 的公开作者入口、共享内容随选择、产品实现依赖、Gordis 接入和资源裁剪未由 K1／K2／K3 完成；其中 Skill／help 后由 P2r.1a 闭合。此处为 1c 实施前的复核结论；当前下一单元为 P2r.2a，P3／P4b 的可选地位不变。

### 9.0.3 当前源码复核（2026-11-30）

当前对照为 HEAD `3644910` 加工作树，包括本方案原有未提交调整；不是隔离提交快照。本轮只修改本方案。仓库历史重写后，第 9.0.1、9.0.2 节及其他历史段落中的 `a23316b`、`c646917`、`a362caf` 等旧哈希在当前对象库已无法解析，保留其原始证据身份，不把新提交静默替换为同一验收快照。后续开工以当前代码位置、HEAD 及相关 diff 重新固定范围，必要时从私有历史记录核对映射。

| 当前核验结果 | 对方案的影响 |
| --- | --- |
| `cmd/teamx` 仍经 Compose → boot.Run；真实产品依赖仍含 GitLab／飞书／Scion 实现，通用目录已隔离 | 保持 P1／P2n／P2t 已完成、代表 Provider 的 P2r.2 待完成，不以 Catalog 隔离代替产品裁剪 |
| `platform.Tool` 仍只有工具基本声明，Skill 全集 embed、GitLab topic 特判和 usage 中 Scion 无采集器的旧文案仍在；前端仍固定装配三平台卡片 | 此项是 1a 实施前的复核快照；Skill／主题／help 后由 1a 闭合，固定指南／usage、能力摘要与接入选择后由 1b 闭合；1c 消息展示及 P5b 字节排除仍待实施 |
| `builtin/platforms/catalog_test.go` 已断言 Scion `workitems`／codec；`selectionHandler` 已改为函数内 switch 分派 | 前次过时断言和初始化循环不再列为当前阻塞；固定平台分派及共用原生类型依赖仍归 P2r.2，不宣称已可裁剪 |
| Session 兼容、旧身份适配退场、执行恢复与启动前失败结清已有后续实现 | 按第 7.1、7.2 节复用，P2r.1b／P3／P4b 仅补受影响的兼容与结清验证，不恢复旧维护路径 |
| 根模块仍无 Gordis 依赖、没有选择性生成入口；相邻 Build 模块路径及编译接口与原概述有差异 | 修正第 8 节模块路径，按第 8.3 节具体化元数据／构建记录／manifest 对接；P3／P5 状态不变 |

本次审阅已执行：`go test ./extension ./agent ./builtin/platforms/... ./internal/app/extensions ./internal/app/platforms ./internal/architecture -count=1 -timeout=120s` 通过；boot 的 `TestStaticCheckKeepsEmptySelectionAndStartsNoServices`、`TestRootHelpUsesSelectedComposition`、`TestExternalModuleLocalToolThroughPublicStartup` 和 `TestExternalModuleNotificationThroughPublicStartup` 以 integration 标签、120 秒包级上限通过。`go list -deps` 另核对了通用目录及真实入口的不同依赖边界。

以上只证明本次定向本地合同，不代表全仓、race、真实模型／平台、浏览器、发行包或部署验收；本文编辑后仅做文档校验，不重复未受影响的业务测试。历史专项的完整回归限制保留，不因本次局部通过一并关闭。

### 9.0.4 P2r.1 完成后的当前源码复核（2026-12-01）

对照 HEAD `3499ae7` 加既有工作树；P2r.1 的消息展示已由 `519cba1` 提交，后续指引调整已在当前 HEAD。此次只细化本方案，不实施 P2r.2、不修改其他工作树内容。

| 当前证据 | 设计结论 |
| --- | --- |
| `go list -deps`：通用 `internal/app/platforms` 不含具体 Provider，`internal/room` 与 `cmd/teamx` 仍包含飞书／GitLab／Scion 应用或原生实现 | P2r.1 不等于应用依赖隔离；P2r.2 仍有必要，最后用实际公开产品入口证明排除飞书 |
| Room 中 37 个生产 Go 文件直接导入飞书原生包或应用适配；另有不直接导入而通过字段访问客户端的文件 | 数量只是排查快照，不是完成指标；按 6.4 各操作归属清除固定装配和传递依赖 |
| `spaceFactories.platformClients`、Space 启动和 `configureLarkRuntime` 无条件绑定具体客户端；账号、通知、工具和附件共用该客户端 | 选择必须到达实际运行资源构造；保持原队列、程序／凭据根、Space 隔离和关闭协议，不为每个适配另建客户端 |
| 选择 handler 接收 manager；连接记录含 PermissionCheck，成员／onboarding 含 Config，Agent 工具发现含原生 Capability；通知更新按 State 类型分派 | 只移动方法不够；原生结构和各消费者随所属操作迁移，不能全部留给 2d |
| P2n 的同步 RuntimeHost 与 worker StepHost、P2t 的内外 Call／ImageLease／DispatchCheck、所选 Store codec 均已有实现 | 复用真实协议；新增的只是尚缺的运行绑定、原生解释及其跨包合同，不增加第二个 owner 或运行框架 |

本节首轮复核已执行 `go test ./internal/app/platforms ./internal/app/builtinplatforms/lark ./internal/architecture -count=1 -timeout=90s` 并通过；另以 integration 标签、120 秒包级上限执行以下六个 Room 用例，包耗时 6.942 秒，通过：

- `TestSelectedCatalogReachesManagerStandaloneAndOfflineProjection`
- `TestEmptyCatalogDoesNotAcquireBuiltinCapabilities`
- `TestPlatformSelectionGroupCandidatesRecheckDraftAfterNativeRead`
- `TestLarkDocumentToolRejectsUnboundMembersAndRevokesInFlightRead`
- `TestLarkAuthorizationRejectsRevisionChangeDuringOAuth`
- `TestInputUpgradeUsesSelectedCodecAndCanResumeAfterMissingCapability`

这些证明现有可复用边界的局部基线，不能验证尚未实施的设计。本节首版曾细分 13 个操作单；本轮按“自然共用机制共享、平台流程各自保留”合并为第 6.4 节的自然批次，取消预设统一运行层和必须保持全部旧字段的约束。当前代码仍为上述基准，本轮只复核相关调用并做文档结构／链接／差异检查，没有重跑上述业务测试，也未新增全仓、race、真实平台／模型／浏览器、发行或部署证据。共享文件开工仍按当时 HEAD／diff 核对。

### 9.0.5 三平台目标与开工前代码接点复核（2026-12-01）

本节保留开工前快照。后续 2a.1 Scion／GitLab 实施已更新第 6.4、9.1、10 节；下表不是实施后状态。本次按用户明确的“三个平台都要解耦”调整目标；对照 `3499ae7` 加已有飞书 2a.1 工作树。第 9.0.1–9.0.4 节仍是当时快照，其中“代表 Provider”或“下一批次”的历史描述不覆盖当前范围；当前设计／次序以第 6.4、8.2、9.1 和 10 节为准。

| 当前源码事实 | 本次设计处理 |
| --- | --- |
| 飞书声明已有 Connection.Bind／Start，核验／发现／权限／复用消费同一对象；Room 仍有原生客户端过渡引用 | 保留 2a.1（飞书）证据，按最后一个消费者迁出时删除引用；不标成三平台整批完成 |
| Scion 定义未提供连接 Bind；`platform.go` 仍特判，`verifyScionProfile`／`scionProgram`／auth 直接调用原生实现 | 在 2a.1／2a.3 明确迁移核验、程序／凭据和登录退出，2c 复用同一执行准备 |
| GitLab 连接定义未接所选运行绑定；已有应用 Source／Use，但配置／服务入口、OAuth／API 解释和部分原生依赖仍在 Room | 2a.1 接应用／账号观察，2a.3 接原生授权／刷新／撤销与管理入口；保留原 lease／flight／grant owner，不强套 CLIProfile |
| 三平台通知 bindings 固定导入；`loadPlatformNotificationsLocked` 仍调用 GitLab 加载，GitLab 统一配置与两个来源、Scion 执行／恢复仍有 Room 接点 | 2b 全覆盖各来源的配置／加载／恢复，未选平台不执行相应加载或注册 |
| reference maps 固定 GitLab／飞书；tools／program 和 Workspace 存在 GitLab／Scion 原生准备；共享输入及附件有平台解释 | 2c 按已有能力收敛执行／动作／Workspace，2d 负责本地保存解释；用逐项排除和空选择查传递依赖 |

本轮只进行源码定位和文档／链接／差异校验，不新增业务、race、真实平台／模型／浏览器或发布验收证据，也未继续实施任何平台切片。

### 9.1 单元状态、推荐主路线与停止点

| 单元 | 状态及结果边界 | 技术依赖 |
| --- | --- | --- |
| P0／P1a／P1b | 已完成基线、公共目录与工厂解耦、外部工具正常装配；保留原记录，不重复实施 | 已验收的原 R 合同与公开入口 |
| P2n／P2t | 已完成所选飞书来源／调用族运行绑定及原授权／结清保持，尚非全 Provider 可选 | P1b、原通知／Calls／动作 owner 合同 |
| P4a | 已完成 DSH 工厂与宿主合同；不表示全部 DSH 服务已由 Gordis 管理 | 原 R5b.1 及实际后端生命周期 |
| P2r.1 | 已完成里程碑；1a 指引读取、1b Agent／接入与 1c 消息展示已验收 | 已有 P1b／P2n／P2t；不等待 P3 或产品依赖全部隔离 |
| P2r.2 | 三平台里程碑已完成；2a–2d 行为、2e.1 GitLab／2e.2 Scion／2e.3 飞书编译边界及 2e.4 八组合完整联合出口均已闭合，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md) | 已有运行合同与 P2r.1；逐平台独立验收，同一接缝顺序修改；最终八种集合联合出口 |
| P5a | P5a.1a／1b 已完成，见[配方记录](implementation/architecture/teamx-build-recipe.zh.md)；P5a.2 八组合及外部工具／Skill 构建已完成，见[矩阵记录](implementation/architecture/teamx-build-matrix.zh.md)；P5a.3 已完成默认包的[原流水线接纳](implementation/architecture/teamx-build-packaging.zh.md)，P5a 代码构建闭环成立；资源／裁剪安装包留 P5b | P1b、对应 P2r.1／P2r.2；仅实际使用 Gordis 服务的组合要求其 P3 |
| P5b | 1a／1b 依赖供应、交付消费者与升级边界、3a 资源机制预验及 2a Scion／2b GitLab／2c 飞书前端与共享接点已完成，P5b.2 闭合；P5b.3b 资源生成与八组合排除已完成；P5b.4 本机联合出口已完成，见[联合交付记录](implementation/architecture/teamx-delivery-closure.zh.md)；Linux amd64 实际部署 standard／SRT 组合的关键差异功能补验已完成，见[Linux 记录](implementation/architecture/teamx-delivery-linux.zh.md)；其他正式目标保留原发布门槛；P5b.3a 机制预验前置到 P5b.2 之前 | 完整出口要求 P5a；3a 预验仅需 P5a.2，不阻挡 P5a 交付；不重做 S5.0，不要求其他差异同时插件化 |
| P6 | P6a／P6b／P6c 已完成，见[工具](implementation/architecture/platform-account-extension.zh.md)、[通知](implementation/architecture/platform-notification-extension.zh.md)及[独立作者／交付记录](implementation/architecture/platform-author-delivery-extension.zh.md)。受控第四平台的公开声明、正常产品入口、默认／选择／资源与代表归档闭合；真实 Gmail 未实施 | 复用 P2r／P5 和原业务 owner；归档限已验目标／档位，其他正式目标和原生平台保留独立门槛 |
| P3 | 可选、未实施；先证明有实际生命周期简化收益 | 原关闭协议及空间作用域明确，满足空间方案第 11.6 节；不是 P2r／普通 P5 前置 |
| P4b | 未整体完成；随第二后端需求补能力归属与受影响端到端缺口 | P4a；复用后续 SRT、恢复等有效证据，不依赖 P3／P5 |

平台／后端各自验收并保留当前完整功能。共享装配点发生冲突时顺序实施，不据此并行修改同一 owner；单服务 P3 通过也不能宣称所有实现已可裁剪。

**P6a／P6b／P6c 已完成；后续可按独立方案进入 Gmail 等真实平台。** P5 在现有记录覆盖的目标上已闭合，其他发布目标仍独立补验；Gmail G0 可在纯核验范围先行，其结果用于校准原生接口，不替代 P6 的受控接入出口。P6 不要求顺便完成会话卡片中所有旧平台向导或统一不同平台的认证协议。

**粒度判定：** 既有四项作为成果里程碑仍合适，直接作为四个实施／PR 范围过粗。下表保留成果分组；1a／1b／1c 已完成，不重新实施。P2r.2 在第 6.4 节按自然边界分为账号核验、选择、连接授权、通知应用、读取、动作、附件、普通离线和必要转换批次，内部可小步提交；不再把共用同一资源／绑定的细项强制拆成各自一层接口，也不把多个平台的业务强行合并。保持原完整提交／取消／恢复协议，验收实际依赖减少。

#### 9.1.1 推荐实施单元、依赖与出口

| 单元 | 一次交付的完整行为 | 实际前置 | 完成出口及停止点 |
| --- | --- | --- | --- |
| **P2r.1a：Skill／help 贡献闭环（已完成）** | 工具／平台指引经公开声明进入 Catalog，正常 Skill、主题、专用 help 与 tools Workflow 按选择读取；迁内置正文和 GitLab 受限说明，贯通外部工具作者样例 | 已有 P1b／P2n／P2t；不要求前端消息或全部 Go 依赖隔离 | 默认、空选择及不选飞书的资源读取正确，准确入口与受限说明保持，外部 module 可贡献并实际读取；未知主题／未选资源明确拒绝。此时固定 Agent 指南／UI 可仍保留待迁部分，只声明 1a |
| **P2r.1b：Agent 与接入引导选择（已完成）** | 使用 1a 资源，通用化固定 Agent／助理／usage，引入短能力事实；现有 UI／platforms list 暴露同一摘要，首页接入和已有交互卡片注册跟随选择 | P2r.1a；复用 K2／K3 和平台身份快照，不要求 1c 消息正文适配 | 新建／保存 Session 的信息取得及兼容正确；无账号能接入、部署不允许不推荐授权、未选平台无入口；卡片作用域及冻结回执保持。消息原生展示仍可保留旧适配，只声明 1b |
| **P2r.1c：平台消息展示贡献（已完成）** | 扩展现有贡献入口，按第 5.3.5 节逐项交付标题／上下文／头像、原生正文解析及扩展性核对；聊天与 Inbox 共用小型只读适配 | 已完成 P2r.1b 的摘要／装配接点；原消息及附件合同 | 两处事实一致，未知／禁用／历史回退及图片安全保持；按第 5.3.6 节核对信息与 Agent 输入边界，不改 Seq／消费，不新增上下文组装或权限状态。相关行为全部结案才声明 1c，1a／1b／1c 都通过才声明 P2r.1 |
| **P2r.2a：三平台连接与授权** | 飞书 profile／权限与登录，GitLab 应用／账号及 OAuth／刷新／撤销，Scion profile／程序／凭据及登录退出；三平台选择、设置／CLI／卡片接所选能力 | 各平台原账号／凭据／操作合同；按 2a.1／2a.2／2a.3 分平台推进 | **已完成，三平台 2a.1／2a.2／2a.3 全部结案。** writer／flight／lease 和回执保持，见[授权记录](implementation/architecture/platform-authorization.zh.md)；联合依赖出口仍属 P2r.2 |
| **P2r.2b：三平台通知应用** | 飞书 messages、GitLab events／todos、Scion workitems 的配置、查询、加载／恢复／诊断、收件后确认及 UI | 对应平台本链实际需要的 2a 合同、原 P2n／通知 owner | **已完成。** 四个来源均经所选适配，原配置／进度、pending／确认及恢复保持，无新的收件／配置 owner，见[通知应用记录](implementation/architecture/platform-notification-application.zh.md) |
| **P2r.2c：三平台工具与动作** | 三平台读取／普通 CLI，GitLab／飞书已开放引用／动作／图文，Scion 仓库／Workspace 原生准备；同链附件与展示 | 本平台准确账号合同、原 Calls／动作／Workspace；用到通知材料时才依赖本来源 2b | **2c.1／2c.2／2c.3 已完成。** 读取／普通执行、引用／动作／Workspace 和原生图片／附件均接所选实现；整组依赖出口仍属 2d；原输出、dispatch／pin／账本／撤权结清保持 |
| **P2r.2d：三平台历史与联合出口** | 三平台 codec／本地投影、共享输入、必要升级及缺能力保护；第 8.2 节八种平台集合依赖与启动 | 原 codec／持久合同；最终出口要求三平台相关 2a–2c 结案 | **2d.1 已完成**，见[保存内容记录](implementation/architecture/platform-saved-inputs.zh.md)；三平台已选历史离线可读，缺必需 codec／未结动作能力拒绝且保存证据不变。2d.2 亦已完成，见[升级收尾记录](implementation/architecture/platform-upgrades.zh.md)，本轮无新增格式迁移；初次八组合扫描的七个裁剪组合曾有原生回引，见[历史记录](implementation/architecture/platform-matrix.zh.md)；后续 2e.1–2e.4 已闭合联合出口，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md) |
| **P2r.2e：联合出口编译依赖闭合** | 第 6.6 节按 GitLab／Scion／飞书分别收敛纯合同、旧查询／读取、客户端桥和 Workspace 静态校验，再做八组合完整复验 | 复用 2a／2c 现有业务 owner 和已选能力；不依赖 P3，不新建迁移 | **2e.1–2e.4 已完成**；三个平台原生实现可排除，八组依赖与适用业务联合证据通过，P2r.2 已闭合 |
| **P5a：配方与代码构建闭环** | 按第 9.6 节 P5a.1–P5a.3 依次交付配方／元数据、八组合公开入口构建及原流水线接纳 | 对应 P2r.1 和三平台 P2r.2 联合出口；只有产物选用 Gordis 服务才要求对应 P3 | 三批全部通过才声明 P5a；输入／组合身份和签名前后摘要可追溯，发行解析不依赖相邻 checkout；尚不作为可发行裁剪包 |
| **P5b：产品包与数据兼容交付** | 按第 9.6 节 P5b.1–P5b.4 依次交付依赖／manifest、前端边界、物理资源及安装兼容联合出口 | P5a 及既有打包机制；不要求其他差异全面插件化 | 四批全部通过才声明 P5b；八组合实际资源／归档、core／standard 供应差异及原范围安装验证闭合，full 保留独立门槛；不自动扩大发行渠道 |

表中 2a–2d 是成果归属，新增 2e 为联合验收发现后的收尾阶段，责任仍归原调用族；实际推荐顺序与旧编号合并见第 6.4.6 节，不是整组串行硬依赖。每批先列保留的原实现、要替换的跨包调用、全部入口、owner、可删除的旁路与验证边界；共享文件／凭据 owner 顺序修改。按审查量拆 PR，不为固定次数拆断同一协议，也不以批次合并为由一次重写全部平台流程。

P2r.2d 是历史读取／离线升级的实际行为交付，不是所有遗留问题或补测试的兜底阶段。账号记录的原生类型在 2a 随账号操作解决，通知配置类型在 2b 解决，工具动作类型在 2c 解决；2d 只处理保存内容链上的剩余类型和最终必要依赖核对。测试、故障与恢复从各单元首次接入时完成，不累计到最后，也不每个单元重复完整历史矩阵。

**P2r.1a／1b／1c、P2r.2a.1 三平台账号运行绑定、2a.2 选择／候选、2a.3 完整授权、2b 通知应用、2c.1 读取／普通执行、2c.2 引用／动作／Workspace、2c.3 原生图片／附件适配和 2d.1 codec 装配／普通离线读取、2d.2 旧升级路径依赖退场已完成。八种平台集合初次入口扫描曾未通过；2e.1 GitLab／2e.2 Scion／2e.3 飞书编译边界及 2e.4 八组合联合出口现均已闭合，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md)。P5a.1a／1b、P5a.2 和 P5a.3 已完成，见[矩阵记录](implementation/architecture/teamx-build-matrix.zh.md)和[打包接纳](implementation/architecture/teamx-build-packaging.zh.md)，P5a 闭合，裁剪交付留 P5b。** 已完成的[指引](implementation/architecture/platform-guidance.zh.md)、[能力摘要](implementation/architecture/platform-capabilities.zh.md)、[消息展示](implementation/architecture/platform-messages.zh.md)及[飞书账号绑定](implementation/architecture/platform-account-runtime.zh.md)、[Scion／GitLab 账号绑定](implementation/architecture/platform-account-runtime-scion-gitlab.zh.md)、[读取／普通工具](implementation/architecture/platform-tool-reads.zh.md)及[选择／候选](implementation/architecture/platform-selections.zh.md)直接复用。完整授权见[2a.3 记录](implementation/architecture/platform-authorization.zh.md)，通知应用见[2b 记录](implementation/architecture/platform-notification-application.zh.md)。P5a 三批与 P5b 四批按第 9.6 节接续；P5a.1a／1b、P5a.2 和 P5a.3 已完成，P5b.1、P5b.2 和 P5b.3a／3b 已完成，后续为 P5b.4；任何单平台先通过都不替代三平台联合出口。

P3 不列为近期必做，只有能删除真实重复装配／协调代码时再选服务实施；适配仅包一层 Start／Stop 或要求新增第二个关闭权威时暂缓。P4b 与 Codex 方案按真实需求交接，共用准备一次实现、分别记录验收；不能据此宣称 Codex 已支持，也不强行把 DSH 全部改成通用 ACP 内核。

#### 9.1.2 设计成熟度与实施放行

| 单元 | 设计及实现依据 | 开工或后续改动时核对 |
| --- | --- | --- |
| 1a | 已实施，见平台指引贡献记录；第 5.2.1–5.2.3 节保留合同与消费责任 | 后续变更复用现有 Catalog 读取、受限说明和外部 module 轨迹，不重新开工 |
| 1b | 已实施，见能力摘要记录；第 5.2.4–5.2.5 节保留固定指南／动态事实与 UI 责任 | 后续变更保留本地快照锁边界、失败重供、保存 Session／角色及现有装配生命周期 |
| 1c | 已实施，见消息展示记录；第 5.3 节保留接口及信息／安全合同 | 后续变更复用同一所选贡献、原生受限 token、历史回退及两处重绘，不新增输入或权限 owner |
| 2a–2d | 第 6.1–6.2 节定义保留责任，第 6.4 节按自然边界重分批次、只评估解耦新增成本，第 6.5 节允许必要迁移后退场兼容 | 2a.1 已补齐 Scion／GitLab 差异，2c.1 已验证三平台读取／普通执行的实际消费；其余按平台列原生参数、owner 与验证，不预建完整平台运行框架 |
| P5a | 第 8.3–8.4 节限定 SDK、元数据、组合身份和打包接纳；第 9.6 节保留三批并细分 1a／1b；1a／1b／2／3 已完成，见[打包接纳记录](implementation/architecture/teamx-build-packaging.zh.md) | 复用固定 SDK 及已验最小配方／元数据合同，八组合和外部扩展已验，默认包已接纳并验收；单凭 P5a 不放行裁剪资源／安装，另见 P5b 联合结果 |
| P5b | 第 8.4–8.6 节限定依赖校验、前端边界及隔离资源编译；第 9.6 节保留四批并列执行切片；1a／1b 已完成，见[供应与缓存记录](implementation/architecture/teamx-delivery-dependencies.zh.md)及[消费者记录](implementation/architecture/teamx-delivery-consumers.zh.md)；3a 及 2a／2b／2c 已完成，见[隔离资源记录](implementation/architecture/teamx-build-resources.zh.md)、[Scion](implementation/architecture/platform-scion-settings.zh.md)、[GitLab](implementation/architecture/platform-gitlab-settings.zh.md)及[飞书前端记录](implementation/architecture/platform-lark-settings.zh.md)，P5b.2 闭合；3b 已完成，见[所选资源记录](implementation/architecture/teamx-selected-resources.zh.md)；4 已通过 macOS ARM64 联合验收，见[交付记录](implementation/architecture/teamx-delivery-closure.zh.md) | P5b.3a 在前端大批拆分前预验隔离机制；1b 先落地组合记录／升级拒绝，4 主要做实际产物联合验收；若需改领域 owner 或构建器大改，按复杂度边界停止扩大 |
| P6 | P6a／P6b／P6c 已完成，见[工具](implementation/architecture/platform-account-extension.zh.md)、[通知](implementation/architecture/platform-notification-extension.zh.md)及[独立作者／交付记录](implementation/architecture/platform-author-delivery-extension.zh.md)。受控第四平台的公开声明、正常产品入口、默认／选择／资源与代表归档闭合；真实 Gmail 未实施 | 复用 P2r／P5 和原业务 owner；归档限已验目标／档位，其他正式目标和原生平台保留独立门槛 |

1a／1b／1c 的完成范围以各自实施记录为准，2a–2d 中 2a.1／2a.2／2a.3／2b／2c.1／2c.2／2c.3／2d.1／2d.2 三平台适用能力已实施，读取／普通执行见[2c.1 记录](implementation/architecture/platform-tool-reads.zh.md)，账号绑定见[飞书记录](implementation/architecture/platform-account-runtime.zh.md)及[Scion／GitLab 记录](implementation/architecture/platform-account-runtime-scion-gitlab.zh.md)，选择见[2a.2 记录](implementation/architecture/platform-selections.zh.md)，完整授权见[2a.3 记录](implementation/architecture/platform-authorization.zh.md)，通知应用见[2b 记录](implementation/architecture/platform-notification-application.zh.md)；2d.1 见[保存内容记录](implementation/architecture/platform-saved-inputs.zh.md)，2d.2 见[升级收尾记录](implementation/architecture/platform-upgrades.zh.md)。初次八组合扫描失败见[历史记录](implementation/architecture/platform-matrix.zh.md)；后续已修复原调用族回引并通过 2e.4 联合复验，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md)。各批只补实际变动的合同与验证，不重复设计原授权／恢复机制。若边界仍需大量内部字段回调，先收缩具体调用，不扩成通用平台框架。

### 9.2 P0：固定当前基线，明确分支进入条件

**状态：已完成。** 当前 HEAD、工作树、正常入口、owner／锁／关闭链、剩余依赖与暂缓 R 单元判定见[交接记录](implementation/architecture/plugin-handoff.zh.md)，逐命令和源码哈希见验证证据（本地验收文件 `plugin-handoff-validation.json`）。平台可进入 P1a；DSH 生命周期合同可复用，但跨包前需收敛 Session 打开／关闭和已保存 Session 操作的宿主依赖。飞书组件扩大 race 有包级超时，未据此宣称全仓通过；旧双 Provider 重载、输入升级、Calendar 用例及 vet 本轮复验通过。以下保留 P0 的原验收要求。

以上“当前／本轮”指 2026-11-20 的 P0 采样。2026-11-21 复核不重跑 P0；后续单元以第 9.0 节及各自开工采样补充差异，不把旧证据改写为当前全仓结果。

- 固定当前提交、相关 diff 和已完成记录；检查实际包依赖、正常入口、持久路径、能力目录、工具／Skill 与关闭顺序。重新核对 Gordis／Build 的版本与实际 API，不把早期相邻仓库快照当作发行依赖。
- 默认选择飞书 messages＋现有内置工具作为平台切片，DSH 作为 Agent 切片。列出每项涉及的连接／订阅／输入／成员／Session owner、可用命令／查询、锁和在途结清责任；同时列出配置、诊断、前端、升级、codec 和嵌入资源的依赖。
- 对每个暂缓 R 单元给出“现有合同可复用”或“需先完成哪个具体准备操作”的证据。平台与 Agent 分开判断，缺少一条分支的合同不阻止另一条已具备条件的分支。不宣布剩余 R 全部不需要。
- 刷新受影响构建、回归与已知失败；区分实际失败、超时、未覆盖和真实后端证据。源码已通过的检查不因旧记录继续写失败，专项通过也不升级为全仓通过。保存现有证据，不覆盖历史基线。

**完成标志：** 有能直接指导下一单元的范围、依赖、正常调用点及验证清单；不为通过 P0 创建空包、全仓接口图、Gordis 封装或重启日常服务。

### 9.3 P1a／P1b：从唯一描述来源到真实外部装配

P1a／P1b 已完成，分别见[目录解耦记录](implementation/architecture/platform-catalog.zh.md)与[公开装配记录及验证](implementation/architecture/extension-assembly.zh.md)。以下保留各单元的范围与验收要求。

**P1a——先解耦，仍使用当前完整组合。** 将目录校验、纯解析与 Provider 实现分包；内置汇总由外层显式持有，通用目录不导入内置汇总。移走通用 `SourceBindings` 中列举的 GitLab／飞书具体类型，专用依赖由对应实现侧绑定；需要的宿主操作使用实际窄合同，不替换为 `any`、全能 manager 或 service locator。工厂和描述校验不读凭据、不启动连接／Actor／子进程。正常完整入口实际使用新结构，删除对应旧描述与重复选择。

验收以通用目录／解析包的 `go list -deps` 不包含具体 Provider、默认能力集合和来源／codec 一致、按需账号读取与错误行为不变为准。此时旧 Room 与其他装配仍可能直接导入 Provider，应列出剩余引用；不宣称产品裁剪完成。

默认集合以实施时源码为准：飞书 self／群发送含图片、普通回复仍为文字；GitLab 评论／讨论回复含图片，但纯文字不因联合 schema 而被一律限制为直接 Room 指令。保留静态注册与运行实现的一致性检查，工厂不得为了判断图片可用性读取真实账号或探测权限。迁走 `SourceBindings` 不代表同步迁移 P2n 的 Admit／加载／关闭合同。

**P1b——再公开实际需要的最小入口。** 公开最小工具扩展需要的描述、值类型、Compose 与启动入口，复用 P1a 及现有受控工具执行。选择一个无远端业务写入的本地工具 fixture，外部 module 能编译、在隔离服务被发现并执行，且不导入 TeamX internal；普通 `cmd/teamx` 使用同一装配路径并保持全部原命令。公开合同不能暴露仅本 module 可实现的私有方法或 internal 参数；不复制第二套 registry。

P1b 只承诺工具作者入口；外部通知的额外合同随 P2n 实际需要公开，不一次公开整个输入存储内核。外部 module 单独执行构建／受控验收，允许明确的临时本地模块映射，但发行使用真实版本，不依赖相邻 checkout。仅有描述可编译而没有正常列表／执行接入，不算完成。

优先复用已有无账号工具运行机制，不要求平台账号或 Workspace；成员工具绑定、身份与准入仍是必需边界。当前平台 Definition 要求 Provider／ToolType 一致，独立本地工具应作为工具贡献参与装配，不为迁就该结构伪造 Provider 或账号。公开面只覆盖该工具实际使用的描述／启动合同；不得将带有内部图片、动作状态或 notification Repository 类型的整体 Definition 原样公开。普通入口、显式单 Room、离线读取与升级继续接受同一外层选择，避免隐式完整默认工厂覆盖显式选择。请求文件仍由 CLI 所在进程读取，服务端不读取客户端提供的路径；零资源装配检查不通过 `newRoomManager` 间接启动日历或其他资源。

### 9.4 P2n／P2t：补通知和工具的完整运行边界

P2n 已完成，见[运行绑定实施与验证](implementation/architecture/notification-runtime.zh.md)；P2t 已完成，见[工具运行边界与验证](implementation/architecture/tool-runtime.zh.md)。以下保留各自范围与验收要求。

**P2n——飞书 messages 通知运行绑定。** 来源、准入、加载恢复检查及其执行依赖由显式适配绑定，通用通知初始化不再靠新增 `case "lark"` 接入该实现。收敛所选来源对连接、订阅快照、配置版本及目标投递的实际依赖，保留原 manager 门槛与唯一状态 owner；通用 Host 不接受整个 manager／Store。新增来源不应要求向通用参数结构补一个 Provider 专用字段。

验证正常启动、重开、停止采集、账号／代际变化、配置应答丢失、pending 投递恢复、撤权、取消与关闭排空；正式收件后才确认来源，保存内容读取仍不依赖远端在线。另用最小外部通知 module 验证公开来源／宿主合同能实际实现和投递到隔离 Inbox，不导入 TeamX internal。需要改变订阅操作编排时，只实施该来源的具体 R6b 操作；共享 lease／配置 owner 不拆成两份。工厂／Compose 检查仍零启动，获取运行资源发生在启动侧。原配置 UI 和授权流程可以通过同一 owner 的适配保留，依赖清理列入 P2r，不把它们计作已经可裁剪。

继续使用当前 SearchSource、搜索／回填与已保存状态格式，不退回旧轮询来源；来源、通知投影和 codec 使用同一所选描述。回流分类覆盖已有图文消息，本人自聊及群内本人内容不能因新工厂丢失原排除／context_only 语义。Room 附件是独立本地材料来源，不要求平台工具或远端账号；原附件 pin、清空／回收保护、Store 关闭次序不随通知绑定改变。codec 仍是可选声明，但用于实际持久收件／输入验收的外部 fixture 须按当前投递合同提供必需能力；已有磁盘分区缺 codec 仍明确拒绝，不能为 fixture 新增静默降级或省略旧数据保护。

**P2t——飞书内置工具调用族。** 以现有 help／read／actions 整个分发族为本次 R6a.2 单元，将解析后的应用调用与 HTTP framing 分开。实际执行接入平台运行适配，保留现有动作业务服务／记录的 owner；不在此迁 Followup 或重写动作协议。绑定、账号、凭据代际、执行前后证据仍在同一准入同步关系内核验，全部调用复用 R6a.1 的 Calls。

验证原列表、精确入口、help 的按需读取差异、read 与 actions、错误投影、流式输出、成员移除、绑定变更、撤权、晚到结果、取消后等待及关闭重试。不能只迁普通读取，留下该调用族的取消／结果复核由传输层修改内部字段。其他工具／附件／原生读取调用族保持原适配，不将 P2t 记为整个 R6a.2 或 R6 已完成。

当前 actions 基线还包含以下职责，随本调用族验证，不另起功能阶段：

- 保留内置 `actions resolve/execute --help`、候选 locator、动态 input_schema、精简投影与字段诊断；`--request-file -` 等 CLI 输入处理与根动作入口共用合同。`actions read --id` 在 Session 恢复期间仍可只读查询原完整回执，不要求先启动新执行或重新上传。
- 图片只接受已有 `{message_seq, attachment_id}` 引用。字节读取、发布／对象 pin、精确执行身份与释放由原 Room 宿主提供；只收敛当前调用所需的窄操作，不公开 service／Store、不增加附件解析工具。该宿主也被 GitLab 图文使用，保持同一实现并验证兼容，不在 P2t 搬迁 GitLab 调用族。
- 图片上传权限是原连接的独立观察，缺图片权限不关闭原文字发送；已保存图片可读不代表获得远端上传／发送权限。self／指定群／普通回复保留各自原目标和授权边界，不为统一接口扩大支持范围。
- 准入后保持同一固定账号、取消上下文和绝对期限；完整文字、有序图片字节摘要、目标及授权在最终发送前再次核验。不得丢失经宿主传入的最终 dispatch 检查。上传期间不持有 Store／附件生命周期锁；取消不等于上传进程、账号 pin、Room 源保护和 Calls 已全部结清。
- 同 ID 重试、重启后的原回执查询及 unknown 保持原策略，不重新上传或补发；已知远端结果不因晚到撤权而丢失。图文正文必须整条发送，失败不自动降级为文字或图片子集。

若迁移需先改共享 Room 图片宿主合同，应作为 P2t 内一个真实接入的准备切片验收，再切换调用族；不因此展开通用材料系统、完整 Followup／账本 owner 或 R4 迁移。组件／本地集成和故障注入覆盖上述边界；仅在改变实际平台协议、进程或后端行为时沿明确授权做相应隔离真实验收，不重复历史全部发送样本。

### 9.5 P4a／P4b：DSH 工厂与后端边界

P4a 已完成，见[工厂与宿主合同实施及验证](implementation/architecture/agent-factory.zh.md)；P4b 未整体完成，后续执行隔离、恢复、轮换等成果先按实际适用范围复用。以下保留各自范围与验收要求。

**P4a——一个真实 DSH 工厂，所有相关入口使用。** 从 R5b.1 的实际合同提取跨包所需部分，公开仅实现后端工厂所必需的类型／能力；具体 Session 状态与 DSH 私有字段留在适配。宿主显式提供检查点、执行绑定、输入／材料、模型与观察操作，不能传整个 service／Store。正常成员构造、关闭 Room 的状态读取／恢复核验、轮换和模型应用取得同一工厂的能力，移除对应固定构造旁路。默认只选择 DSH，配置与持久格式不变。

通过现有实际入口验证构造零执行、原状态读取、正常执行与关闭结清；隐藏具体后端类型的集成 fixture 继续验证调用经合同发生。R5b.2 不自动纳入；若必须直接访问成员／输入内部字段，先列明并收敛该依赖，不为了跨包移动重写正式输入链路。

**P4b——能力归属与端到端对照。** 集中现有 DSH 模型验证、私有状态、活动投影、恢复和材料映射；明确哪些属于 ACP 通信、哪些是 DSH 扩展和 TeamX 持久接收桥接。沿 P4a 工厂验证原执行、取消、手动／自动轮换、故障及正常恢复、图片、History、模型应用与 Store 所有权。影响真实后端时在隔离目录完成代表性真实 DSH 对照，不用 fixture 或编译代替实际进程退出／恢复证明。

本项随[Codex ACP 接入任务](CODEX-ACP-INTEGRATION-PLAN.zh.md)或其他真实后端消费者收敛，不先做一轮无消费者的全局泛化。开工列出可复用的 SRT／DSH、Session 恢复和取消证据，仅补能力差异与新修改影响的矩阵；平台主路线不等待它。Codex 新增 runner、配置、原生状态及可信输入证明仍按独立方案交付，P4b 不包含其真实接入，也不为它豁免证明出口。

这两项不新增 Codex、不把 DSH 通信整体改名为通用 ACP 内核，也不代表 DSH 服务已受 Gordis 管理。后者需要单独完成 P3 模式的真实服务接入与验收；当前不预建无消费者的 Agent Plugin 层。

### 9.6 P2r／P3／P5／P6：平台接缝、选择性交付与完整平台扩展

#### P2r.1：指引贡献与有效内容选择

本节定义里程碑总范围，实施按第 9.1.1 节的 1a／1b／1c 分别接通和验收：1a 承接资源作者、Skill／help／Workflow；1b 承接固定指南、动态能力、usage 和接入卡片选择；1c 承接平台消息展示。只有三项均通过才声明 P2r.1，不要求首个实施单同时修改全部前端和 Session 链。

**完整行为**：同一组扩展声明决定平台接入／工具／通知指引、Skill 主题、发现中的工作流、专用帮助及前端接入引导。共享规则保持平台无关，所选平台提供本地资源和必要只读适配；不再把 GitLab 主题、飞书读法等规则固定在通用读取器中。按第 5.1 节职责边界和第 5.2 节具体设计接入正常入口，不以新增未使用的字段或资源目录交付。

实施同时修正 usage 的 Scion 通知描述，核对共享 assistant／agent guide、platforms 各任务正文、CLI help、tools Agent view 与首页入口的相同能力事实。已有任务 Skill 拆分、卡片工厂／授权共用边界及按需身份提示不重做；只补第 9.0.2 节的选择／贡献接缝。默认完整组合保留现有接入、精确账号、授权、图文限制、配置结果恢复及“已读则复用、已知任务直达”的行为；不要把所有平台正文搬进固定 Session 指令。先移除生产路径中的重复说明，再更新行为验证，避免以同一文案在多个副本中完全相等代替正确性。

**必需出口**：

- 独立外部 module 通过公开声明贡献一个工具 Skill 及主题，正常服务发现、精确入口读取和取消／关闭可用，无 internal 导入；未选扩展不暴露其资源，重复主题和缺资源明确报错。可复用既有外部工具 fixture，不另造作者运行时。
- 既有默认完整、空选择、不选飞书的贡献选择证据保持；三平台各自选入／排除后的最终 Session 指令、能力介绍、usage、Skill／主题、Workflow 和帮助均须与选择一致。第 8.2 节八种集合的新增覆盖随 P2r.2／P5 的真实组装回归补齐，不将已完成 P2r.1 的内容贡献重做，也不把旧三种样本说成八种均已通过。不能只用 grep 或静态目录代替实际内容。
- 已编译但部署不允许、支持但尚未连接、已连接但成员未绑定／权限未就绪分别正确表达；平台设置指引在无账号时仍可读，工具 Skill 的成员／精确入口限制保持。旧客户端直接请求未选资源也明确拒绝。
- 前端接入入口、平台消息／Inbox／Markdown／头像呈现及现有卡片工厂注册随有效能力选择，按第 5.3 节覆盖一个选入、一个排除和一个未知／测试新 Provider 场景；所选平台的专用卡片仍走原操作／回执。保留活控件、dirty／version、敏感输入释放及迟到观察保护；不改冻结历史摘要或真实消息的 Seq／已读／模型输入。测试复用 K2／K3 有效证据，仅补受影响 UI，不扩张为全部浏览器场景重跑。
- 验证新建及代表性已保存 Session／角色的指引与恢复处理；按第 7.1 节分别处理固定指南、动态事实和执行身份，保留原安全检查和数据，不静默重写自定义角色。内容选择可验证不等于 Go 依赖或资源字节已裁剪。

**里程碑停止点**：1a／1b／1c 各有独立行为出口，全部通过后默认完整产品和公开资源作者合同可用、有效内容与选择一致；此时 P2r.1 可整体交付，不等待所有应用依赖隔离。当前物理全集 embed 的移除／分包由 P5b 闭合，未完成部分如实记录。

1c 另按第 5.3.5、5.3.6 节核对展示单元、信息完整性和 Agent 输入边界；不因拆分 UI 自动增加 Skill 发现步骤、后端材料供给或真实模型门槛。1a／1b 的真实模型判断证据单独保留，不以 1c 前端通过宣称其已补齐。

#### P2r.2：三个平台的应用依赖闭环

本里程碑覆盖飞书、GitLab、Scion 当前已有的全部适用能力。2a 连接授权、2b 通知收件、2c 工具／动作／附件／Workspace 平台适配、2d 历史离线分别交付，具体平台范围、顺序和状态以第 6.4 节为准；联合验收发现后的 2e 编译依赖闭合设计见第 6.6 节。原生流程各自保留，核心仍拥有身份、成员授权、Calls、grant／连接／订阅 writer、持久输入、动作账本、幂等及关闭结清。

**完整行为**：同一平台的 CLI／HTTP／后台／UI 经原核心门槛调用其所选适配，原生规则／DTO 不散落在通用层；所选工厂决定其启动、执行、配置、恢复和保存内容解释。三平台必须各自可选，不能让共同核心、GitLab 应用管理或 Scion Workspace 准备成为强制回引。仅提取函数、改为同包文件或隐藏入口不构成依赖解耦。

逐平台闭合以下责任，不将其中任一平台视为可后置的代表外范围：

| 操作族 | 三平台必须达到的出口 |
| --- | --- |
| 账号、选择与连接授权 | 飞书客户端／权限、GitLab 应用／OAuth／刷新／撤销、Scion CLI／凭据均经所选绑定；原 session／flight／lease、writer 和回执完整 |
| 通知应用 | 飞书 messages、GitLab events／todos、Scion workitems 全部配置／加载／准入／恢复／视图归平台，共用原调度、pending 与持久收件后确认 |
| 工具、引用、动作、附件及 Workspace 平台规则 | 三平台普通工具／原生读取经所选准备，GitLab／飞书已有受管动作和图文保持；Scion 未提供的能力准确拒绝；原 Call、pin、dispatch、账本和 Workspace owner 不迁成第二份 |
| 保存内容与升级 | 三平台历史 codec、共享输入／保存目标解释及必要转换正确，缺能力不改证据；纯本地路径不借运行能力或全集工厂补齐 |

**最终出口**：第 8.2 节八种平台集合均经独立 module 的公开 Compose／boot 入口实际构建、传递依赖核对及隔离启动。每个平台都分别证明可完全排除，也分别证明单平台独立可用；无平台组合不初始化任何平台业务资源。所选平台的现有行为保持，未选平台无原生包／应用适配／OAuth 回引、程序检查、专用执行 handler／worker 和私有凭据根。旧配置／codec／未结操作缺能力时在业务修改前明确拒绝；原生 UI 资源和归档字节由 P5b 证明。

单个平台或单调用族可先验收并作为停止点，但不能据此宣称整个 P2r.2。只补实际变动的 integration／race、浏览器／Agent／真实平台验证，复用仍有效的原协议证据；不默认全 Room／全仓或将全部业务测试重复八遍。必要保存类型变化随原批次设计并按第 6.5 节转换，不把兼容与恢复风险累计到末尾。

#### P3：按实际收益选择服务生命周期适配

P3 不再要求紧邻 S2 实施，也不是 P2r 或普通 P5 的前置。**进入前先列出现有重复装配／依赖协调问题、适配后删除的生产路径和新增成本**；若只有把已有 Start／Stop 包一层的收益，继续保留原实现。选择通知运行服务时，进入条件及出口仍见[空间方案第 11.6 节](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md#116-独立-p3-实施单保持业务关闭权威)。先核对原启动、Ready、恢复、冻结准入、取消、并行等待及 Store 释放关系；只有能通过窄适配完成真实资源管理、原业务关闭协议及唯一 owner 不转移时才实施。正常入口实际使用，失败清理、晚到结果及关闭超时重试可验证，不为纯描述目录发明空资源。Call 完成、通知提交与 Session 持久结果证明依原协议结清；Scope 退出或清理返回不能替代它们，不开放安装、任意插件重启或热替换。

复用 notification.Manager 的实际资源合同及 P2n 绑定；原 roomManager.shutdown 继续协调冻结、取消、Room／通知的并行等待及最终存储释放。`CancelRoomLocked`／`WaitRoom` 等接点不是待删插件旁路，Gordis 只在原协议规定的位置接入资源启停和完成／失败反馈，仅移除由新适配完整替代的重复调用。不能先销毁 Room 仍需等待或查询的服务，再依赖插件停止顺序补救。

若所选服务涉及执行器或后端，连同第 7.1、7.2 节核对兼容身份、合法后台任务、取消后物理结清及打开失败证明；只修改通知资源装配时复用这些证据，不扩大为全部执行矩阵。新的 Plugin.Start／Stop 不得提前返回成功后丢弃原可重试结清对象。

关闭超时保留原对象、句柄、目录锁及操作证据，并按原合同重试；不因 Scope 已退出就宣称资源结清或释放分配。归档恢复／正常重开必须在旧实例结清后构造新的 roomManager／通知 Manager，加载原持久状态并更新 runtime epoch；当前通知 Manager 已 Stop 后不支持原对象 Start，不能把插件重新激活等同于复用 stopped 对象。原 User／Space／Room／成员身份、profile 和 Session 恢复合同保持。

Gordis 依赖在 P3 核验并记录版本，不要求 S1／S2 先添加；临时源码验证和发行依赖分别报告。若窄适配无法保持上述关闭权威、需要转移多个持久 owner 或修改输入消费证明，则暂缓该 P3，不回退 S2、不阻挡 S3。选定服务通过只声明其 P3 完成，不扩大为所有 Provider 可选或全部服务已迁移。

#### P5a：生成入口与 Go 依赖选择

**P5a.1a／1b、P5a.2 和 P5a.3 已完成，P5a 闭合。** [打包接纳记录](implementation/architecture/teamx-build-packaging.zh.md)保留默认开发归档及自定义候选拒绝边界。 入口矩阵与固定已发布版本解析见[矩阵记录](implementation/architecture/teamx-build-matrix.zh.md)。 TeamX 最小候选、元数据和合同证据见[实施记录](implementation/architecture/teamx-build-recipe.zh.md)。保留 P5a.1–P5a.3 三个验收批次，1a／1b 是 P5a.1 内的执行切片，不新增成果里程碑。三批共用第 8.3–8.4 节的同一配方及产物身份，非平台固定项继续沿原规则组合，配方相同的代码／资源集合允许复用 Go 产物。每个切片按完整可审查行为组织，不强制对应单个 PR，也不先建所有未来扩展接口。

| 批次 | 交付行为与主要接点 | 必需验证与停止点 |
| --- | --- | --- |
| **P5a.1：配方、身份与元数据合同（已完成）** | 在独立构建 module 中实现最小配方解析和规范化结果；固定扩展／构建器版本、默认与自定义组合身份、manifest 关联字段及原源码／元数据来源。先单独补齐并固定窄 SDK 链接参数支持，用最小公开入口核对原版本变量；不改变运行时版本／权限 owner | 规范化顺序稳定、重复／冲突明确拒绝；开发／发行元数据输出及既有准入门槛正确；配方／SDK 版本可解析，临时 replace 明示。通过只表示构建合同成立，尚无八组合产品构建和资源裁剪；若必须新增通用编译钩子或可变版本权威，先收窄设计 |
| **P5a.2：公开入口与代码构建矩阵（已完成）** | 基于同一解析结果生成 Compose／boot main，接入 Gordis Build；复用现有 platform-matrix 验收器的依赖规则和隔离启动路径，改为检查实际生成候选，保留 SDK 输入／生成源码／模块图／摘要记录 | 八平台集合均实际构建，另验一个所选平台＋最小外部工具／Skill 组合；版本、依赖、帮助／发现／有效指引和新根启动正确。脱离相邻 checkout 验证固定版本解析；构建器不进入产品依赖。通过可独立交付构建能力，但不声明原打包流水线已接通 |
| **P5a.3：原流水线接纳构建产物（已完成）** | `scripts/package.mjs` 接纳确切 binary／Build 记录，按真实入口盘点输入，记录签名前后摘要；默认构建改走同一接纳路径，所选辅助程序纳入构建计划。删除该范围的固定入口重复编译，原下载／签名／归档链继续使用 | 默认完整组合制作开发归档并通过原适用 smoke，CLI 元数据／来源与 manifest 一致；错目标、错组合、错摘要、来源变化均拒绝。自定义候选接纳检查通过，但原全集辅助程序／资源清单在 P5b 结案前仍明确保留。三批通过才声明 P5a，可在此停止，不发布裁剪安装包 |

P5a.1 内部先闭合 SDK 合同，再落地 TeamX 消费，避免一次变更同时调整两侧未验证接口：

| 执行切片 | 前置与范围 | 局部验收及交接 |
| --- | --- | --- |
| **P5a.1a：SDK 链接参数与可获取版本（已完成）** | 在 Gordis Build 独立完成最小受控链接参数及记录支持；先用最小 Go fixture 验证，不同时实现 TeamX 配方或资源裁剪；实际状态见[SDK 记录](implementation/architecture/gordis-build-linker-sdk.zh.md) | 元数据正确链接，非法参数拒绝，候选验证／取消及输入记录不退化，固定可获取版本。相邻源码 replace 只能记为开发证据；该切片未通过前不围绕假定 SDK API 扩展 TeamX |
| **P5a.1b：TeamX 最小配方与元数据贯通（已完成）** | 消费 1a 固定版本，实现第 8.4 节实际需要的规范化配方、组合身份、manifest 关联字段及来源记录；已生成并构建最小公开 TeamX 入口，见[配方记录](implementation/architecture/teamx-build-recipe.zh.md) | 最小候选 `--version`、`extensions check` 与开发／发行准入取值正确；顺序稳定、重复／冲突拒绝，临时 replace 明示。1a／1b 都通过才声明 P5a.1，八组合及外部扩展留给 P5a.2 |

P5a.2 先用一个候选闭合生成／构建／检查，再扩到八组合和外部工具，不单独新增阶段。P5a.3 以默认完整包的真实接纳验证为完整切片，不把“接纳文件”和“校验其身份”拆成两条长期路径。

候选静态装配检查保持零业务资源启动。八组合代码构建不要求提前拆前端；P5a.3 的默认包回归也不替代 P5b 的裁剪归档与安装验收。签名及正式渠道仍沿原门槛，只对实际经过的环节记录证据，不因构建器输出成功自动宣称发行成功。

#### P5b：资源、打包及数据能力校验

**P5b.1、P5b.2a／2b／2c 和 P5b.3a／3b 已完成，P5b.2／3 均闭合；保留 P5b.1 → P5b.2 → P5b.3 → P5b.4 四个验收批次，P5b.3a 已在 P5b.2 前通过。** 1a／1b、2a–2c、3a／3b 是批次内执行切片，具体前置见下表，不按编号机械串行。共享配方、打包和页面装配接点顺序修改，不为并行而复制选择事实。P5b.1–P5b.3 均可形成局部停止点，只有最后联合出口通过才声明 P5b 或可发行裁剪包。

| 批次 | 交付行为与主要接点 | 必需验证与停止点 |
| --- | --- | --- |
| **P5b.1：依赖供应与交付清单（已完成）** | 将平台辅助程序、CLI、文档／许可证及 manifest 改为由解析结果推导，非平台固定项继续合并。同步 package-profiles／platform／dependencies、bundle-files 的平台固定项、依赖及 CI 缓存身份、smoke、doctor、服务归档校验、安装组合记录及升级／恢复拒绝规则；保留旧全集 manifest 的窄读取规则 | 三平台各自排除、单平台及空集合的期望依赖正确；core 宿主与 standard 随包路径准确，full 可叠加原 Git 固定项。漏包、额外依赖、错误 manifest／版本、缓存串用及跨组合替换均拒绝；默认包检测不退化。通过仅表示交付合同实现及局部验收闭合，未选平台前端字节仍可能存在，不交付裁剪包 |
| **P5b.2：平台前端职责与挂载选择（已完成）** | 按第 8.5 节逐平台迁出 connections／notifications 的专属表单、通知设置和 DOM 事件，复用已有卡片／消息贡献及共享协调器；外层按组合选择，保留原作用域 reset／dispose／reconcile | 每个平台单独迁移后先验默认全集；再验单平台、排除及空选择，页面无缺节点访问／未选请求／串卡片。覆盖聊天与 Inbox、历史只读回退及作用域切换，复用相关浏览器样本。通过表示前端装配成立，全集 embed 仍待下一批，不宣称字节排除 |
| **P5b.3：隔离资源输入与物理排除（已完成）** | 3a 前置小规模隔离机制预验，3b 在前端切片闭合后生成全部所选前端／embed 输入并经同一 Build／打包接纳。默认生成物与普通源码构建对照，记录原输入、派生规则／输入及本地映射事实，不增加运行时 FS 切换或资源 owner | 3a 只证明资源机制；3b 再验证八组合真实 Go／embed、JS／CSS 引用和资源内容，未选专属资源不进入产物，共享资源保留有据。Skill／主题／help 及外部工具 Skill 的选入／排除同步核对。生成可重复、无工作树／模块缓存修改，变换越界或源摘要改变拒绝；通过仍需实际安装与旧数据联合出口 |
| **P5b.4：归档、安装与兼容联合出口（本机完成，Linux 关键差异已补验）** | 全部八组合制作实际归档，按第 8.2／8.4 节验证 core／standard 供应与原支持范围安装。新增 OS／架构优先覆盖实际部署 standard 组合及必要排除场景，复用通用八组合证据，单独实测服务管理、账号权限、执行环境与升级恢复差异，不逐目标无差别重复整套矩阵；正式目标仍按原发布门槛补受影响差异。联合复验 P5b.1 已实现的组合记录／升级拒绝、P5b.2／3 的 UI／资源及 P2r.2 的 codec／未结操作保护；不将新合同实现集中到本批 | 标明每份证据的平台集合、档位与目标；归档内容、版本／组合／摘要、安装后程序路径、UI 传递资源和有效指引一致。同组合升级、旧全集包识别及跨组合拒绝正确；缺能力在修改业务数据／启动任务前失败，保存正文／消费／回执不变。已通过 macOS ARM64 的八组合 standard、两份 core 代表及真实同组合升级／恢复，见[联合交付记录](implementation/architecture/teamx-delivery-closure.zh.md)。Linux amd64 另按实际全集 standard／SRT 组合完成原生完整 smoke、systemd／账号权限、真实 DSH／ACP 建立退出、同组合升级及备份恢复的关键差异功能补验，见[Linux 记录](implementation/architecture/teamx-delivery-linux.zh.md)，不重复要求完整通用矩阵。四批在所验范围闭合，进入发行清单仍需该产物自身正式门槛，其他正式目标不据此放行 |

P5b 内部按下列完整切片执行；局部验收随实现完成，P5b.4 不兜底尚未实现的交付合同：

| 执行切片 | 实际前置与范围 | 局部验收及交接 |
| --- | --- | --- |
| **P5b.1a：依赖推导与缓存（已完成）** | P5a 完成后，落实辅助程序／CLI／文档／许可证、manifest 生成及实际供应集合缓存；同步构建侧预期校验，沿用原依赖锁 | 已完成，见[供应与缓存记录](implementation/architecture/teamx-delivery-dependencies.zh.md)：八集合的依赖投影与默认包正确，漏项／额外项／缓存串用拒绝；core 宿主、standard 随包及 full 固定项有明确预期。中间候选限隔离验证，1b 未接通前不交付新组合，默认路径始终可用 |
| **P5b.1b：交付消费者与升级边界（已完成）** | 接续 1a，同步 smoke、doctor、服务归档校验及安装／升级／恢复记录；组合识别、旧全集解释、未知版本／跨组合拒绝在此落地 | 已完成，见[消费者与升级记录](implementation/architecture/teamx-delivery-consumers.zh.md)：隔离归档／记录夹具覆盖新旧组合、缺程序、不探测未选程序、同组合版本更新及跨组合拒绝，复用原备份／恢复协议；默认真实归档另验。1a／1b 闭合 P5b.1，资源和安装联合出口仍待后续 |
| **P5b.2a：Scion 前端切片（已完成）** | Scion 专属连接／通知 DOM、样式及挂载／清理归平台，复用现有贡献装配点、共享协调器和时区／日期控件 | 已完成，见[Scion 前端记录](implementation/architecture/platform-scion-settings.zh.md)：默认全集、仅 Scion、排除 Scion 的桌面／手机页面与请求、卸载／重挂及身份切换通过；不代表另外两平台已迁移或资源字节排除 |
| **P5b.2b：GitLab 前端切片（已完成）** | 接续 2a，迁出 GitLab 连接／通知设置的混合部分，保持 events／todos 的原独立状态及共用配置规则 | 已完成，见[GitLab 前端记录](implementation/architecture/platform-gitlab-settings.zh.md)：默认全集、仅 GitLab 及排除 GitLab 的桌面／手机页面、挂载清理、成员草稿与定向回归通过，Scion 不回退；保留原 OAuth／通知状态机，资源字节排除仍待后续 |
| **P5b.2c：飞书前端及共享接点结案（已完成）** | 飞书表单、聊天选择与通知事件已归平台，共享挂载／清理和三平台装配收尾；复用原授权、通知和日期合同 | 已完成，见[飞书与共享结案记录](implementation/architecture/platform-lark-settings.zh.md)：八集合装配、飞书桌面手机三集合、生命周期及完整 1076 项 Web 回归通过，GitLab／Scion 和聊天／Inbox 复验保持。P5b.2 整体闭合，资源字节排除留给 3b |
| **P5b.3a：资源构建机制预验（已完成）** | 仅依赖 P5a.2；可在该批完成后提前执行，最迟在 2a 前通过。用少量已独立资源建立隔离源码视图及可追溯变换，执行同一 Build 与候选检查，不预先迁完整前端 | 已完成，见[隔离资源记录](implementation/architecture/teamx-build-resources.zh.md)：默认与一个受控差异样本可编译、实际 embed 变化可核对、原／派生输入与映射事实记录正确，工作树／模块缓存不变。不声明全平台字节排除，也不另造可丢弃构建器；不能以窄机制实现时先停止扩大 P5b，P5a.3 仍可继续 |
| **P5b.3b：完整资源生成与八组合排除（已完成）** | P5a、P5b.1、2a–2c 及 3a 通过后，扩展同一机制生成平台 HTML／CSS／JS／embed，接入实际打包输入盘点 | 已完成，见[所选资源记录](implementation/architecture/teamx-selected-resources.zh.md)：默认／排除后补齐八集合及两组外部工具 Skill，实际 Go／embed、二进制资源字节、HTTP 及桌面手机 Chromium 通过；生成可重复，普通默认输入一致，原／派生打包盘点和默认实际归档完整 smoke 通过。P5b.3 闭合，八组合归档、安装及旧数据联合出口留给 4 |

上述前端顺序是依当前独立模块情况选出的实施顺序，不要求三平台业务同构。每个切片先保持默认全集，再验本平台单选／排除；新改动仅补受影响回归，不在每个切片机械重复全部浏览器、真实平台或模型矩阵。P5b.4 发现缺口时归回对应批次补齐并定向复验，不新增一套升级或恢复实现。

**P5a.1a／1b、P5a.2 和 P5a.3 已完成，代码构建与默认包接纳闭合，可独立停止。** P5b.1a／1b 已完成，P5b.1 闭合；P5b.2 和 P5b.3a／3b 已完成；P5b.4 已通过 macOS ARM64 的归档／安装／兼容联合验收，见[交付记录](implementation/architecture/teamx-delivery-closure.zh.md)，Linux amd64 实际部署 standard／SRT 组合的关键差异已补验，见[Linux 记录](implementation/architecture/teamx-delivery-linux.zh.md)；其他正式目标仍按原发布门槛验证。P5b.3a 最早在 P5a.2 后执行，其通过不是 P5a 完成条件；P3／P4b／真实新平台的原生实施不插入既有 P2r／P5 主线；后续 P6 接入闭环按下文单独验收。

**产品包出口保持三平台全部八集合。** core／standard 的平台代码、程序与资源由同一配方选择推导；原非平台清单继续合并。full 证明复用同一机制，原未通过门槛继续保留，不声明正式发行完成。八组合的隔离归档／安装验收不等于为八组合新增在线发布渠道，也不把 core 扩大为原本不支持的安装模式。

旧数据验收使用隔离副本，复用原配置／绑定、保存分区和 GitLab／飞书 unknown 动作样本；Scion 不构造不存在的受管动作。必需 codec／操作能力缺失时原样拒绝，恢复完整依赖后才按原协议续做；不新建“部分恢复”状态、不清空配置／内容来让裁剪包启动。只读历史专用组合另行声明，不替代彻底排除平台的样本。新能力只补受影响证据，不重复整个 S5 或完整真实平台／模型验收。

#### P6：完整平台扩展接入闭环（P6a／P6b／P6c 已完成）

##### P6.1 目标、边界与当前源码缺口

P6 负责把“已有平台可以独立选择”继续推进到“新增同类完整平台可以通过贡献接入”。当前 P2r／P5 及其平台／目标验收继续成立；P6 的完成条件不追溯加入原阶段，也不把新增公共合同记成 Gmail 已实现。

本节源码复核基准为 2026-12-03 的 `7fd4b63` 加当前工作树。以下保留 P6 进入时的接缝清单；现已由 P6a／P6b／P6c 按各自完成记录闭合，作为后续平台接入的职责对照：

| 接点 | 当前限制 | P6 需要交付的变化 |
| --- | --- | --- |
| `internal/app/platforms/catalog.go`、`internal/app/extensions/compose.go` | 内部 `Definition` 已有完整能力束；公开 `Extension` 主要开放无账号工具和通知，完整内置平台仍为 opaque factory | 沿一个 Catalog 扩展真实缺失的贡献，公开范围由受控作者实际调用决定，不直接公开整份内部 Definition |
| `internal/room/platform_connect.go`、`platform_onboarding.go` | 接入分派／请求及候选值仍含固定 Provider 和原生字段 | 为新增平台提供人类管理和成员启用的可选接点；原生认证步骤由平台处理，共享身份／版本／提交不变；不强行复制完整旧向导 |
| `internal/room/platform_member.go`、`platform_notifications_http.go` | 成员视图和通知 Config 解码仍按三平台分派；普通通知写入口仅接受飞书／Scion，GitLab 共用配置另有 owner | 新平台通过所选能力严格解码、校验、配置／同步和生成视图，不再逐平台添加共享原生 DTO 或名称分支 |
| `internal/app/platformtools/{runtime,reads}.go`、`internal/room/tools_builtin.go` | 所选 Reads 已提供原生读能力，Host 与实际消费者并未覆盖所有需要的调用；普通工具／受管动作也有不同路径 | 补有实际消费者的窄转接并接入正常工具入口，禁止增加任意 HTTP／shell 或 manager 访问；两种执行方式各自沿原合同 |
| `internal/room/platform_notification_bindings.go`、`platform_connection_runtime.go` | 通知 HTTP 读取限定 GitLab；程序环境中的 ManagedProgram 仍来自 Scion 规则 | 同一已准入账号可借所属运行适配读／执行；程序供应事实按 provider 的可信装配投影，不把旧平台标志当作新平台权限 |
| `internal/web/assets/features/{connections,notifications,onboarding,members}.mjs` 与 `internal/web/platform-contributions.mjs.tmpl` | 平台自有模块已有挂载边界，但共享协调和生成模板仍有固定三平台调用／回退 | 平台贡献提供必需的连接／通知／成员视图与生命周期；外层静态装配可修改，共享业务不再加“其他就是某平台”的逻辑 |
| `build/recipe/{delivery,recipe,resources_selection}.go`、`scripts/package-profiles.mjs`、`internal/delivery/delivery.go` | 已知平台 keys 同时决定默认组合，模板选择值固定三平台 | 区分已知与默认集合，按静态贡献生成所选输入；增加可选平台不自动改变旧默认组合、包名或旧清单解释 |

**P6 必须保持原业务核心：** User／Space／Room／Membership 身份、连接登记与凭据 writer／lease、Calls、订阅持久状态、pending／正式收件后确认、Seq／消费／回执、动作 unknown、存储健康与关闭结清。新增平台原生逻辑及其临时进程归平台；共享机制不新增独立 registry、权限缓存、永久游标表或第二个关闭协调器。

**本阶段先覆盖已有能力形状：** 带账号连接／核验、成员工具启用、有界读取、原受管动作接点、成员通知配置及持久投递、显示／指引、静态装配和交付。不同平台的登录、原生配置、游标和请求不要求同构；新 Workspace、存储 Provider、全新动作语义、动态加载、热安装和插件市场不在 P6。

##### P6.2 贡献与宿主的最小合同

优先扩展现有 `Connection`、Tool／Reads、`NotificationApplication` 和前端贡献，不建第二份平台描述。具体字段名在各切片实现前按实际消费者固定，下面是必须形成的职责合同，而非已实现 API：

| 合同 | 平台负责 | 宿主继续负责 |
| --- | --- | --- |
| 连接与核验 | 规范化原生输入、列出可用认证方式、执行有界原生核验、解释主体与能力；可选的授权步骤／状态／取消 | 人类管理权限、服务身份、影响范围、操作／连接版本、私有根及 Begin／Query／Commit 的原结清顺序；平台不能拿到任意 writer |
| 成员工具 | 已支持的普通 ProcessAdapter 或 InternalOnly runtime、严格参数、原生输出／错误归一化、所需能力投影 | 成员绑定、确切 entry、账号快照、Calls、凭据使用句柄、取消和输出结束后的释放；无能力时明确拒绝 |
| 受管动作 | 在已有 ReferenceApplication／ActionCapability 中解释目标、输入及原生执行结果 | 原目标引用、授权／policy、最终 dispatch 重查、幂等动作 ID、回执及 unknown 恢复；普通 CLI 不自动获得这些保证 |
| 通知配置与视图 | 来源对应的严格 Config 解码、校验／默认值、原生恢复／同步和诊断投影；内部仍用具体类型 | 从当前 Catalog 选择 capability，核对人类／成员／target、observed version，沿原订阅 owner 提交，持久收件后才确认 pending |
| 前端与指引 | 连接／通知／成员的必要显示、字段、事件及 reset／dispose；本平台 Skill／help／消息展示 | 原设置导航、成员行、Attention、日期、观察作用域和消息容器；同一能力快照决定挂载，原未结写入不重发 |
| 交付 | 工厂入口、所选资源归属、需要的程序／依赖标识及静态接入元数据 | 既有配方／Build、依赖锁、准确 embed、打包和安装兼容；静态元数据不参与运行授权 |

共享路由只处理 Provider／Source 的中立身份、版本和生命周期，按当前所选贡献调用。原生配置／诊断可以采用有版本的受限载荷，但必须由所属平台严格解码、验证和投影；不把所有公共类型改成 `map[string]any`，不直接持久化浏览器提交的未校验 JSON。

连接／通知／工具的能力相互独立，缺少某项只表示该项不可用，不回退到另一个 Provider。不要把所有平台强迫装成同一个 CLI Runtime；在已有入口中增加确实缺失的读转接即可。原生读结果提交前沿原账号／凭据及成员版本复查，不以声明已选或客户端 Ready 替代准入。

**旧平台的接纳方式：** 用其现有实现适配新增接点，复用既有 schema、writer 和操作语义。旧 GitLab 公共 events／todos 配置不拆成两份，飞书原授权／发送和 Scion 原 CLI／Workspace 路径不被统一状态机替换。确有兼容消费者的旧字段／路由可作为窄适配保留，并与新入口指向同一实现；没有消费者的重复旁路删除。允许已有专属端点暂留，但新增平台不再要求扩展这些旧 Provider 的分支。

**静态装配允许变动：** 新增工厂 import、前端贡献 import／声明和资源／依赖元数据属于正常接入。P6 要消除的是共享业务中必须理解新增平台原生规则的改动，不要求编译期 Go／JS 自动发现任意包，也不将静态选择改成运行期插件加载。

##### P6.3 实施切片与依赖

P6a → P6b → P6c 顺序实施；共享接缝和 owner 的改动不并行复制。每批先固定“旧调用 → 所选贡献 → 原 owner 提交／结清”的实际路径，并记录删除的旁路、兼容入口和受影响样本。

| 切片 | 实施范围和真实调用 | 独立验收与停止点 |
| --- | --- | --- |
| **P6a：带账号工具完整接入（已完成）** | 补连接核验／可选原生授权步骤、成员工具投影及宿主缺失的窄读转接；由受控第四平台实现两个账号、连接设置最小 UI、成员绑定和只读工具，接入正常 HTTP／CLI／Web。旧平台适配仅改受影响路径 | 正常添加／核验连接 → 指定成员启用 → 确切 entry 执行／读取；账号切换、撤权、晚回包、取消／输出结清和重复提交保持；未选平台不探测程序或取私有根。通过可声明带账号只读工具扩展闭合，不提前声明通知或全部公开作者合同 |
| **P6b：通知配置到持久 Inbox 接入（已完成）** | 在同一受控平台增加严格 Config、Source／Runner、codec、默认值／视图与通知设置贡献；补共享通知／成员分派，使正常设置、同步、停用和恢复均到原订阅 owner。来源引用同时经现有 References／受管动作接点做一项已存在 operation 的受控调用验证 | 从人类配置入口建立订阅，worker 采集 → pending → 实际 Inbox 持久收件 → 来源确认，重开不重复；两个账号／成员不串用，版本冲突／容量／撤权／缺 codec／unknown／关闭保护保持。对应前端与 Agent 指引同期可用；不允许靠停服后写订阅文件通过 |
| **P6c：作者、前端与交付联合出口（已完成）** | 以独立 module 调用实际需要的后端公开声明／值／绑定；沿现有前端静态装配和资源规则接入其贡献。完成已知／默认集合分离、第四平台选择性资源／依赖和代表归档，复核旧默认身份；用新增第二声明或另一 Provider 标识验证入口没有硬编码测试平台 | 新增同类平台的 diff 只落在自身实现／贡献、测试及外层工厂／静态元数据；独立作者不导入 TeamX internal，不新增共享业务 Provider 分支／原生字段。默认、单选、排除、空选择的实际入口和资源闭合，组合升级与旧数据保护通过；三批通过才声明 P6 |

P6a／P6b 为普通产品路径提供最小可执行装配，不必等 P6c 的最终公开／归档结案。若现有构建或资源校验仍只接受固定平台集合，**必须在首次需要第四平台候选的切片补齐最小选择和已知／默认集合表达**，不能把使前面候选得以构建的合同拖到 P6c；后者负责消费方、归档和兼容的联合出口。

P6c 的独立 module 公开范围以 P6a／6b 已跑通的调用为准。可以在 public 包提供窄声明或已有值的别名，在内部一次转换到同一 Catalog；不让作者构造 manager／Store、传递内部锁回调或访问别的平台凭据。前端资源仍由受控静态装配列入精确输入，不开放任意目录复制或动态 JS 安装。若必须原样公开整个内部 Definition 或建立一般 OAuth／表单框架才能通过，先收缩具体合同并重新评估该切片。

##### P6.4 受控第四平台与验收证据

建议将验证平台放在 `testdata/` 的独立作者样例／夹具中，具体名称不写入共享生产分支，不加入默认 `builtin/platforms.Extensions()`。早期切片可由受控同仓装配消费，最终外部 Go module 只能导入公开包。该样例具有：

- 两个独立原生账号／profile、可变化的凭据版本及可观测的账号核验／取消过程；使用假的远端或假 CLI，不接触真实 Google 账号或现用凭据。
- 一个有界读取工具、一种通知来源及严格 Config／State／Input codec，正常的人类设置入口和成员绑定入口。
- 一个可解析来源／读取目标，以及一项既有 operation 的受控动作，用于复验原授权、最终重查、回执和 unknown 保护；不发明邮件发送协议。
- 自有最小连接／通知设置、消息投影、Skill／help 以及可识别的专属资源和受控程序依赖。专属字节能在未选产物中被检查排除。

验证必须走生产入口，夹具只模拟原生端行为：不能直接写 registry／订阅／binding 文件来绕过新管理合同；不能从普通 CLI 成功推导动作回执成立；不能从 DOM 隐藏推导资源字节已排除。现有 `testdata/external-tool`／`external-notification` 样例继续保留各自准确范围，不把其无账号／离线置入条件重新解释为 P6 已通过。

| 证据组 | 至少覆盖 |
| --- | --- |
| 连接和成员 | 正常配置／核验／启用、两账号及两成员隔离、主体变化、旧 observed version、取消和晚结果、权限缺失不切其他账号 |
| 工具与动作 | 所选入口发现／help／Skill、读结果完整性及分页、原 Call 生命周期、目标／绑定最终重查、重复 action ID、结果未知与重开只读恢复 |
| 通知和保存 | 正常 UI／HTTP 配置、后台实际运行、pending 提交失败不推进、持久收件后确认、响应丢失／重启去重、容量／停用／退役、缺 codec 先拒绝且保存树不变 |
| 前端 | 默认／仅第四平台／排除／空选择，桌面及手机；账号／成员／Room／服务切换，重复协调、abort／晚回包、Attention／日期和事件清理；聊天／Inbox 与历史只读回退 |
| 选择和依赖 | 公开 Compose／boot 构造默认／第四平台单选／默认＋第四平台／空集合；传递 Go 依赖、无未选程序／凭据根／worker、静态 JS／CSS、准确 embed、Skill 与专属资源内容 |
| 交付和兼容 | 旧三平台默认及旧 manifest 含义不变；第四平台可选依赖供应、原始／派生输入和归档摘要；代表目标上的实际归档、同组合接受／升级与跨组合拒绝；保存了第四平台数据后缺能力在修改前拒绝 |
| 扩展成本 | 另增同类声明时的明确 diff 允许范围；动态更换样例 Provider 标识后同一合同仍可用；共享生产逻辑没有测试平台名称／特殊字段，必要公共接口均有真实消费者 |

静态构建／资源矩阵可沿原验收器扩展为三平台加受控第四平台的 16 选择集合；业务、浏览器和归档以默认、第四平台单选、排除／空集合及受影响组合为主，不机械乘 OS／档位／认证模式。现有三平台依赖及默认包回归按影响补测，不能拿受控原生行为替代真实 OAuth／CLI 或正式发布。

源码结构、组件／integration／定向 race、独立 module、Chromium 和实际归档各自保存证据。完成记录必须写明相应目标／档位及 fixture 条件；没有运行的真实平台／模型／生产部署不写“通过”。

##### P6.5 默认组合、Gmail 交接与完成标准

**已知平台不等于默认平台。** P6 在原静态交付描述中明确默认选择，并向现有 Go／JS 消费者生成一致投影；旧三平台 entries 与相同 resource variant 的组合 ID 算法、默认包名、在线频道和跨组合拒绝规则保持。旧描述／旧全集包仍解释为原三平台，不能随着已知平台 keys 增加而膨胀。若需描述版本升级，保留有明确旧消费者的窄读取规则，不复制默认集合到多个实现。

受控第四平台由测试静态元数据选入，真实 Gmail 的程序版本／许可、资源归属与供应由 Gmail 阶段补充。P6 不产生真实 Gmail 凭据根、操作 handler 或默认能力广告；其可选装配机制和契约验收应足以让 Gmail 后续只增加所属实现／贡献与静态元数据。

[Gmail 方案](GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md)中列出的共享接缝、工具读转接以及已知／默认集合修正，作为 P6 的实际消费者输入；经 P6 交付后，Gmail G1／G2／G4 使用其正式合同，不再重复实施这些公共改动。该文尚未实施的示例 API 名和阶段职责在 Gmail 开工前按 P6 结果对齐。官方 CLI 是否支持增量、私有 profile／keyring 隔离、远程认证及 Google 端确认，仍由 Gmail G0／后续原生验证决定，不能用受控平台替代。

**P6 最终验收：** 新增一个具备已验证能力形状的平台时，改动只包括其原生实现／应用适配、自有前端和指引、工厂与外层静态装配／资源／依赖元数据；不再修改共享业务处理器的 Provider 分支、添加平台专用请求／视图字段，或复制原有状态机／writer。默认与排除行为、旧数据和取消／恢复安全均通过上述生产入口证明。

预计本阶段为中等到中高复杂度，主要成本是旧端点／DTO 兼容与作者合同验证；P6c 不应扩成一般资源打包器或完整 OAuth 框架。每批若只能新增转接却无法消除新增平台所必需的共享分支，先检查合同是否选错；需要搬迁持久 owner 或复制凭据刷新／关闭状态时停止扩大该批。

P6a、P6b 可各自形成停止点；两批均已到达停止点，见[账号工具记录](implementation/architecture/platform-account-extension.zh.md)及[通知扩展记录](implementation/architecture/platform-notification-extension.zh.md)。P6c 已通过完整作者／交付出口，见[完成记录](implementation/architecture/platform-author-delivery-extension.zh.md)。出现全新业务语义仍允许按真实消费者扩展合同，不承诺任意未来平台都永远零公共改动。不把“所有文件位于平台目录”“接口数量增加”或“没有品牌字符串”当成完成标准。

### 9.7 收益评估与停止规则

每个单元将以下对照附在实施记录，与第 4.4 节的当前差距及目标对应，不另建评分或长期指标系统：

| 要回答的问题 | 可复核证据 |
| --- | --- |
| 新能力是否少改公共代码？ | P1／P2 以最小外部工具、来源绑定或 DSH 工厂验证；P6 另以带账号第四平台的正常接入全路径和新增同类声明的 diff 验证。区分实现、装配、配置和共享业务处理，不只数文件 |
| 依赖是否真正可选择？ | P1a 检查通用包，P2r／P5 检查真实产品入口的 `go list -deps`；区分这两种结论 |
| 指引与资源是否跟随选择？ | 检查最终 Session 指令、能力介绍、任务 Skill／主题、帮助、工作流及 UI；P2r.1 证明有效内容，P5b 另证产物字节与资源归属 |
| 状态责任是否仍然单一？ | 原 owner、锁、writer、Calls、授权和关闭链前后对照；无重复可变缓存、双写或第二个 Actor |
| 行为与验证成本是否可控？ | 原入口及对应错误／撤权／恢复对照，新模块局部测试与必要跨模块验证；列明真实模型／平台／浏览器证据和未覆盖项 |
| 适配是否抵消了收益？ | 原分支／重复实现实际删除，剩余薄适配只有转换和装配；若需要大量内部字段回调，先收敛当前边界 |

如果下一项超出已审定单元范围，必须同时搬迁多个 owner、修改存储／消费协议或扩大到额外新平台／新后端，保留当前可运行停止点，另定具体准备单元。每项通过不自动要求开展下一项；暂缓工作及原支持功能有明确记录。日常服务切换和真实平台业务写入不属于本方案文本调整或纯工厂验证的成果。

### 9.8 与空间发布及其他支线的交接

空间阶段的当前状态、产品发布顺序和未关闭出口只引用[空间方案](WORKSPACE-AND-MULTI-USER-ANALYSIS-PLAN.zh.md)，不在此复制历史批次。S1／S2 的完成不推导 P3；认证、执行和普通打包的完成不推导 Gordis 接入或 P5。扩展主路线内部顺序按第 9.1 节执行，不要求空间／多用户发布等待它，也不要求先补齐整个 S5 才开始平台解耦。

- P2r.1／P2r.2 使用现有 User／Space／Room 身份、配置和资源作用域，原 manager 保持关闭协调权威；不为裁剪复制个人／多用户实现。部署限制仍是宿主策略，指引和 UI 必须反映限制，不借个人入口兜底。
- P3 独立选择、独立验收。原取消、并行等待、超时保留、重试结清与恢复后新实例合同保持；不强制转移到框架停止顺序，不要求执行／认证等模块同时插件化。
- P4b 随第二后端任务开展；后端、SRT 执行环境及输入持久接收证明分别核验。平台解耦不顺带开放 Codex、托管 Git 或尚未验收能力。
- P5 复用 S5.0 的打包机制；生成／裁剪组合是新的受限产物，只补其代码、资源、旧配置／数据及受影响的实际组合验收，不因共用流水线而自动继承全部发布声明。
- P6 承接已验 P2r／P5 的共同能力，用受控第四平台补完整接入；不修改原业务 owner 或继承真实认证／平台发布证据。Gmail G0 独立，原生 Gmail 实现消费 P6 结果；与空间阶段共享的文件顺序修改。
- Computer、认证、托管 Git、迁移等按各自已有合同与验收记录交接，不作为首次 P3 的试验对象或平台主路线新增前置。已完成工作不重做，未通过的真实平台／部署／容量出口不因文档更新被抹平。
- 共用实现和有效测试执行一次、分别记录证据。共享接缝的修改顺序协调；只在实现、依赖、策略、运行条件变化或出现失败／未解决缺口时定向补测，不默认重复 Room 整包、全仓或完整执行故障矩阵。

## 10. 验收、完成与后续任务

### 10.1 必需验证

- 公共合同不反向依赖实现，所选工厂决定依赖，生成入口不导入 TeamX internal。
- 工厂、Compose、帮助和装配检查零业务资源启动，不读凭据、不改数据。
- 默认完整、三种单平台、三种逐项排除及无平台八种集合下的实际指令／Skill／帮助／发现／UI 与有效能力一致；未连接仍可读接入指导，未编入能力无推荐／调用旁路，静态声明不代替授权与就绪。
- 类型、账号、成员权限分别核验，贡献清理不替代业务 owner 结清。
- JSON／JSONL、格式、目录锁、健康围栏、幂等、pin 和恢复行为保持。
- 默认平台／DSH 保留 History 图文／预算、输入证明、取消／恢复／轮换与关闭；复用第 7.1、7.2 节的兼容及结清合同，按影响执行 race 和恢复测试。
- 按第 8.2 节八种集合分别实际构建／检查依赖与所声明资源，逐平台排除、单平台独立及空选择都通过；各平台旧数据缺能力时明确失败且证据不变。
- P5 的证据还须关联规范化配方、生成入口、实际输入／派生资源、编译／签名／归档摘要及安装组合；验证漏包／错包、缓存隔离、旧清单解释与升级拒绝。第 9.6 节每批只声明自身停止点，不以中间产物继承最终资源／安装或正式发行结论。
- P6 必须从正常管理／成员入口验证带账号第四平台的工具和通知，独立 module 使用必要公开后端合同，前端及资源走原静态装配；验证新同类声明只需自身实现／贡献和外层元数据。不得以离线置入订阅、增加共享 provider 分支或测试平台特判通过；旧三平台默认身份和保存数据保护保持。

### 10.2 完成判定

| 完成项 | 可宣称的结果 |
| --- | --- |
| P0 | 当前基线、平台／Agent 各自进入条件与验证限制已记录；无生产扩展或裁剪实现 |
| P1a | 通用合同与内置实现分包；不代表产品已裁剪 |
| P1b | 最小外部工具通过公开入口实际装配与执行 |
| P2n／P2t | 已覆盖通知／工具的运行适配边界；不代表完整 Provider 已隔离 |
| P2r.1 | 1a／1b／1c 均通过：指引贡献、Agent／接入和消息展示随选择一致；不代表 Go／资源字节已裁剪 |
| P2r.2 | 飞书／GitLab／Scion 的 2a–2d 全部适用操作结案，八种平台集合公开产品入口构建／依赖／启动通过；单平台切片只记局部完成 |
| P3 | 选定服务的实际资源生命周期经 Gordis 薄适配接入，原 roomManager 业务关闭协议及 owner 保留；不代表全部平台迁移或多用户隔离，未完成不阻挡 S2 |
| P4a／P4b | 分别为工厂宿主合同、能力归属及受影响端到端出口；P4a 完成不自动完成 P4b，两者均不代表已支持 Codex |
| P5a | P5a.1a／1b 及 P5a.2／3 全部通过：配方／组合身份及元数据成立，八种平台集合和外部扩展实际构建，原流水线接纳同一产物并保留真实输入与摘要；P5b.3a 不作为其完成前置，不代表资源／裁剪安装包完成 |
| P5b | P5b.1–P5b.4 及其全部执行切片通过：交付合同与升级拒绝、三平台前端装配、资源机制预验及完整生成、八组合归档及原支持范围安装／旧数据联合出口闭合；core／standard 供应差异接通，full 保留独立门槛；不自动扩大全组合在线发布或升级范围 |
| P6 | P6a／6b／6c 全部通过：受控带账号第四平台经正常入口完成连接／成员工具、通知到持久 Inbox、原引用／动作保护、前端和可选交付；独立 module 的必要作者合同成立，新增同类平台不再修改共享业务 provider 分派／原生 DTO。真实 Gmail、任意新语义、动态插件和全部正式目标不自动纳入成果 |

完成范围分开判定：近期推荐单元完成，只表示相应扩展合同与适配已接入；三个既有平台的完整选择性交付要求对应 P1、P2r.1、三平台 P2r.2 联合出口和 P5，不要求未选 Gordis 运行服务完成 P3。只有实际经 Gordis 管理并通过验收的服务才称为 Gordis 插件；Agent 准备分支以 P4a／P4b 分别判定，不阻塞平台交付。所有保留入口使用唯一实际实现，旧重复路径删除。实施中的未迁平台／操作、未验证资源及组合明确列出；三个既有平台中任一个仍未解耦时，P2r.2／P5 的总体目标即未完成。新平台、独立历史产品和其他产品差异不自动纳入已完成声明。第二存储、RPC、Codex 和真实 Gmail 既非门槛，也不计入成果。

P6 是独立新增的完整平台扩展判定。P2r／P5 原完成条件仍只覆盖其声明的既有平台和实际目标；公开无账号 Tool／Source 样例或三平台八组合不自动完成 P6。P6 通过也不证明 Google CLI、真实 OAuth、邮箱增量或邮件发送已经可用。

保持现有功能和数据的兼容回退；外部扩展版本与配方留有记录。日常服务切换属于后续采用，不以重启或修改配置替代实现验收。

### 10.3 后续独立任务

推荐先实施新增 P6 的完整平台扩展接入，再按 [Gmail 平台方案](GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md)交付真实通知／工具；Gmail G0 可独立先核验，原提案中的公共接缝改动随 P6 交付对齐，避免两处重复实施。Codex 按 ACP 另定实现与真实验收范围。存储替换、跨进程插件与动态安装／热替换当前不排实施单元，出现明确需求时再设计，不维护待启用框架。

## 11. 本文状态

2026-11-30 方案复核基于 `3644910` 加既有工作树，第 9.0.3 节保留复核范围及历史证据。本次在同一基准上完成 **P2r.1a／1b**，分别见[平台指引贡献与有效资源读取](implementation/architecture/platform-guidance.zh.md)和[平台能力摘要与接入选择](implementation/architecture/platform-capabilities.zh.md)。公开贡献、所选 Catalog、内置正文、正常 Skill／主题／Workflow／专用 help 和外部作者样例已接通；定向组件、integration、race、架构边界及独立 module 通过。此前文档复核不替代本次验证，本次也不扩大原 P0／P1／P2n／P2t／P4a 的验收声明。

2026-12-01 在 `e7953bc` 加工作树上仅收紧 1c 设计：复用已存在的前端贡献入口，限定同步只读适配、信息完整性与 Agent 输入边界，明确内部增量交付及展示／执行能力区分。此次只修改方案并做文档校验，未实施 1c、修改提示词或执行真实模型／平台／浏览器验收；不增加已完成 1a／1b 的验收声明。

2026-12-01 在 `8eb9c13` 加既有工作树上实施 **P2r.1c 平台消息展示贡献**，见[实施与验证](implementation/architecture/platform-messages.zh.md)。聊天／Inbox 的标题、上下文、头像、原生正文和历史回退均接入同一选择事实，测试 Provider 经实际消费入口验证；公共 Markdown 保持安全渲染，Agent 正式输入和消费 owner 保持原合同。前端全套、受影响 Chromium 样本及定向 Go 回归通过，P2r.1 父里程碑闭合。

2026-12-01 在 `3499ae7` 加既有工作树上首轮细化 P2r.2，记录第 9.0.4 节的局部基线。后续按用户“各平台保留自身逻辑，自然共用的机制共享”准则重审第 6.1–6.4 节：将原 13 个细项合并为自然调用批次，保留各自平台流程，只计算运行绑定／类型归属／边界验证等新增成本；取消预设统一运行层与强制独立历史产品，新增第 6.5 节的必要迁移和兼容退场选择。P2r.1 完成状态保持，既有业务测试结果仅作原证据，本轮未重跑或扩大验收。

上述方案细化时推荐先做 **P2r.2a.1 所选账号核验与运行绑定**，再以 **2c.1 平台读取**验证同一边界，后续按第 6.4.6 节推进，最后进入 P5a／P5b。本轮仅更新方案并检查文档，没有引入运行框架、实施依赖裁剪、执行迁移、修改生产代码／提示词或日常服务，也未确定要转换的实际数据集合。其他工作树改动保留。

2026-12-01 在 `3499ae7` 加既有工作树上完成 **P2r.2a.1 的飞书账号核验与运行绑定切片**，见[实施与验证](implementation/architecture/platform-account-runtime.zh.md)。账号核验、auth 的发现／核验／权限检查及连接复用使用同一所选运行绑定；程序、存储和账号队列归飞书工厂，原版本重查、权限观察、通知恢复及 Calls 保留。当时建议接续 2c.1；该次成果仅覆盖飞书，按本次三平台目标重标为 2a.1（飞书）完成、2a.1 整批部分完成。其他平台／批次、整个 P2r.2 与 P5 均未完成，没有迁移日常数据、部署或执行远端业务写入。

2026-12-01 按用户明确要求再次调整全篇为**三个既有平台全部解耦**：第 6.2／6.4 节逐平台列出账号、选择、授权、通知、工具／动作／附件／Workspace 和历史责任，移除“另外两平台不随飞书迁移”的阶段豁免；第 8.2 节固定全部八种平台集合及外部扩展，第 9／10 节统一实施次序与完成判定。P2r.1 已有成果保持，2a.1 仅飞书完成。下一批为 **2a.1（Scion）→ 2a.1（GitLab）**，之后按三平台调用族接续；本次只调整方案和既有记录的范围标签，未更改生产代码／提示词、继续实施、执行迁移或部署，也未新增业务验收。

四个父级编号继续作为里程碑，各子单元分别验收。P3 保留实际收益门槛，P4b 随第二后端需求推进；近期平台通知／工具与长期所有差异组装分开。各项开工重新核对当前 HEAD、相关差异和可复用证据，不重做已完成阶段，不以旧场景通过代替当前组合验证。

第一阶段 R6a.2 的已完成声明仍限于原飞书 help／read／actions 调用族，其余调用族及 R6b 不因本次指引贡献改为完成。空间发布状态仍以其自身记录为准；1b 已进行真实 Chromium、临时 TeamX HTTP／CLI 和离线 ACP 验收；真实模型／平台和部署采用不在本次证据范围。

2026-12-01 后续完成 **P2r.2a.1（Scion → GitLab）**，见[实施与验证](implementation/architecture/platform-account-runtime-scion-gitlab.zh.md)。共同绑定改为可选能力束，三平台账号核验／观察均消费所选工厂，原 writer、flight／lease、Call 与原生账号协议保持。2a.1 整批闭合；2a.2／2a.3／2c.1 等后续批次及 P2r.2 联合依赖出口仍待实施，未部署、迁移日常数据或进行远端业务写入。

2026-12-01 在 `3499ae7` 加既有工作树上完成 **P2r.2c.1（三平台）**，见[实施与验证](implementation/architecture/platform-tool-reads.zh.md)。飞书消息／文档／保存目标读取、GitLab API／项目和普通进程、Scion 仓库／程序／私有凭据准备消费所选实现；核心保持原准确账号、OAuth lease、Call、版本重查、输出与撤权结清。CLI／HTTP／保存格式保持，无需迁移。定向组件、integration 与 race 验证见记录；2c.2／2c.3 及其他 P2r.2 批次、联合依赖出口与 P5 仍未完成，未部署或执行远端业务写入。

2026-12-01 在 `62d0f87` 加既有工作树上完成 **P2r.2a.2（三平台选择与候选查询）**，见[实施与验证](implementation/architecture/platform-selections.zh.md)。输入／草稿／原生候选／结果校验、分页、提交核验和摘要随所选声明，成员账号准入使用中立连接合同；原 source_seq、版本重查、并发赢家、取消／重启冻结回执、Call／OAuth lease 与 Scion Workspace owner 保持。保存 JSON 自然兼容，无需迁移。定向组件、integration、race 和三个 Chromium 样本通过；真实平台／模型、完整依赖排除与产品裁剪不计入本批。下一批为三平台 2a.3；未部署、迁移日常数据或执行远端业务写入。

2026-12-01 在 `62d0f87` 加既有工作树上完成 **P2r.2a.3（三平台完整连接与授权）**，见[实施与验证](implementation/architecture/platform-authorization.zh.md)。飞书 setup／登录／补权／退出、Scion 登录／凭据清理与 GitLab PKCE／应用所有权核验均消费所选能力；GitLab 服务应用目录／管理 CLI／共享回调随所选声明，OAuth 结果／错误和保存 DTO 脱离原生运行依赖。原 auth session、应用 Use、唯一 grant writer、token flight／lease、取消结清／unknown、订阅恢复与历史 JSON 保持。2a 成果组闭合；2b／其余 2c／2d、八种产品组合依赖及资源裁剪仍未完成。本批未部署、迁移日常数据或执行远端业务写入。


2026-12-02 在 `b06056f` 加既有工作树上完成 **P2r.2b（三平台四来源）**，见[实施与验证](implementation/architecture/platform-notification-application.zh.md)。所选 Source 绑定原账号运行实例及 Read／Execute；配置候选、成员范围、恢复、scope 和诊断／UI 原生解释归平台，纯配置值与运行包分离。原 GitLab 统一配置 writer、events／todos 独立进度、Scion Workspace 关联、Calls／OAuth lease、pending 与持久收件后确认及关闭等待保持；旧 JSON 自然兼容，无需迁移。后续为三平台 2c.2；2c.3／2d、八种联合依赖出口与 P5 仍待实施。本批未部署、迁移日常数据或执行远端业务写入；具体验证及全仓检查限制见实施记录。

2026-12-02 在 `b06056f` 加既有工作树上完成 **P2r.2c.2（三平台适用能力）**，见[实施与验证](implementation/architecture/platform-reference-actions.zh.md)。飞书／GitLab 来源解析、固定账号文字／图文动作及 grants／self evidence 接所选声明，GitLab／Scion Workspace 的原生核验、准备和执行归平台；Scion 未提供受管引用／动作并准确拒绝。原 Call、OAuth lease、pin／dispatch、动作账本、Workspace writer、撤权与 unknown 结清保持；CLI／HTTP／Agent 与保存格式无需迁移。定向集成和 race 通过，完整组件验证见实施记录；2c.3／2d、八种公开产品集合联合出口及 P5 仍未完成，未部署、迁移日常数据或执行远端业务写入。

2026-12-02 在 `b06056f` 加既有工作树上完成 **P2r.2c.3（三平台适用能力）**，见[实施与验证](implementation/architecture/platform-attachments.zh.md)。飞书／GitLab 图片定位、来源／账号关系核验和下载经所选 Attachments，聊天／Inbox 预览与 Room prompt、正式 inputs／history 材料共用同一解释；Scion 未提供原生附件能力并保持不误路由。原 Call、OAuth lease、预算、pin、读后及交付前重查和消费 owner 保持，HTTP／保存格式无需迁移。定向 integration／race、组件（明确排除一条既有 Lark→tool 边界失败）、主程序构建与 e2e 编译通过，其他扩大筛选超时限制见记录。本批未部署、迁移日常数据或执行远端业务写入；下一步为 2d.1／必要的 2d.2、八种公开产品入口联合出口，P2r.2 与 P5 尚未完成。

2026-12-02 在 `eba6b68` 加既有工作树上完成 **P2r.2d.1（三平台 codec 装配与普通离线读取）**，见[实施与验证](implementation/architecture/platform-saved-inputs.zh.md)。共享 GitLab 输入移除固定原生 codec 调用，打开、编解码、目录与正文均消费所选能力；Store 在原目录锁内、恢复／片段清理／附件回收前复用 Repository 只读校验三平台保存内容，缺必需 codec／不兼容 schema 或 unknown 动作能力时拒绝且文件证据不变。原正式消费、共享 grant、回执、目标与升级 journal 保持，格式无需变化。新增保存链、定向恢复回归与 race 通过，主程序构建、e2e 编译及架构导入检查通过；原平台边界失败与完整 Room 包超时限制见记录。本批未部署、迁移日常数据或执行远端业务写入；必要的 2d.2、八种公开产品入口联合依赖出口及 P5 仍待验收，不声明 P2r.2 完成。

2026-12-02 在 `eba6b68` 加既有工作树上完成 **P2r.2d.2（旧升级路径依赖退场与兼容验收）**，见[升级收尾记录](implementation/architecture/platform-upgrades.zh.md)。飞书旧 schema 的严格转换／解码改由所选 Source 升级贡献提供；GitLab 旧设置及代际核对复用所选订阅投影，升级消费者不再固定导入原生平台包。离线通知升级不绑定账号工厂或通知运行能力；原目录锁、备份、journal、unknown 围栏及重启恢复保持。三平台本轮无需新增格式转换；旧样本、所选能力、缺能力文件不变及中断恢复已定向验证。八种公开产品入口联合出口及 P5 仍待验收，不声明 P2r.2 完成；没有部署、日常数据迁移或远端业务写入。

2026-12-02 执行 **P2r.2 八种公开平台组合的联合入口／依赖扫描**，见[八组合记录](implementation/architecture/platform-matrix.zh.md)。独立 module 仅通过公开 Compose／boot 生成并构建八个入口；八组静态声明、离线 help、新根启动、Room 打开及平台／工具发现通过，进程正常退出，未执行平台 CLI、未出现未选平台私有目录。**七个裁剪组合仍经 Room 引入未选平台原生运行／OAuth／Scion Workspace 实现，联合出口未通过。** 发现按 2a.1／2a.2／2a.3／2c.1／2c.2 归回原调用族；2d.1／2d.2 不兜底。完整账号／通知／工具／旧数据组合验收和程序存在性探测证明仍未闭合，不声明 P2r.2／P5 完成。本轮只新增验收夹具与记录，没有修改生产代码、部署或迁移日常数据。

2026-12-02 根据八组合失败及当前实际调用链补充 **P2r.2e 联合出口编译依赖闭合设计**（第 6.6 节，未实施）。区分原生别名回引、未迁旧查询／读取及纯 Workspace 校验混包，复用现有 auth／settings、Selection、Reads、Workspace 合同；分 GitLab → Scion → 飞书三个可独立验收的平台批次，随后补齐八组合完整联合证据。原 2a／2c 业务 owner、权限／Call／lease／writer／恢复保持，不新增框架或预设迁移。本轮只修改方案并检查文档，没有实施生产代码、迁移日常数据或部署。

2026-12-02 在 `eba6b68` 加既有工作树上完成 **P2r.2e.1（GitLab 编译边界闭合）**，见[实施与验证](implementation/architecture/platform-gitlab-compilation.zh.md)。项目／分页／冻结成员 Project 改用无依赖纯值，读取接口复用 gitlabauth 合同，原生错误在所选 Accounts 投影到既有 ReadError，部署摘要改用 Registry 不可用合同；原 lease／Call／版本复查／writer 与保存 JSON 保持，无需迁移。排除 GitLab 的飞书＋Scion 公开入口及完整三平台入口均经独立 module 构建／新根启动通过；GitLab 原生运行、OAuth、builtin／应用适配可排除。组件、架构、定向 integration／race 与共享错误出口回归通过。2e.2／2e.3／2e.4 及 P5 尚未实施，不声明八组合完整联合出口通过；未部署、迁移日常数据或执行远端业务写入。

2026-12-02 在 `eba6b68` 加既有工作树及 2e.1 上完成 **P2r.2e.2（Scion 编译边界闭合）**，见[实施与验证](implementation/architecture/platform-scion-compilation.zh.md)。仓库／分页／创建证据与原名称规则归纯 types，settings 保留别名／委托；读取合同只保留列表方法，原通知凭据准备／错误解释及 Call／版本复查保持；成员来源常量使用 settings，Workspace Normalize 移入纯 config，后端保留委托。保存 JSON／schema 保持，无需迁移。排除 Scion 的飞书＋GitLab 公开入口及完整三平台入口均经独立 module 构建／新根启动通过，Scion 原生运行及 Workspace 后端可排除；组件、架构、定向 integration／race 和配置规则验证通过。2e.3／2e.4 及 P5 待实施，未声明八组合完整联合出口通过；没有部署、迁移日常数据或远端业务写入。


2026-12-02 在 `eba6b68` 加既有工作树及 2e.1／2e.2 上完成 **P2r.2e.3（飞书编译边界闭合）**，见[实施与验证](implementation/architecture/platform-lark-compilation.zh.md)。聊天／关系／消息请求与原确定性校验归纯 types，账号及能力消费改用 larkauth；人工／成员／Selection 查询共用所选 QueryChats，旧消息走可选 Reads.Messages，删除 Room 客户端桥和原生诊断分支。原账号／权限／Call／版本复查／writer／冻结回执及保存 JSON 保持，无需迁移。GitLab＋Scion 与完整三平台公开入口均通过独立 module 构建／依赖门槛／新根启动；组件、架构、定向 integration／race 通过。2e.4 和 P5 仍待实施，未声明八组合完整业务联合出口通过；没有部署、迁移日常数据或远端业务写入。

2026-12-02 在 `eba6b68` 加既有工作树及 2e.1–2e.3 上完成 **P2r.2e.4（八组合联合复验与结案）**，见[联合结案记录](implementation/architecture/platform-matrix-closure.zh.md)。八组公开 Compose／boot 入口全部通过依赖门槛、构建、新根启动和发现；受控 Bind／Start／Program、非法未选程序覆盖及私有目录检查补齐装配资源证据。七个非空组合分别保存账号／订阅并重开实际通知 worker，各来源交付及工具 help 通过；服务夹具显式传递所选 Catalog。复验原授权／lease、通知／工具／动作／附件及三平台离线／缺 codec 保存链，新增飞书 unknown 缺能力拒绝且保存树不变。最终业务回归 57 项顶层测试和定向 race 19 项顶层测试通过，P2r.2 里程碑闭合。初次失败记录保留，P5a／P5b 为后续；没有改生产实现、部署、迁移日常数据或执行远端业务写入。

2026-12-02 基于 `47e1104` 加既有工作树复核 **P5a／P5b 可行性与复杂度并补齐方案，未实施**。第 8.3–8.6 节明确窄 SDK 元数据支持、配方／组合身份、缓存与 manifest／doctor／安装校验、隔离资源编译及领域 owner 边界；第 9.6 节拆为 P5a.1–P5a.3 和 P5b.1–P5b.4，分别设置验收与停止点，第 9.1／10 节同步完成口径。默认发行命名／渠道及原安装范围保留，自定义组合独立标识并限定跨组合升级；八种平台集合的资源／归档联合出口保持。下一步为 P5a.1，本轮仅调整本方案并检查文档，没有修改生产代码、相邻 SDK、依赖、日常配置／数据或部署，未新增构建／安装验收。

2026-12-02 按阶段粒度复核进一步细化执行顺序，仍未实施。保留 P5a 三批／P5b 四批验收，P5a.1 拆为 SDK 窄增量 1a 与 TeamX 最小贯通 1b；P5b.1 拆为依赖／缓存 1a 与交付消费者／升级边界 1b；P5b.2 按 Scion → GitLab → 飞书三平台切片推进；P5b.3 拆为可在 P5a.2 后执行、最迟在前端拆分前通过的机制预验 3a，以及前端闭合后的完整资源生成 3b。P5b.4 主要联合验证已落地的合同，不集中补写升级逻辑。近期主线为 P5a.1a → 1b → 2 → 3，可独立停止；预验不阻挡 P5a 交付。仅修改本方案并检查结构与引用，未修改实现、相邻 SDK 或运行数据，也未新增业务／构建验收。

2026-12-02 完成 **P5a.1a**，见[SDK 实施记录](implementation/architecture/gordis-build-linker-sdk.zh.md)。Gordis Build 提交 `2752aef` 已由用户推送，固定版本 `v0.0.0-20261202100700-2752aefedf05` 下载及校验通过；独立 module 无 SDK 本地 replace，开发／发行 fixture 的元数据、编译 argv、输入与二进制摘要核对通过，构建器未进入产物依赖。本地完整 SDK 测试、race、vet 证据保留。P5a.1b 留待后续单独实施，TeamX 生产代码与依赖未改。

2026-12-02 完成 **P5a.1b**，见[TeamX 最小配方记录](implementation/architecture/teamx-build-recipe.zh.md)。独立构建 module 消费 1a 固定 SDK，规范化配方、稳定组合、来源／元数据、manifest 关联摘要和最小公开入口贯通。macOS ARM64 上无平台开发候选及干净标签发行取值夹具通过实际构建、静态检查、版本／输入／生成源码／binary 摘要及输出碰撞保护；本地源映射明确记录，不作为已发布 TeamX 解析或正式发行证据。构建模块普通／race／vet／模块校验及原准入、公开入口与架构定向测试通过；首轮验收器 XTestImports 误判及根宽筛选中断见记录。P5a.1 合同闭合，下一步为 P5a.2；八组合／外部扩展、原打包接纳和资源／安装仍未实施，未部署、修改日常数据或执行远端业务写入。


2026-12-02 完成 **P5a.2**，见[入口构建矩阵记录](implementation/architecture/teamx-build-matrix.zh.md)。同一配方生成／Gordis Build 路径实际构建八平台集合及飞书＋外部工具／Skill；依赖、元数据、公开帮助、真实成员指引读取和隔离根启动均通过。固定 SDK 空缓存获取与已发布 TeamX `v0.0.5` 无本地映射构建另验，当前 HEAD 尚未发布，不混同两份证据；旧版本只验固定解析／编译／静态装配。下一步 P5a.3；资源、归档、安装、签名、部署及真实平台／模型验收不在本批范围。


2026-12-02 完成 **P5a.3**，见[原流水线打包接纳记录](implementation/architecture/teamx-build-packaging.zh.md)。`scripts/package.mjs` 接纳确切 Build binary／记录，默认构建复用同一路径；所选 Go 辅助程序进入计划，真实生成入口／Go／embed 输入及 SDK 摘要与 manifest 关联。移除固定 TeamX 入口重复编译，保留原下载／缓存／签名／归档链。macOS ARM64 默认 standard 开发归档通过完整 smoke，实际主程序与 Build 交付摘要一致；自动默认候选、自定义 Scion 接纳及错目标／组合／档位／摘要／来源／元数据／生成入口／schema 拒绝通过。编译、签名后包内和最终归档摘要分别记录；真实签名／正式发行未执行。P5a 三批闭合，自定义归档仍拒绝，原全集辅助程序／资源及安装合同保留给 P5b；未安装、部署、修改日常数据或调用真实平台／模型。

2026-12-02 在 `3311c12` 加既有工作树上完成 **P5b.1a（依赖推导与缓存）**，见[供应与缓存记录](implementation/architecture/teamx-delivery-dependencies.zh.md)。三平台共用静态归属描述，辅助程序、所选 CLI／许可证、manifest 及构建侧预期校验贯通；本地 prepared 缓存和 CI 指纹按实际供应集合及输入推导。八集合 × 三档位投影、八集合 × core／standard 受控 CLI 归档组装和拒绝反例通过；另验实际空选择 standard、全平台 core、仅飞书 standard 的离线供应及相同集合缓存复用。默认 standard 实际开发归档通过完整 smoke，打包回归 124 项及独立 build module 普通／race／vet 通过。自定义归档仍拒绝，P5b.1b 消费者／升级、前端／资源和安装联合出口未实施；本批未签名、安装、部署或调用真实平台／模型。


2026-12-02 完成 **P5b.1b（交付消费者与升级边界）**，见[消费者与升级记录](implementation/architecture/teamx-delivery-consumers.zh.md)。smoke、doctor、服务归档及安装／程序／备份记录消费同一平台归属与档位投影；新合同核对组合、供应、程序、Build 关联与摘要，旧记录窄解释为默认全集，未知版本及跨组合拒绝。同组合版本更新和原备份独立恢复保留，自定义在线入口在下载前拒绝；旧备份夹带自定义程序在修改业务数据前失败。八组合归档夹具、doctor core／standard、缺／额外程序与身份反例、备份／恢复及原消费者回归分别验证；默认真实开发归档和完整 smoke 证据见记录。P5b.1 闭合，下一步 P5b.3a；资源、八组合裁剪归档及安装联合出口未完成，未签名、部署或修改日常数据。

2026-12-02 在 `71776d4` 加既有工作树上完成 **P5b.3a（资源构建机制预验）**，见[隔离资源记录](implementation/architecture/teamx-build-resources.zh.md)。同一 Gordis Build／公开入口／候选检查接通显式隔离编译视图；只导出所选 Go／embed 与规则输入，按清单生成准确 embed，拒绝未知 Go 改写、越界路径、原／派生漂移及输出覆盖。默认 118 个 Web 资源保持，普通／隔离编译输入完全一致；受控差异仅在独立夹具中增加一个旧通配符可达资源，派生输入和实际二进制均排除其字节。重复生成、真实本地映射、关联摘要、工作树不变与模块校验通过；组件／race／vet、Web 引用及打包拒绝回归通过。P5b.3 尚未闭合，下一步 P5b.2a；未实施平台前端切片、完整八组合资源生成或裁剪归档／安装，未部署或修改日常数据。

2026-12-02 在 `71776d4` 加既有 P5b.3a 和其他工作树改动上完成 **P5b.2a（Scion 前端切片）**，见[实施与验收记录](implementation/architecture/platform-scion-settings.zh.md)。Scion 连接／Issue 通知的专属 HTML／CSS、字段重置／校验和挂载清理归平台，经原静态贡献装配点按同一能力快照选择；共享连接／通知／Attention／日期与作用域协调器保持。385 项定向 Web 回归、桌面／手机六组真实 Chromium 受控页面、实际 embed 服务／引用及资源规则检查通过；排除组无专属 DOM／请求，卸载清空 PAT、中止仓库搜索并拒绝晚回填。全量回归最近 1016／1017 通过，剩余为同时修改中的浏览器返回导航测试，限制见记录。P5b.2 未整体闭合，下一步 P5b.2b；资源字节排除和裁剪安装仍待后续，没有部署、业务迁移或真实平台／模型写入。

2026-12-02 在 `71776d4` 加既有 P5b.3a／2a 和其他工作树改动上完成 **P5b.2b（GitLab 前端切片）**，见[实施与验收记录](implementation/architecture/platform-gitlab-settings.zh.md)。GitLab 连接／应用配置和 events／todos 通知的专属 DOM、样式、字段事件及挂载清理归平台，经原静态贡献按能力快照选择；保留独立频道状态、共用配置、OAuth 和通知读写协调。620 项定向 Web 回归、桌面／手机 × 默认／仅 GitLab／排除六组真实 Chromium、已迁 Scion 与聊天／Inbox 消息样本、实际 embed／资源规则通过。卸载清空 Secret、释放日期输入、中止项目搜索并阻止晚回填，未结配置不重发；未选组无专属 DOM／请求。P5b.2 未整体闭合，下一步 P5b.2c；没有实施字节排除、裁剪归档／安装、部署或真实平台／模型写入，其他工作树内容保留。


2026-12-02 完成 **P5b.2c（飞书前端及共享接点结案）**，见[实施与验收记录](implementation/architecture/platform-lark-settings.zh.md)。飞书连接／权限／通知表单、聊天选择、专属样式与生命周期归平台，三平台经原静态贡献按同一能力快照及部署许可挂载；共享协调不再访问飞书专属节点。卸载清理链接／二维码、事件／日期注册与读取，拒绝晚回填，保留原授权恢复及未结写入不重发。八集合装配、18 项新增生命周期、飞书桌面／手机三集合与已迁平台／聊天／Inbox 样本通过，完整 Web 1076 项及最后飞书定向 103 项通过，实际 embed／资源规则通过。P5b.2 整体闭合，下一步 P5b.3b；默认仍嵌入全集，没有实施资源字节排除、裁剪归档／安装、部署或真实平台／模型写入。

2026-12-02 完成 **P5b.3b（完整资源生成与八组合排除）**，见[实施与验收](implementation/architecture/teamx-selected-resources.zh.md)。原隔离机制扩展为显式 selected/v1 配方：同一平台集合生成静态装配、专属 HTML 模块树、CSS 引用及准确 embed，原／派生输入和 SDK 本地映射如实记录，打包盘点区分两份摘要。八集合加两组外部工具共 10 格的构建／依赖／资源字节／HTTP／Skill／打包接纳及 20 个 Chromium 页面通过；普通默认与所选默认实际编译输入一致，重复生成稳定。默认 standard 开发归档完整 smoke、原 3a 默认／受控差异及构建普通／race／vet、架构、完整 Web 1076 项和打包消费者 54 项回归通过。共享历史命名样式按真实跨平台消费者保留。P5b.3 闭合；P5b.4 八组合归档、原安装范围和旧数据联合出口待验，自定义归档仍拒绝。本批没有签名、安装、部署、日常迁移或真实模型／平台业务写入。

2026-12-03 在 `a88203da971f` 加既有工作树上完成 **P5b.4（本机归档、安装与兼容联合出口）**，见[联合交付记录](implementation/architecture/teamx-delivery-closure.zh.md)。自定义 selected/v1 归档沿原流水线放行，归档／锁／报告追加完整组合摘要，离线 ZIP 同步识别；默认命名、在线频道及原安装范围保持。macOS ARM64 上八集合 standard、全集／空集合 core 和同组合第二版本共 11 份真实归档通过完整 smoke；八组实际安装、停止、跨组合拒绝及安装程序的资源／Skill／16 个 Chromium 页面通过，core 真实安装拒绝、旧全集归档识别、同组合真实升级／备份恢复及缺 codec／unknown 等保存保护联合复验通过。主程序及辅助程序的实际输入补核通过，129 项打包回归、构建模块、服务／保存输入及定向 race／vet 通过。初次验收器与浏览器夹具错误及修正保留；所有临时 launchd 标签已停止，保留归档／摘要／收据，仅清理本轮可重建 payload。P5b 在本机目标闭合；其他正式目标、签名／公证和正式发行仍按各自产物门槛验收，没有日常部署、数据迁移或真实模型／平台业务写入。


2026-12-03 完成 **P5b.4 Linux 服务关键差异功能补验**，见[记录](implementation/architecture/teamx-delivery-linux.zh.md)。按实际 GitLab＋飞书＋Scion、standard／selected/v1、多用户 SRT 组合收敛，复用通用八组合证据。两份原生 Linux amd64 开发归档及完整 smoke、程序／SDK／实际输入摘要核对通过；最终独立一轮在普通 UID 的真实 systemd 中完成冷安装、升级前后真实 SRT／DSH／ACP 建立和正常退出、同组合版本升级、备份恢复与停止，未发送模型 turn。排除归档拒绝及旧数据样本保护另有收据；早期夹具错误及一次未定性的隔离 SRT 启动失败保留，最终结果不拼接失败轮次。只新增验收工具和记录，现有 Linux 服务的 PID、启动时间、物理程序及单元摘要保持不变，没有日常升级、重启、迁移或第三方写入。补充归档矩阵保留，但不要求各 OS 无差别重跑；不扩大为全目标正式发行或稳定性放行。

2026-12-03 在 `7fd4b63` 加当前工作树上补充 **P6：完整平台扩展接入闭环（待评审，未实施）**。明确既有三平台可选实现／交付与完整新平台扩展的不同出口；记录连接／成员／通知分派、工具宿主读转接、前端协调及已知／默认集合的实际缺口。第 9.6 节增加 P6a 带账号工具、P6b 通知配置到持久 Inbox、P6c 作者／前端／交付联合出口，要求受控第四平台从正常管理入口接入，并验证新增同类声明的 diff 不包含共享业务 Provider 分支或原生字段。同步目标、状态表、完成判定和 Gmail 交接；保持原 P2r／P5 验收、业务 owner 及发布边界。本次仅修改本文并检查结构、引用和差异，没有实施 P6／Gmail、修改其他方案或运行配置，也未新增业务／浏览器／真实平台验收。

2026-12-03 在 `7fd4b63` 加既有工作树上完成 **P6a（带账号只读工具完整接入）**，见[实施记录](implementation/architecture/platform-account-extension.zh.md)。可选 profile 引用编辑由所选 Catalog 投影，正常连接登记／核验和成员工具沿原 owner 提交；成员绑定不再假设 Provider 与 ToolType 同名，Host 补齐所选消息读取并在结果返回前复查账号／版本。受控第四平台两账号／两成员及另一 Provider 标识通过 HTTP／成员 CLI、准确工具入口、Skill／help、分页、重复／旧版本、重开、权限拒绝不切账号、取消／晚结果和输出围栏。25 项 integration＋race、1071 项 Web、组件／架构／vet、默认及受控候选构建与依赖检查通过；桌面／手机真实嵌入页面配置后，实际候选 CLI 使用原服务签发的执行凭据读取同一绑定，联合 race 通过。早期验收脚本路径／导航／等待和执行凭据缺失的修正保留。P6a 使用方案允许的同仓装配，不扩充 Build 交付 keys；P6b／P6c 的通知、独立作者、已知／默认集合和裁剪交付仍待实施。没有部署、日常迁移或真实模型／平台调用。


2026-12-03 在 `7fd4b63` 加既有 P6a 工作树上完成 **P6b（通知配置到持久 Inbox 接入）**，见[实施记录](implementation/architecture/platform-notification-extension.zh.md)。所选来源贡献严格配置、默认值／视图和固定轮询编辑器，普通人类／成员入口沿原订阅 writer、版本、pending／正式收件后确认及 worker 结清运行。受控第四平台两账号／两成员、另一 Provider 标识、实际后台收件及重开去重、候选／确认失败、容量、账号替换、缺 codec 和原受管 `object.comment` 的去重／unknown 恢复已验证；实际嵌入页面桌面／手机均通过。Web、组件、架构、资源、定向 race、构建／依赖检查及较宽旧回归的超时限制分别见记录，不扩大为完整旧 Room 包联合通过。P6c 的独立作者、已知／默认集合、专属资源与裁剪交付仍未实施；没有部署、日常迁移或真实平台／模型调用。


2026-12-03 完成 **P6c（独立作者、前端与交付联合出口）**，见[实施记录](implementation/architecture/platform-author-delivery-extension.zh.md)。公开 `Extension.Accounts`／`platform/account.Declaration` 进入同一 Catalog，原 P6a／P6b 产品验收也改走公开声明。独立 module 与 SDK 外部工厂候选、16 种平台选择＋默认入口、专属资源与原始／派生摘要、旧默认身份、3 个旧资源格式候选均通过；macOS ARM64 的 2 份 core／2 份 standard 真实开发归档，以及 standard 接纳／core 安装拒绝和同组合／跨组合边界通过。17 项 integration＋race、真实桌面／手机配置与独立作者 SDK CLI、持久 Inbox／动作恢复、1076 项 Web 及组件／架构／Build／vet 通过。P6 在已验证的能力形状上闭合；Gmail 原生能力、其他正式发布目标／档位、日常部署和迁移均未由此实施。
