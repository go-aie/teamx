# TeamX 平台完整模块化与按需交付方案

状态：**M1、M2a—M2d、M3.1、M3.2、M3.2L、M3.3、M4 已实施；G 未实施**。方案日期：2026-12-03；实施、M3 冻结及 M4 出口日期：2026-12-04。M3.3 冻结平台合同，M4 单独完成默认产品、兼容消费者和真实归档安装／升级／恢复；两阶段的证据与范围分别留在各自记录。

M1 的实现、删除路径与验收范围见[实施记录](implementation/architecture/platform-modularization-m1.zh.md)；Scion 完整边界见 [M2a 实施记录](implementation/architecture/platform-modularization-m2a.zh.md)。GitLab、飞书、Gmail 的本地阶段出口分别见 [M2b 实施记录](implementation/architecture/platform-modularization-m2b.zh.md)、[M2c 实施记录](implementation/architecture/platform-modularization-m2c.zh.md)、[M2d 实施记录](implementation/architecture/platform-modularization-m2d.zh.md)。M3.1 的公开账号访问、共用进程机制、独立 module 与生命周期验收见 [M3.1 实施记录](implementation/architecture/platform-modularization-m31.zh.md)。M3.2 的同型来源、原 Workspace owner、独立作者及所选资源验证见 [M3.2 实施记录](implementation/architecture/platform-modularization-m32.zh.md)。M3.2L 的实际 Linux 装配、跨 Space 隔离、普通 UID／SRT 及结清验证见 [M3.2L 实施记录](implementation/architecture/platform-modularization-m32l.zh.md)。M3.3 的最终 16 组合、作者／第二同型消费者、状态恢复及 Linux 输入关联和冻结合同见 [M3.3 实施记录](implementation/architecture/platform-modularization-m33.zh.md)。M4 的产品默认值、包名／旧 core 兼容、真实归档及 macOS／Linux 隔离安装与恢复见 [M4 实施记录](implementation/architecture/platform-modularization-m4.zh.md)。以下分析基线与设计评审记录保留其原时间含义；M3 与 M4 的出口分别验收。

当前复核基准：HEAD `6b4dce0afe28` 加当前工作树，Gmail 已在该提交进入主线。初稿基于 `f22b571b2ac2` 加当时工作树，本次按新增 Gmail 的实际消费者收紧设计；不是仅针对一个干净提交的分析。实施前须重新确认相关改动及其归属。方案编写轮仅调整本文；随后按用户指定范围实施 M1，未修改发行配置或日常服务。

## 1. 决策摘要与实施范围

建议参考 qi 的**能力归属、依赖方向、纯组合和资源所有权**，在现有 TeamX 上完成平台完整模块化。先解决平台业务、API、CLI、前端和依赖的共同选择边界，再单独评估 Gordis 运行时管理。

推荐主路线：

~~~text
M1 一条读取链验证贡献式装配
  → M2a Scion 完整边界
  → M2b GitLab 完整边界
  → M2c 飞书完整边界
  → M2d Gmail 现有能力对齐
  → M3.1 账号访问与独立作者贯通
  → M3.2 贡献接点与合同收口
  → M3.2L Linux 多用户差异组装收口与补验
  → M3.3 联合验收与接口冻结（M3 出口）
  → M4 默认产品配方与交付消费者

G Gordis 运行时资源适配：另行选择，不是 M1—M4 的前置
~~~

M1 和每个 M2 单元均须交付正常入口的实际行为，并删除被替代路径；不设置只有接口、目录或清单而没有消费者的基础阶段。M2 顺序按共享接点串行推进；实施中可以调整单元内部切片，但不得把授权／取消／恢复拆成无法独立验证的半条流程。

M1 是已有接点较明确的首批试点；M2a—M2d 是各平台的完成里程碑，不是要求一次迁完的平台大批次。授权／Workspace 等高风险调用族按第 9 节先固定具体提交点、锁和完成句柄，再沿完整流程交付。M1 通过后，以实际删除的核心分支、保留的业务行为和新增协调成本校准后续设计，不把整个方案视为接口细节已经全部定稿。

2026-12-04 在 M1／M2a 后已做有限收敛：普通查询的公开合同只保留搜索、分页和候选结果，精确核验回归 Selection／成员配置操作；明确 Scion 现有协议适配与公共能力的边界。当时安排账号访问机制和按来源选择的 Workspace 接点随真实消费者完善；M2a—M2d 后的剩余项按下述 M3 分工执行，不再视为待实施的 M2 工作。

M2a—M2d 完成后的复核结论：主要平台职责已归所选应用，后续重点是让实际作者验证边界并删除过渡封装。M2b 已有按所选运行时绑定的 `AccountHTTP`，M2c 的 Directory 已将 Query／Verify 分开；当时尚有 Scion 查询的 Selection／通知依赖、公开查询接线及单一贡献接点需要收口，均纳入 M3，不另开全面重构阶段或推迟到 M4。M3.1 已贯通公开 HTTP／CLI 访问并解除查询的通知依赖；M3.2 已由第二同型贡献收口来源查找与静态装配；M3.2L 已补齐 Linux 多用户差异证据，M3.3 已完成联合冻结，M4 已消费该合同完成默认产品和实际交付验收。

M3.1 的本地出口不包含 Linux 服务验证。M3.2L 已补齐新账号访问与贡献查找在 Linux 多用户／SRT 装配中的差异证据；本批未暴露生产接线缺口。M3.3 已关联最终源码和候选并冻结合同。实际归档安装、升级与备份恢复已由 M4 单独验收，不以打包档位代替部署模式验证。

本文目标是：

1. 构建未选择某平台时，排除其业务实现、专属 API／CLI 处理、原生客户端、helper、专属前端／Skill 和独占依赖。
2. 新增相同能力形状的平台，以平台包和外层静态装配为主要变更，不再修改公共 Room 业务分派。
3. 已选平台仍使用当前身份、权限、提交、幂等、恢复和结算合同。
4. core 默认只提供基础协作；standard 默认带原三平台及所需 CLI；full 在现有支持范围内增加 Git 运行依赖。

本轮设计不包括重写 Room／Actorx／Inbox／History、替换 DSH／ACP、改存储后端、通用热插拔、插件市场、任意第三方代码沙箱，或把所有对象都转换为 Gordis Plugin。内置 Computer 等非平台固定能力不在此次裁剪目标内；core 的“基础”指不带外部平台集成，不额外改变现有固定基础能力。

## 2. 当前代码与差距

本节保留初稿、M1 实施前的分析基线，包含现已迁出的处理器和文件；用于理解改造动机，不作为当前待迁移清单。M2a—M2d 后的当前接点、保留差异与剩余工作以第 9 节 M3 表及子单元为准。

### 2.1 已有基础可复用

| 当前位置 | 已有职责 | 本方案处理 |
| --- | --- | --- |
| [公开 Extension](../extension/extension.go)、[内部组合](../internal/app/extensions/compose.go) | 静态声明、名称校验、显式空组合、唯一 Catalog | 保留入口，补齐实际需要的贡献形状 |
| [平台 Catalog](../internal/app/platforms/catalog.go) | Connection、Tool、Source、Selection、References、Workspace、Attachments 等声明 | 保持唯一运行目录，不增加第二套平台注册表 |
| [公开账号合同](../platform/account/account.go) | 账号工具、读取、通知及部分引用／动作扩展 | 逐操作族补齐作者可用边界 |
| [平台工厂](../internal/app/builtinplatforms) | 各平台原生规则和适配 | 成为平台应用实现的归属地 |
| [Calls](../internal/app/platforms/calls.go)、[调用桥](../internal/room/platform_call_lifecycle.go) | 准入、取消、完成回执、成员变化与等待 | 保留业务权威，供平台窄适配调用 |
| [SpaceRuntime](../internal/room/space_runtime.go)、[关闭协议](../internal/room/runtime_shutdown.go) | Space 隔离、Room／worker 关闭和所有权保留 | 保留为业务生命周期权威 |
| [配方构建](../build/recipe/build.go)、[入口生成](../build/recipe/generate.go) | Gordis Build、所选 Extension、输入和产物记录 | 复用，不引入运行时构建器 |
| [资源选择](../build/recipe/resources_selection.go)、[前端贡献模板](../internal/web/platform-contributions.mjs.tmpl) | selected/v1 的静态 import、资源和 embed 生成 | 扩展现有规则，不增加动态 JS 加载框架 |
| [交付策略](../build/recipe/platform-delivery.json)、[包侧投影](../scripts/package-profiles.mjs)、[运行侧投影](../internal/delivery/delivery.go) | 所选 helper／CLI、组合身份、交付校验 | 保留单一静态来源并补产品默认配方 |

### 2.2 仍然存在的耦合

1. [Room 路由](../internal/room/management.go)直接引用飞书读取、GitLab 项目、Scion 仓库等处理器。
2. [连接分派](../internal/room/platform_connect.go)及各平台授权文件仍包含原生输入、会话和结果处理；roomManager 持有 larkAuthSessions、gitlabAuthSessions、scionAuthSessions。
3. [成员配置](../internal/room/platform_member.go)、[保存记录](../internal/room/platform_member_store.go)、[CLI 参数](../internal/room/platform_member_cli.go)仍包含平台专属字段、解释和分支。
4. [连接持久记录](../internal/room/platform_connect_store.go)直接包含飞书授权目标、权限检查与 GitLab 实时 Setup 类型。部分字段仅为实时投影，不能在移动时变成新的持久字段。
5. 公开账号扩展尚不等同于全部内部 Definition；Workspace、Attachments 等仍有专属接点。
6. 配方的 profile 控制依赖供应，省略 platforms 仍选择原三平台；core 不随包带 CLI，但默认仍编入平台能力。

本会话进行了一个独立空组合入口的实际编译：extensions check 返回空 extensions／tools／notifications，但 go tool nm 仍检出 serveLarkAuth、serveLarkRead、serveGitLabAuth、serveGitLabProjects、serveScionAuth、serveScionRepositories。检查 boot 的生产依赖也能看到平台纯值／授权合同和 41 个按文件名识别的平台专属 Room 文件。这是确定差距的探针，不是 M1—M4 的实施验收，也没有制作新的发行包。

当前架构测试通过可以与上述结果同时成立：它重点限制原生实现包的回引，尚未要求迁出 Room 包内的全部平台业务。不能据此否定原 P2r／P5／P6 范围内的成果，也不能继续扩大其“完整排除”含义。

开工清单不能只依赖 platform_{provider}_*.go 文件名。以下公共消费者也有实际 Provider 引用，必须逐个分类为平台算法、通用机制或中立历史字段，并在所属 M2 单元收口：

| 消费者 | 核对重点 | 主要归属 |
| --- | --- | --- |
| actions_agent_view.go、tool_entries.go、tools.go | 目标／回执投影、精确工具绑定、授权解释 | 所属平台 M2；通用动作／Calls 留核心 |
| shared_inbox*.go、shared_input_reader.go | GitLab 来源识别、共享输入分组与成员准入 | M2b；持久输入和消费 owner 留核心 |
| member_notifications_upgrade.go、platforms.go、platforms_http.go | 历史升级、连接类型和查询／配置分派 | 对应 M2；原升级与版本合同保持 |
| config.go、space_server.go、user_management.go | 部署 GitLab 配置及托管应用接点 | M2b；部署身份与访问控制留原外层 |
| workspace_backend_config.go、workspace_git*.go、workspace_directories.go | Scion 后端与公共 Git／目录规则的区别 | M2a；公共 Git 不随平台无条件裁掉 |
| space_directory.go、space_reset_storage.go | 平台私有目录和凭据引用的处理 | 对应 M2；保留原 Space 重置／目录安全协议，不扩成重置功能重写 |

这张表是当前接点提示，不是仅允许修改的文件清单。每批用实际调用／依赖图补全，纯路径名称或历史 Provider 值可以保留；不能以文字搜索零命中代替职责验证。

### 2.3 从 qi 采用什么

参考本地 qi 的 [application.Compose](../../qi/kernel/boot/application/application.go)、[依赖边界规则](../../qi/kernel/scripts/boundary.py)、[工具插件](../../qi/builtin/tools/fs/plugin/plugin.go)和[共享 Host](../../qi/kernel/boot/internal/hostruntime/runtime.go)：

- 声明与激活分开，静态检查不读取凭据、创建目录、探测 CLI 或启动 worker。
- 核心依赖能力合同，具体插件依赖核心合同，外层入口负责选择；核心不导入具体平台。
- 平台代码、入口、资源和独占依赖具有明确归属，并由实际生产闭包验证。
- 资源明确登记所有者，取消与物理完成分开；新运行代际不复用已经停止的对象。

TeamX 已有自己的业务 owner 和执行模型。采用这些约束，不要求复制 qi 的 Profile 格式、Agent Loop 或所有服务拆分。

## 3. 完成标准与固定约束

### 3.1 平台是选择上界

平台是完整能力包；API／CLI 是它的访问入口或实现依赖。一个平台可以只通过 API、只通过 CLI，或两者共同实现，不要求每个平台实现全部能力族。

~~~text
平台声明
├── 业务规则、原生类型与协议实现
├── 连接／授权、读取／选择、工具／动作
├── 通知、引用、附件、Workspace（实际支持的部分）
├── API／CLI 入口及必要参数解释
├── UI／Skill／专属资源
└── helper、CLI、独占第三方依赖
~~~

只在构建时未选择平台，才要求物理排除。已编入后未连接账号、部署禁用或成员未授权，是运行时准入状态，不改变二进制。调整构建选择需要重新构建；本方案不支持运行时从不存在的代码恢复能力。

通用 HTTP／CLI 服务、持久输入 envelope、Room 身份、账号标识、历史降级展示，以及多个已选能力共享的库可以保留。平台品牌字段可以作为历史数据值出现；平台专属处理器、校验算法、授权流程不能借“历史兼容”留在核心。

### 3.2 保持唯一权威

| 事实／资源 | 唯一权威 | 平台能做什么 |
| --- | --- | --- |
| 构建选入的能力 | 同一 Composition → Catalog | 提供纯声明 |
| 部署许可、User／Space 绑定 | 原部署／访问控制 | 读取已裁定的上下文，不自行扩大权限 |
| 成员、账号绑定和版本 | 原 Room／registry owner | 返回平台候选或原生核验结果 |
| 凭据保存、刷新协调、lease | 原凭据／OAuth owner | 实现原生协议，使用已准入访问能力 |
| 通知配置、进度、pending、正式收件 | 原 notification／输入 owner | 严格解码、转换和执行所属来源 |
| 操作记录、续办投递、动作账本 | 原操作／followup／action owner | 生成原生结果，不直接写账本 |
| 在途工作、撤权与结清 | 原 Calls 及所属 worker 完成回执 | 登记取消和真实完成 |
| Room／Space 关闭及目录释放 | 原 shutdown／SpaceRuntime | 按协议停止自己的资源并报告结清 |

不新增第二套账号、订阅、操作持久目录或全局服务 locator。平台不得持有 Store、roomManager、service、内部 mutex，或通用“执行任意提交回调”的锁入口。

### 3.3 默认保留行为与存储合同

现有 API 路径、CLI 参数、JSON 字段、操作 ID、版本比较、ResultVersion、稳定 DeliveryID、pending、unknown、续办消费及确认语义保持。移动 Go 类型不等于修改 wire／存储 schema。

平台差异保留在平台包：GitLab OAuth／应用来源、飞书 CLI profile 与权限、Scion repository／Workspace、Gmail 原生 OAuth／邮件协议分别维护。不把它们压成一种登录状态机或任意 map 请求模型。

### 3.4 控制核心新增复杂度

- 复用现有 Selection、AccountRead、Calls、registry、NotificationApplication 等已形成的边界；只有真实消费者无法覆盖时才补窄合同，不预建通用读取／操作框架。
- 每个切片同时列出新增接口和被替代的处理器、分支、会话字段及装配路径。允许必要的胶水代码增加，但不能留下新旧并行实现，也不能只把原函数包在数层回调中。
- 不新增重复持久状态、全局 locator、第二套任务／会话管理器或业务权限事实源。共用机制是否保留按实际消费者判断，不按名字是否含 Provider 判断。
- API／CLI 贡献只表达当前固定入口和请求适配；公共作者合同只公开实际有消费者的能力。运行时服务图 G 独立，不为了模块化扩大到整个核心。
- 保留有实际职责的声明、Catalog 规范化、Space 绑定与单次调用访问边界；只清理无生产消费者的包装、重复投影和无关能力前置。GitLab 浏览器 OAuth、飞书 profile／grant、Scion PAT、Gmail loopback OAuth，以及耦合／范围／独立通知不强制合并。不得通过统一授权状态机、增加模式开关或删减生命周期检查来追求接口数量下降。

## 4. 目标结构与装配

### 4.1 依赖方向

~~~mermaid
flowchart TD
    Entry[产品入口与构建配方] --> Compose[Extension / Compose / Catalog]
    Compose --> Core[Space 与 Room 核心宿主]
    Compose --> Selected[所选平台应用实现]
    Core --> Contract[中立能力与宿主合同]
    Selected --> Contract
    Selected --> Native[所属平台原生实现]
    Build[构建与交付工具] --> Entry
~~~

图表示依赖和静态装配，不表示业务请求必须经过构建器。核心通过已绑定的能力接口调用平台。平台通过窄宿主合同请求原 owner 执行准入、访问和提交，不反向导入 Room。

建议目录归属如下；复用现有目录，不为排版创建新 module：

| 位置 | 目标职责 |
| --- | --- |
| platform/account | 带账号平台的公开贡献和窄宿主合同，按实际能力拆文件 |
| internal/app/platforms | 唯一 Catalog、声明校验、能力查询与不可变绑定计划 |
| internal/app/builtinplatforms/{provider} | 平台应用流程、DTO 严格解释、专属 API／CLI 贡献、业务投影 |
| internal/platform/{provider} | 原生协议、客户端、来源／codec、平台领域算法 |
| internal/room | 通用 framing、主体与版本准入、操作 owner、持久提交和业务关闭 |
| builtin/platforms/{provider} | 对外纯 Extension 工厂 |
| internal/web/assets/features、styles | 现有平台前端实现；归属在 resources.json 中明确 |
| build、scripts、packaging | 静态选择、资源派生、依赖供应与交付校验 |

公开合同沿现有 Extension.Accounts／account.Declaration 演进；Tools、Notifications 的独立无账号用法保持。内部 Definition 继续是唯一规范化结果。内置和外部能力共用规范化／绑定管线；需要独立作者使用的同类能力经公开合同进入，不要求把全部内部合同公开。部署控制等可信内置装配可以保持内部入口，但不得另建业务 owner 或复制一份普通平台实现。

不一次公开完整内部 Definition，也不为了外部作者暴露 manager／writer。当前合法的中立类型薄别名可以保留；新合同的生产闭包不能经别名重新带入 Room、具体平台或构建工具。造成反向依赖的类型只在所属操作族实施时迁到中立 owner。

**避免现有别名形成循环依赖。** 当前 platform/account 已导入 internal/app/platforms，后者不能反向导入 platform/account。M1 的最小实现沿用现有方向：中立应用合同定义在 internal/app/platforms，platform/account 通过可供外部作者构造的薄别名／适配公开，internal/app/extensions 负责转换到唯一 Definition。这里的中立合同不依赖 Room 或具体平台。若某个后续合同确需独立公开 owner，必须将相关定义整体迁入不依赖上述两包的叶子包，再让双方依赖它；不复制两套 DTO，不顺便搬迁全部公共 API。

### 4.2 运行时绑定

Compose 校验完整描述；启动时从同一 Catalog 构造选定平台的应用对象，再绑定必要宿主能力。绑定只发生一次，不按请求创建平台注册表。

应用对象按 Space 隔离；一个平台在同 Space 的账号、Room、Member 仍由现有身份区分。不要按平台构造独立 SpaceRuntime，也不要把多用户平台状态放入进程全局变量。无资源的纯转换器无需 Start／Stop。

迁移期间可以有已迁／未迁能力，但同一操作只能有一个生产 owner。旧路由或旧命令如需保留兼容，必须转发到同一新实现，不再执行第二份流程；所属单元退出前删除临时双分派。

## 5. 核心与平台之间的操作合同

以下是接口职责和数据流设计，类型名称为建议；实施时在 M1 真实消费者上固定签名，后续按实际调用增加可选能力族。不得只凭本文先实现所有未来接口。

### 5.1 读取／查询：先复用现有 Access

**M1 复用已有查询函数和访问能力，不新增 ReadOperation／ReadAccess 等平行模型。** 以下表格记录 M1 的迁移起点：GitLab 的 SelectionQuery 调用 ListProjects／GetProject，Room 的 querySelection 提供 Call、已准入访问和结果复查；M1 已补齐原项目入口的静态描述与请求适配。后续收敛继续保留其算法和生命周期边界，当前待实施范围见 M3.1。

| 当前部分 | 迁移处理 |
| --- | --- |
| GitLab 应用包的 SelectionQuery、ListProjects／GetProject | 复用原生查询和分页／搜索解释；相同操作不写第二份算法 |
| SelectionAccess、AccountRead、已有 Call 桥 | 复用同一账号／lease／执行边界，不新增另一套访问状态 |
| listGitLabProjects 的人类／成员准入、busy、版本检查 | 保持各入口原有合同；共同部分可提取，但不能直接套用另一个入口的准入 |
| 原项目 HTTP／成员 CLI 的固定请求和响应 | 使用小的静态装配与请求适配，保留字段、错误和分页语义 |

这里复用的是查询能力，不是选择卡片的业务状态机。普通列表查询不得为复用 querySelection 而创建／保存 platformSelection、要求原本没有的 SourceSeq，或改变人类与成员的身份条件。若现有函数混合了选择操作上下文，只提取已准入查询部分，不制造假的选择记录。

普通查询公开 `Query` 仅含搜索和分页，`QueryResult` 仅含候选；不得沿用带 `Input`／`Draft`／`Submit`、`Project`／`Chats` 的 Selection 数据模型。内置列表用窄适配调用原生查询；精确对象核验由选择／成员配置流程发起，复用同一原生算法和核心准入／Call 围栏，不以普通列表贡献是否存在为前置。不复制账号访问状态或远端读取算法。

访问能力仍绑定既定账号及有界 Read／Execute：不能选择另一账号、任意执行宿主命令或重新定位数据目录。只有后续真实读取形状无法由上述合同表达时，才在所属切片说明缺口并补最小合同；不将所有调用统一成任意 JSON 请求／响应。

M2b 后，HTTP 读取已通过 `ConnectionRuntime.AccountHTTP` 和原账号 lease 绑定所选实现；不因 `selectionAccountRead` 等沿用旧名就重做一次抽象。M3.1 已删除 Scion 查询的 `Selection.ExecuteSource`，从通知业务准入提取共用受限账号进程机制；公开 `account.Runtime.AccountHTTP`／`Process` 已沿 Extension 转换、唯一 Catalog 和 Space 绑定接通普通查询，由独立 module 实际访问验证。查询、选择和通知继续分别负责自己的准入，不借用无关订阅或操作上下文，也不新增凭据／执行权威。

一次读取必须遵循：

1. 核心解释可信主体、Space／Room／Member 和请求 envelope；平台严格解释所属业务字段。
2. 原 owner 在既有门内核验绑定、账号与预期版本，创建 Call 和不可变快照。
3. 平台在门外使用已绑定访问能力执行有界查询并转换结果。
4. 核心在结果发布前重查调用有效性、成员和账号／配置版本；撤权、切换或迟到结果按原规则丢弃。
5. 实际请求及清理返回后 Finish Call；请求取消或 HTTP 超时不替代这一步。

### 5.2 连接／授权：流程归平台，提交归核心

继续使用现有 Connect 操作 owner、registry、OAuth Source／Use、refresh flight／lease 和唯一 grant writer。Gmail 已有 Authorization 的 Begin／Refresh 可作为一种原生协议贡献，不能据此强迫飞书和 GitLab改成 Gmail 的登录流程。

M2a 的 `Authentication` 是固定的人类原生 CLI 授权入口；平台会话与核心 Cancel／Done 的职责保持。后续平台按自己的 OAuth callback、二维码／grant 等协议适配必要宿主能力，不把这组 action 扩成所有平台的统一授权状态机。

**按职责拆分现有文件，不能整文件按平台名称搬迁。** `platform_account_oauth.go` 与 `platform_oauth.go` 的授权路径复用 `oauthFlights`／`oauthLeases` 和中性 lease 值；所属 Source／Use、scope 与原生刷新协议仍有实质差异。共享准入和释放继续留在原 owner；后续只删除失效参数和无职责转接，不因函数形似就强行合并两条授权路径，也不新增第二份 lease／grant writer。

新增的连接应用贡献按以下职责拆分：

| 部分 | 平台职责 | 核心职责 |
| --- | --- | --- |
| 输入与保存状态 | 严格解码／验证原生字段、选择自身流程 | 校验共同 ID、主体、版本、状态和稳定请求 |
| 启动／继续 | 创建所属原生会话、准备链接／二维码／浏览器交互 | 持有操作身份、准入和取消围栏，登记 worker |
| 阶段 checkpoint | 返回原生阶段及可保存证据候选 | 重查操作版本并沿原 writer 保存 |
| 账号／连接提交 | 返回核验结果、原生凭据候选 | 核对同一操作和账号，沿原 registry／grant writer 提交 |
| 成员特性续办 | 返回所属配置候选 | 沿已有成员工具／通知操作提交，不直接改配置文件 |
| 取消／恢复／结果 | 解释原生结束条件和剩余工作 | 保留原 operation/result ID、部分成功、unknown、续办投递和确认 |

跨边界的宿主对象绑定到一次已准入操作，不能由平台传入新的 Caller、Room、PlatformID 或预期版本来换身份。Checkpoint、CommitConnection 等按真实动作定义方法；拒绝通用 Save(path,value)、WithManagerLock(fn) 或 RunCommit(fn)。候选在锁外形成，提交方法自行获取原 owner 的门并复查版本；不允许平台持锁等待网络或 CLI。

平台拥有私有授权会话／原生 worker；核心保留取消、完成及结果关联的共同 owner，复用既有 Call／操作表中的句柄，逐步替换 roomManager 中的平台专属会话表。不得为抽象整齐再建一套 SessionManager。完成句柄必须覆盖协议请求、子进程、回调和清理；租约与提交围栏仍归原 owner。移出会话表时同时迁移 shutdown、账号替换和成员移除的引用，不能只搬启动。

最小运行句柄只需 Cancel() 与 Done() <-chan struct{}，沿既有操作表关联 Provider、操作 ID、Space／Member 和准入版本；实时视图使用冻结快照，不公开原生会话对象。核心只在自身门内登记／取出句柄，等待发生在门外。平台不得持有自己的会话锁回调核心提交；实时投影如需进入平台对象，先离开核心门，再在发布前复查原操作版本。纯 codec／候选验证仍可沿当前明确的锁内合同运行，不能在其中增加 I/O。

### 5.3 成员配置与通知

复用已有 NotificationApplication.MemberConfig／Settings、Source.BindExecution 和原 notification.Manager；迁移平台成员补丁、配置 view、范围核验和错误投影。GitLab events／todos 的耦合提交和共享 Inbox 保持原事务关系，不拆成互不知情的两个 writer。

现有 current-state 总开关流程继续只接受原约束字段，完整模式继续要求观察到的版本。平台专属 parser 不能放宽 observe_current，不能重算平台成员 toggle ID。停用时保留原保存意图、代际及回执，恢复不得继承替换账号的旧授权。

Runner 的进度、pending、正式收件与 Acknowledge 顺序保持。平台包提供转换和来源执行，核心继续持有输入 owner 和持久投递。不得用 CLI 成功、HTTP 200 或 Scope 清理返回替代持久收件证明。

### 5.4 引用／动作、附件与 Workspace

- 优先复用 ReferenceApplication、AttachmentApplication、WorkspaceApplication 和当前 admitted access，不再设计全平台统一执行器。
- 将 actions_agent_view 等公共路径中的平台专属目标／回执投影移成所选贡献；通用动作账本、最终 dispatch、幂等与 unknown 保持原 owner。
- 图片下载、上传和 pin 的平台规则归平台；公共大小／类型限制、所有权和释放仍由原宿主保持。
- Scion Workspace 的原生 repository／clone／凭据准备归 Scion；公共工作目录权限、Room 绑定、受限执行和生命周期归原 Workspace／Space owner。
- Generic workspace-git 属于公共 Git 能力，其命令不随某个平台无条件删除；平台专属后端、提示和授权部分随所属平台排除。

## 6. API、CLI、前端与静态贡献

### 6.1 API 装配与访问围栏

普通平台读取路由由所选贡献提供静态 Method、Path、OperationID 和 Audience，绑定到上述已准入操作；方法／路径冲突、核心保留路径覆盖和未声明操作均在 Compose／启动时拒绝。只支持当前实际需要的精确路径或固定前缀，不增加任意路由脚本／正则 DSL。

这些字段只是现有入口的装配事实，不构成可编程权限策略。Audience 只能映射宿主已有的人类、成员或受控回调等具体入口检查；不能由平台自由组合授权表达式或跳过检查。M1 只实现项目读取实际需要的固定路径和调用类别，其他路由形状到对应 M2 调用族再补；不预建完整通用路由框架。

通用 HTTP 层统一保留 body 上限、严格 envelope、身份解析、same-origin、错误编码及输出规则。插件业务回调不拿管理 token、请求 cookie、原始访问控制对象或可随意响应的全局 handler。

授权与写入路由在 M2 对应流程完成后接入同一贡献装配；其提交仍走第 5 节原 owner。普通只读 Audience 不得升级为写入／部署控制权限。所选平台被部署禁用时，服务端在原位置拒绝请求；能力未编入时，不挂载专属路由，通过共同访问认证后的普通专属路径返回 404。请求本身不满足原访问围栏时仍保留原拒绝语义，不为了制造 404 放宽认证。通用平台 API 保留现有稳定错误语义。

**GitLab callback 是单独的访问类别。** 当前回调位于普通 same-origin 检查之外，不能套用普通平台路由或允许作者声明“跳过所有认证”。保留原 state／origin／application source／一次性交换规则；多用户部署回调先由原部署边界解析并校验，再分发到正确 Space 的所选应用。部署级应用管理贡献仅在可信外层装配，不能由个人 Space 的声明取得部署权限。M2b 必须覆盖个人与托管应用两条实际路径。

迁移完成后，从 management.go 和 server_access 等公共分派中删除对应平台专属路由清单与特殊业务分支；公共访问框架与选定路由生成的许可表保留。

### 6.2 CLI 装配

保留现有通用 commands：tools list/run/skill、platforms 的公共操作，以及 Room／Inbox／History 等基础命令。平台专属子命令、参数解释、原生帮助和请求构造由所选贡献提供；命令树在同一 Catalog 中冻结，不另建业务注册目录。

贡献复用当前 flag／子命令解析，只挂入已有固定位置。先处理当前所需的命令和参数，不设计通用命令 DSL、自动生成权限或由 CLI 触发的新服务工作流。

- 命令贡献只解析 argv／stdin、生成原有有界请求并调用已声明服务操作；不能直接取得服务端 Store 或在客户端执行平台业务提交。
- 保留现有名称和 flags。Scion 的 --scion-repository 等由所属 parser 贡献，未选平台时不注册这些参数。
- access gitlab-applications 是部署本地控制入口，由可信外层选择并复用原权限边界，不能混入普通成员 CLI。
- 根帮助／Skill／Agent 上下文从所选贡献生成；--help 和 extensions check 保持零资源获取。
- 无账号外部工具继续沿现有精确 entry 和受限进程执行，不因新平台合同改变行为。

### 6.3 前端与资源

继续使用当前静态模板和 resources.json。各平台拥有自己的 cards、settings、通知投影、样式及销毁逻辑；公共 connections／members／notifications 只协调声明的贡献，不解析原生字段或维护 Provider switch。

新增平台允许修改外层工厂选择、资源清单、静态 import 模板和交付元数据；这些属于产品装配。新增同类平台不应修改公共业务处理器。暂不要求把所有静态元数据塞进运行时 Go Extension，也不增加通用表单 schema、动态脚本加载或自动下载器。

selected/v1 必须排除专属 JS／CSS／HTML／Skill 实际字节及 HTTP 资源；legacy-full/v1 的历史全集资源语义保留，不把旧格式宣称为完整资源裁剪。共享样式和历史通用降级展示按真实消费者保留。

## 7. 持久数据、历史与缺能力行为

### 7.1 保持原 wire，分离类型归属

核心保存共同身份、版本、阶段、取消意图、结果版本和续办信息；原生 payload 由所选平台 codec 严格解释。优先保留可安全共享的中立值类型；仅当原生类型阻止所选实现排除时，才在共同 envelope 的原字段位置使用 json.RawMessage，不做全量字段转换，也不能将已支持协议改成无约束 JSON。

例如连接记录中的 authorization_targets／permissions，以及成员记录中的 gitlab_notification_config／scion_notification_config：保留旧键、omitempty 和原 schema；共同 envelope 将其作为有界原始值传给已选 codec，平台校验合法字段、组合和版本。每个文件仍由原 writer 保存，不新增 provider-state 文件。

仅实时存在的 Setup、NativeView、授权 URL／二维码和会话材料保持不落盘。旧结构解码和重新编码必须用真实历史样本验证：显式 false／0、空数组、缺字段与 null 的差异、稳定输入摘要及请求相等判断都不能因 RawMessage 化而改变。读路径不为了规范化格式而写回旧记录。

### 7.2 未编入平台时

| 数据／操作 | 行为 |
| --- | --- |
| 无相关数据的新根 | 正常启动，不创建该平台目录，不探测其 CLI／账号 |
| Room 历史中的平台品牌／链接／已提交摘要 | 允许中立只读展示，不执行原生解析、查询或动作 |
| 需要所属 codec 的保存正文、订阅或未完成操作 | 沿当前缺能力围栏拒绝相应打开／恢复，不猜测、不删除、不重写 |
| 已有 unknown 动作、未结授权、pending 投递 | 保留原记录；恢复正确组合后按原协议核对，不能转成成功或自动重放 |
| 当前启动必须恢复且缺能力的数据 | 保留已有 fail-closed 范围，不借此次重构改成全局忽略错误或自动跳过 |
| 含上述数据的备份／恢复／升级 | 保留当前组合检查、路径与实例约束；不使用新 core 打开旧平台实例来“迁移” |

共同 envelope 只校验自己拥有的字段。缺平台时不能调用原生校验，也不能伪造通过；按已有 owner 决定只读展示或缺能力拒绝。需要兼容的旧字段可以中立保留，相关业务算法必须离开核心。

### 7.3 生命周期与失败恢复

保留顺序：冻结业务准入 → 取消所属工作 → 在原锁外等待实际结清 → 持久记录结果／关闭证据 → 释放目录和 Space 所有权。共享关闭可以并行等待，不能按平台顺序串行阻挡其他 Room 收到停止。

任一步超时保留可重试句柄、旧 owner 和证据；晚到成功不得越过账号／成员／操作版本围栏发布。关闭完成后重开要创建新对象和 epoch。不得把 stopped notification.Manager 再 Start 作为插件重激活。

## 8. 产品配方、供应与兼容

### 8.1 产品默认值与自定义构建

| 产品默认配方 | platforms | resource_variant | 供应 |
| --- | --- | --- | --- |
| core | [] | selected/v1 | 当前固定 Node／DSH 等基础项；无平台 helper／CLI |
| standard | gitlab、lark、scion | 保留当前 legacy-full/v1 默认语义 | 原三平台依赖；不含 Git |
| full | gitlab、lark、scion | 保留当前 legacy-full/v1 默认语义 | standard 加当前允许交付的 Git |

standard／full 不因本方案顺便切换 resource_variant，避免改变现有安装组合；显式 selected/v1 配方继续支持。Gmail 保持显式可选，不自动加入默认平台。

profile 继续决定供应方式，platforms 决定能力上界；自定义 core 可以显式选择平台并使用宿主 CLI，但属于自定义能力组合。未选平台的独占 CLI／helper 永不因 profile 而带入。

产品供应与部署差异分别组装，不新增第四种“Linux 多用户”打包档位：

| 维度 | 决定的事实 |
| --- | --- |
| core／standard／full | 随包依赖的供应方式 |
| platforms | 编入的能力上界 |
| personal／multi-user 部署 | User／Space 身份、私有凭据、应用 Source 和部署管理权限 |
| native／SRT 执行 | 程序、环境、目录和执行隔离合同 |

Linux 实际部署沿现有 standard＋所选平台＋multi-user＋SRT 组合验证；Linux 本身不等同于 multi-user，standard 也不自动开放平台权限。可用能力取构建选入、部署许可与 Space／成员授权的交集。业务实现、Catalog 和账号／通知／Workspace owner 复用，差异限制在可信外层、Space 绑定、凭据上下文和必要准入；不另建 Linux 专属平台层。

现有 full 在 Linux TLS／原生依赖等方面的发行阻断保持；产品目标不等于解除发布门槛。core 常驻安装范围仍不扩展。

### 8.2 区分三种“默认”

这是 M4 的必做兼容设计，不能只修改一处 platforms：

1. **旧记录缺 composition 的解释**：internal/delivery.DefaultComposition 始终保留原三平台全集。旧 core 也不能解释为空平台。
2. **显式 Build 配方省略 platforms**：继续沿现有 default_platforms 选择原三平台，不改变旧配方语义。platforms: [] 始终表示空选择。
3. **产品打包器未提供 --recipe**：按 profile 生成明确的产品配方；core 显式写 [] 和 selected/v1，standard／full 写出原有选择。

为此在现有 platform-delivery.json 增加可选 product_defaults 投影，保留 schema 2 的 default_platforms、旧组合算法和已有键语义；这是对当前静态策略的加法，解析器须验证并拒绝无效新字段值。Go／JS 消费同一来源，生成 internal/delivery/policy.json。旧策略无该字段时按历史产品行为回退，不存在运行时第二份产品选择。

### 8.3 包名与组合身份

组合 ID 继续由 entries、fixed_base、resource_variant 等现有字段决定，版本／profile／产品标签不加入摘要。代码模块拆分不修改公开 builtin/platforms/{provider} 工厂路径；默认 standard 的 entries 和 ID 保持。

Composition.default 继续表示现有默认平台集合，不改成随 profile 变化的字段。空平台新 core 的该字段仍为 false。新增纯函数 IsProductDefault(profile, composition)，只用于判定当前产品默认包是否采用简洁包名：

~~~text
历史 composition.default 为 true，或匹配当前 profile 的产品默认值
    → 原 teamx-VERSION-TARGET-PROFILE 包名
其他自定义组合
    → 原包名追加完整 composition.id
~~~

该函数必须由同一静态产品描述推导，不能硬编码在多个消费者。包名不能替代 manifest 组合校验；同版本不同组合不能覆盖已有产物。

同步核对 packageName、Build 候选文件名、SDK 接纳、snapshotPlan／inspectSnapshot、release 候选、离线 ZIP、缓存身份、doctor、服务 manifest 及归档名称检查。Build 输出名与发行包名职责可不同，但关联必须明确，不能用去掉摘要来修补一个正则。prepared 依赖缓存继续按实际供应共享，最终候选／归档缓存必须区分实际组合和构建输入。

新的归档校验器接受新空平台 core 及历史 core，不通过全局放宽“任意不带摘要的自定义包”实现兼容。历史 standard／默认在线升级的文件名、组合身份和交付检查保持。

### 8.4 旧 core 与现有服务

新 core 与旧 core 是不同组合。当前 core 不属于 standard 常驻安装范围，本方案不为此新增 core 服务升级。已有旧 core 用户仍可使用显式旧配方；若要用新 core 访问旧数据，必须先满足第 7 节缺能力要求，必要时选择兼容组合，不能自动裁掉数据。

原有跨组合升级拒绝保持；standard → core、legacy-full/v1 → selected/v1 均不自动迁移。若今后要迁移，应另立有备份、预检和恢复出口的用户数据方案。

Linux 多用户部署继续使用原 standard／SRT 路线，平台许可与凭据隔离保持。任何验收使用隔离安装根、Home、身份和 systemd 环境，不升级、重启或停止现有服务。

M3.2L 验证实际 Linux 业务装配与运行边界，M3.3 对最终候选关联这些证据，M4 再以真实归档验证安装／升级／恢复。三者不能互相代替，也不要求在 Linux 重跑全部平台选择与打包档位的笛卡尔积。

## 9. 分批实施单元

M1、M2a、M2b、M2c、M2d、M3.1、M3.2、M3.2L、M3.3、M4 已实施；G 未实施。各单元开工先记录 HEAD、相关工作树、实际消费者与目标删除路径；阶段编号是可独立验收的行为单元，不要求一次提交完成。

### 9.0 每个切片的设计就绪条件

M1／M2 已形成真实生产合同。后续 M3 以实际消费者验证其可复用性，开工时按最新源码固定下列事实；原 M2 的切片记录保留历史含义。以下核对属于各子单元实施准备，不另设只有框架接口的阶段，也不要求一次定稿全部公共接口。

| 必须固定的事实 | 需要记录的具体内容 |
| --- | --- |
| 实际入口与行为 | HTTP／CLI／后台／UI 调用者、原请求和响应、需要删除的旧生产路径 |
| 五个职责 | 谁准入、谁执行、谁提交、谁等待实际完成、谁负责重开恢复；列到现有函数／新窄方法 |
| 状态归属 | 持久记录、账号／成员版本、会话和在途 Call 分别由谁持有；无重复状态源 |
| 锁与回调 | 哪些调用在原 owner 门内、哪些 I/O／等待在门外、平台自有锁是否跨宿主回调；保留实际发布前复查 |
| 取消与失败 | Cancel／Done 覆盖范围、超时后保留对象、部分成功／unknown／提交未知的恢复入口 |
| 行为对照与成本 | 所选原回归／旧数据样本、新增接口和替代清单；说明新增协调解决了什么当前问题 |

若无法填清其中任何一项，先在同一切片内收窄边界或补设计，不能以“保持原语义”一句话代替具体协议，也不能同时改状态机来绕过拆包困难。正常、失败、恢复必须作为一条完整调用链验证。

M1／M2a 的有限收敛已完成；M2a—M2d 后剩余工作的时机固定如下，具体范围和验收见 M3 子单元：

| 时机 | 边界与退出条件 |
| --- | --- |
| 已完成的有限收敛 | 普通列表合同不携带选择状态；精确核验仍经实际成员操作完成；继续保持 API／CLI／存储及准入、版本、实际完成合同 |
| M3.1 | 以独立作者实际 HTTP／CLI 调用补齐账号访问；解除 CLI 的无关 Selection／通知声明依赖；清理无消费者包装和失效参数 |
| M3.2 | 用第二个同型贡献验证按 Provider／Source 查找；处理关联 Workspace 及固定前端角色接点，限定历史协议与单一业务 owner 的适用范围 |
| M3.2L | 在实际 Linux 多用户／SRT 组合验证 Space 装配、隔离、受限访问与结清，仅修复暴露的差异接线 |
| M3.3 | 联合验证完整选择矩阵、实际作者及状态恢复，冻结合同；声明转换或平台 import 排除通过不能代替实际访问和生命周期验证 |
| M4 | 消费 M3 已冻结的合同完成产品配方和交付，不夹带未验收的架构优化 |

`LegacyMember`、schema 4 与旧 Scion 参数／回执属于现有协议适配，保留当前读写与恢复，不作为新平台默认模型。有限的原生私有值可继续由所属应用严格解释；不要为了消除所有 `any` 或统一名称再引入平行 DTO、注册表或操作 owner。

### M1：GitLab 项目读取的完整纵向切片

依赖：评审通过本文；不要求先引入 Gordis 运行时或迁移所有公共类型。

工作：

- 以 platform_gitlab_projects.go 为首个消费者，提取项目请求解码、分页／搜索和结果投影到 GitLab 应用包。
- 直接复用既有 Selection query 的原生查询、账号访问和 Call，补最小请求适配及 API／CLI 静态装配；接入普通服务、成员 CLI 和独立入口。不新增平行读取模型，也不创建选择操作记录。
- 删除 management.go 对该专属 handler 的直接引用，以及已替代的 Room 原生处理函数；核心保留有界准入与结果检查桥。
- 同时建立空组合／GitLab 单选的传递依赖和实际符号探针。其他平台残留列入当前阶段允许清单，不能为了 M1 全通过隐藏它们。

出口：相同账号与请求的结果／错误／分页保持；原人类入口和成员入口各自的准入、busy 和超时保持；重复路由、错主体／版本、取消／晚结果被正确处理；未选 GitLab 时该读取路由和专属处理符号消失。通过只表示这一调用族完成，不表示整个 GitLab 已排除。

复杂度：中。停止点：得到真实可用的贡献装配模式，无未使用接口层。以删除的旧处理／分派、保留的行为和新增胶水／协调成本评估结果；若只是增加多层转接，先收敛 M1，再据实际结论调整后续切片，不直接推广到全部平台。

### M2a：Scion 完整平台边界

**2026-12-04 已实施。** 具体 owner、锁／完成句柄、旧字段与删除路径、四组合产物和验收限制见[实施记录](implementation/architecture/platform-modularization-m2a.zh.md)。下列工作面保留为该单元的范围说明。

工作面：platform_scion_auth／accounts／repositories／reads、platform_member_scion、platform_notification_scion、scion_notification_workspace、workspace_scion，及所属 CLI、view、授权会话与关闭引用。

按第 5 节迁移原生 login／logout、repository 解释、成员通知转换、Workspace 适配和提示；复用现有 Scion notification 来源和 WorkspaceApplication。保留 CLI profile、账号绑定、受限环境、克隆／查询取消及旧 Workspace 配置语义。

建议内部依次交付 repository／读取入口、授权会话完整生命周期、通知／Workspace 的完整配置与关闭操作族。每个切片包含自己的失败恢复与旧路径删除，不能先搬 login 再把撤权和 shutdown 留给后续切片；平台联合出口仍统一核对。

出口：Scion 单选正常使用已有能力；排除 Scion 的候选中无上述平台专属 Room 实现／路由／CLI／helper，纯历史 envelope 可留；撤权、正在运行的 CLI、Workspace 关闭与重开通过原结清门槛。迁移覆盖现有全部 Scion 入口后才声明该平台完整。

复杂度：中高，主要风险是 Workspace／凭据／在途进程结清。

### M2b：GitLab 完整平台边界

实施状态：2026-12-04 已完成本地阶段出口，见 [M2b 实施记录](implementation/architecture/platform-modularization-m2b.zh.md)。记录区分定向回归／实际四组合产物验收、既有飞书测试问题和未运行的真实账号／Linux 验收。

工作面：剩余 platform_gitlab_*、platform_oauth 中的 GitLab 专属部分、platform_connect_gitlab、成员配置、共享 Inbox／通知、gitlab_service_applications、动作投影，以及 server_access／shutdown 中的专属引用。共享 OAuth lease／flight 结合 Gmail 消费者核对后保留公共 owner，不整文件搬迁。

- 保留 OAuth Source／Use、refresh flight／lease、个人和托管 application 的原权限与一次提交。
- 将 GitLab 专属 setup／callback／授权状态机、DTO 和 CLI 参数移到所选应用；通用 registry／操作 owner 继续提交。
- GitLab events／todos、共享 Inbox 和成员配置联动沿原边界完成。
- 部署级 callback／应用管理按第 6.1 节独立装配，验证个人和多用户访问类别。

建议按剩余读取／动作投影、授权／callback／应用来源、成员配置与 events／todos／共享 Inbox 三类完整调用族交付。授权切片必须同时接通开始、回调、撤权、关闭、失败重开及原 grant writer；个人与托管差异不能靠普通路由适配隐藏。

出口：无 GitLab 组合不存在原生授权／项目／通知／应用管理处理符号和入口；共享 Inbox、OAuth 回调竞争、刷新与撤权、unknown 动作恢复以及绑定版本行为保持。已有 token、应用来源和回执可按原路径重开。

复杂度：高。不能以只完成 M1 列表 API 或普通个人 OAuth 代替本单元。

### M2c：飞书完整平台边界

实施状态：2026-12-04 已完成本地阶段出口：原生读取、授权／连接、权限、成员工具／通知与 UI 均经所选应用提供；空组合、飞书单选、排除飞书和原默认的实际程序／资源四组合通过。详见 [M2c 实施记录](implementation/architecture/platform-modularization-m2c.zh.md)，其中单独记录分组回归、全量 Room 批次超时，以及未运行的真实账号／Linux 验收。

工作面：platform_lark_*、platform_connect_lark、platform_member_lark、tools_lark_configuration、权限／能力摘要、消息／聊天／人员读取、通知 view／升级，以及公共动作投影中的飞书分支。

飞书原生 profile、setup／login／grant／logout、二维码、权限范围、账号 pin、发送／图片能力分别保持；通用宿主只解释共同身份与操作结果。迁移成员类型和连接记录中的原生字段时按第 7 节保留 wire 和实时／持久区别。

建议按读取／权限投影、授权／连接会话、成员工具／通知配置、动作／图片／附件与历史兼容交付完整调用族。二维码／授权视图与会话取消、成员或账号变化、实时材料不落盘必须在同一相关切片验证；不先更换存储格式来简化迁移。

出口：排除飞书后，无飞书授权／读取／权限处理、参数解释与专属资源；选入后普通连接、成员／通知设置、受管动作、图片／附件和历史重开通过。取消、重复请求、部分成功、账号变更、权限检查失败均沿原操作回执恢复。

复杂度：高；这是业务字段和 UI／授权联动最多的单元，允许内部按完整调用族交付，但需最后统一验收。

### M2d：Gmail 现有能力与公共边界对齐

实施状态：2026-12-04 已完成本地阶段出口。Gmail 独立连接参数、所选授权提示及声明校验完成对齐；空组合、Gmail 单选、原三平台（排除 Gmail）及四平台全选的实际程序／资源／浏览器／打包准入通过。详见 [M2d 实施记录](implementation/architecture/platform-modularization-m2d.zh.md)。真实 Google、归档安装及 Linux 服务验收未在本阶段重跑。

复用当前 Gmail 的 Authorization、读取、通知和公开扩展工作；适配新增应用合同，清理共享层针对“非 lark／gitlab 就是 native”的负向 Provider 判断，改查已声明的能力。

保留 Gmail 当前支持和部署限制，不扩大为新增发信、远端写入、其他 Google 产品、Linux 原生授权或新通知语义。已选入 Gmail 的现有只读／通知能力可正常使用，未选时原生实现、专属资源与提示排除。真实 Google 账号能力沿 Gmail 自己的验收门槛，不用受控平台夹具代替。

复杂度：中，取决于开工时并行 Gmail 修改。此单元是兼容现有第四平台的必需项，不是后置遗漏项。

### M3：独立作者与完整排除联合出口

状态：**M3.1、M3.2、M3.2L、M3.3 均已完成，M3 联合出口通过**。依赖：M2a—M2d 已完成各自本地出口。各单元按序完成消费者接入、必要替代路径删除和针对性回归；最终输入、联合证据和保留限制见 [M3.3 实施记录](implementation/architecture/platform-modularization-m33.zh.md)。

M3 将消费者验证、必要收敛和联合验收合为一条路线。过渡接点及收口状态见下表；这是开工定位，不是禁止新增实际所需接点的文件 allowlist。

| 现有接点 | 复核结论 | 归属与处理 |
| --- | --- | --- |
| `platform_selection_execute.go` → `Selection.ExecuteSource` → `platform_notification_execution.go` → `NotificationApplication.Process` | CLI 普通查询仍借用无关 Selection／通知声明 | M3.1 已完成：执行机制归 AccountProcess，查询与通知各自准入；旧 ExecuteSource／NotificationProcess 已删除 |
| `platform/account.Runtime`、`internal/app/extensions/account.go` 与内部 `AccountHTTP`／程序绑定 | 公开列表声明转换已存在，普通查询的已准入访问尚未完整接线 | M3.1 已完成：公开 AccountHTTP／Process 经独立 module 的实际 HTTPS／进程访问、普通入口及 race 验证 |
| Room 的 `notificationInspect[T]`／`notificationConfigure[T]`／`notificationRetire[T]`，以及账号读取的 `secret` 传递 | 前两者当前只被测试夹具调用，Retire 包装当前无调用；部分参数已不再参与访问决策 | M3.1 已完成：Inspect／Configure 包装移入测试，Retire 包装和失效 secret 参数删除；保留平台原生 Inspect／升级消费者 |
| `notificationWorkspaceApplication()`／`notificationWorkspaceSource()` 与前端固定 `repository`／`profile` 角色 | 当前所选平台可工作，但全局取第一份／单一角色不证明第二个同型贡献可以并存 | M3.2 以第二消费者验证来源定位，删除被替代的无参全局选择；普通 Workspace 已按绑定 Provider 查找，保留其实现 |
| `NotificationGroup`、`RangeNotification`、独立 Settings，各种原生授权合同 | 具有不同事务、协议和恢复语义，接口多不等于重复 | 保留真实差异；M3.2 明确支持范围、历史适配和唯一业务 owner，不建设统一授权／通知状态机 |

#### M3.1：账号访问与独立作者贯通

实施状态：2026-12-04 已完成本地阶段出口，见 [M3.1 实施记录](implementation/architecture/platform-modularization-m31.zh.md)。以下保留本单元的目标、工作面与验收合同；不代表 M3.2／M3.3 已通过。

目标：让一个普通查询只声明自身需要的能力，通过宿主已准入账号访问完成工作；新公开合同由实际消费者驱动，并替代现有过渡接点。

实施范围：

1. 复用 `testdata/account-platform` 及现有公开 Extension／Compose 入口，在独立 module 提供受控 HTTP 查询和受限 CLI 查询两个能力形状，不导入 TeamX internal。HTTP 实际访问本地受控服务，CLI 实际启动可阻塞／取消的受控进程；账号验证／连接仍经原入口和原 writer。不能只调用 Bind 或直接返回固定候选，也不能由夹具另存 token、另建账号／任务 owner 绕过宿主。
2. 以这些消费者补齐 `platform/account` → Extension 转换 → 唯一 Catalog → Space 绑定 → 单次调用访问。公开的是所需窄能力，不是完整内部 Runtime／Definition、manager、Store、锁、任意命令或提交回调。内置与外部作者使用同一规范化管线；可信部署管理权限不向普通作者开放。
3. 从现有通知执行器提取冻结账号、程序／环境、凭据准备、输出限额、取消和实际完成机制；普通查询与通知分别执行原主体／Target／订阅检查。CLI 查询不得为了取得 Execute 而声明 Selection 或通知来源。删除被替代的 `ExecuteSource` 接线，避免保留新旧执行器；复用现有 Calls、受限进程和凭据 owner，不新增权限开关或另一套执行服务。
4. HTTP 继续复用已选 `AccountHTTP` 和原凭据／lease；补齐独立作者所需访问时保持 Source／Use 与其他原生 OAuth 路径的差异。仅函数形似、旧名或共同使用 HTTP，不构成合并授权／刷新状态机的理由。Directory 的原生客户端队列与 Query／Verify 保持，不强制经通用 HTTP／CLI 重做。
5. 同批清理仅供测试的生产包装、无调用函数及本调用族已经失效的参数。`notificationInspect`／`notificationConfigure` 若仍只服务夹具，移入测试；无调用的 `notificationRetire` 可删。保留平台原生升级仍使用的 `Inspect` 和其他仍有消费者的凭据字段。不得用删除业务场景、弱化断言或扩大超时替代正常接线。

准入、执行与提交：核心绑定原 Caller、Room／Member、账号及版本；平台只解释原生请求和结果。I/O／进程在原门外执行，返回前重查快照；取消后保留 Call 到实际请求、进程和凭据清理返回。列表不创建 Selection／订阅；精确对象核验仍由成员／选择操作发起。当前路径、CLI 参数、错误、存储 schema 和 ResultVersion 保持。

验收出口：

- 独立作者经正常 HTTP／成员 CLI 入口取得真实受控查询结果；去掉其无关 Selection／通知贡献后仍可查询。账号切换、错主体／版本、部署禁用和缺访问能力均拒绝，无原生获取副作用或回退。
- 慢 HTTP 与阻塞 CLI 覆盖取消、超时、撤权、晚成功丢弃、凭据释放和关闭后重开；每条链能核对原 Call 的实际完成，不能只断言 Cancel 已调用。
- GitLab 项目、人类／成员列表及原生精确核验，Scion 仓库，飞书目录／关系验证，Gmail 读取／刷新相关回归保持；重复／unknown 回执不触发远端重放。
- 公开转换与静态声明不探测 CLI、账号或目录；新增合同有正常入口消费者，被替代接线已删除。作者指南、必要 CLI help 和用例与最终合同一致。

复杂度：中高。停止点：实际账号查询访问已贯通，生产中不再为普通 CLI 查询挂接无关 Selection／通知。此时可独立交付，不扩展到全面统一授权或重写 Workspace。

#### M3.2：贡献接点与合同收口

实施状态：2026-12-04 已完成 M3.2 本地阶段出口。第二仓库与 Scion 同时选入，经按来源定位的 HTTP／CLI／UI 及原 Workspace 后台 owner 消费；独立 module 的成员工具／通知、持久输入、原 ID／unknown 恢复与 race 补验通过。四个受控代表组合的实际候选、资源与桌面／手机浏览器验证见 [M3.2 实施记录](implementation/architecture/platform-modularization-m32.zh.md)。该出口不包含 M3.2L 的 Linux 差异、M3.3 的联合冻结或 M4 交付。

依赖：M3.1。目标：用第二个同型贡献验证查找、路由、静态装配和业务 owner 的边界，限定保留的协议适配范围。

实施范围：

1. 在现有受控装配中加入第二个同型贡献，与原平台同时选入，验证按 Provider／Source 查找、缺席／冲突拒绝和资源选择。Workspace／附件等暂只有内置消费者的合同，可在内部受控组合验证，不为了测试提前公开全部内部能力。外部作者继续补验原计划要求的成员工具／通知、持久收件、原 ID 回执和操作恢复。
2. 通知关联 Workspace 显式传递已有 Provider／Source 上下文，从原来源键、请求／路由或保存绑定定位所属贡献；不能由无参全局查找取第一份。沿原 intent／Workspace operation／writer 推进、查询及重试，保持原目录和旧记录；同型贡献的目录沿既有声明规则隔离。多个可选贡献不意味着同一 Room 新增多个 Workspace，也不新增平行的操作持久目录体系或第二套操作 owner。先核对旧记录与现有标识能否唯一定位；不得用默认选择某平台掩盖歧义。
3. 同型前端贡献按所选平台／来源定位，替代实际阻碍第二消费者的 `repository: scion`、`profile: lark` 等固定单一角色接线。沿现有静态模板和资源所有权装配固定能力，公共控制器只协调共同主体／草稿／请求和晚结果；不搭动态 UI 插件框架、任意表单 schema 或新的全局 registry。
4. 保留 GitLab 耦合通知、飞书范围通知、Scion 现有 schema 4 成员协议和 Gmail 独立来源的原语义。`LegacyMember`、旧 JSON 键及固定历史路径是有界适配，不作为新平台默认模板。单一耦合设置等业务 owner 的限制可以保留，但须明确其支持范围，不能将其报告为已验证任意同型家族并存。
5. 对照真实调用链，删除被替代的重复投影、转发及原生会话／分派残留；必要的声明、Catalog、Space runtime、调用访问和 lease／提交边界保留。原生 JSON 仍由所属 codec 严格解释，不为消除 `any` 或缩短调用栈复制 DTO／放松请求验证。

必需与按需的界限：M3.2 必须用第二消费者揭示并验证同型贡献定位，通知关联 Workspace 的无参全局选择应据此收口。只有消费者证明有冲突或重复职责时才合并其余合同。真正不同的新能力形状可在本单元补最小接点并说明原因；不能把已有同型接入缺口标成“新形状”而绕过验证，也不能为未来假想平台预建所有能力。

验收出口：

- 两个同型贡献同时选入时，HTTP／CLI／UI 和后台推进准确定位；未选来源、未知身份、重复路径／命令和缺 codec 明确拒绝，不借用另一个平台的实现或资源。
- 通知关联 Workspace 覆盖原选择／首次通知、冻结账号／仓库证据、显式人类选择、提交失败、独立重试、取消／实际完成及旧 intent 重开；保留原单个 Workspace 和成员目录语义。
- 外部作者通过成员工具／通知实际取得持久收件与原 ID 结果，重开、缺能力和 unknown 场景保持。专属入口／资源有真实消费者，缺席时排除；不以静态声明测试代替产品接入。
- 同形状 Provider 的新增主要发生在平台实现及外层静态装配，不再增加公共 Room 的平台业务分支。列出本批新增合同、删除路径和明确保留的限制，更新作者指南、Skill、CLI help 及配方示例。

复杂度：中高。停止点：同型贡献接入和查找已由消费者验证，保留协议与公共能力界限清楚；没有借本批建立统一授权／通知框架。

#### M3.2L：Linux 多用户差异组装收口与补验

状态：**2026-12-04 已完成本阶段出口**。受验为实际三平台 standard／selected-v1 Linux 多用户组合，普通 UID 下的正常 HTTP／候选 CLI、私有凭据、原通知／Workspace 支持限制、生产 SRT 与实际 ACP、生命周期及个人入口回归通过，见 [M3.2L 实施记录](implementation/architecture/platform-modularization-m32l.zh.md)。未暴露需要修改的生产接线，本批只补验收入口和证据。以下保留工作面与验收合同；不代表 M3.3／M4 完成。

工作面与职责：

| 工作面 | 核对与必要收口 | 保留的权威 |
| --- | --- | --- |
| 部署与 Space 绑定 | 同一所选 Catalog 下绑定 User／Space、部署许可、托管应用 Source、私有凭据、程序和环境；部署 callback 定位所属 Space | 原部署／访问控制、SpaceRuntime 和账号／grant writer；应用只使用已裁定上下文 |
| 跨用户与生命周期 | 两个用户／Space 的账号、请求、执行凭据、会话、通知／Workspace 贡献和结果互不串用；撤权、切换、取消和关闭等待实际完成 | 原账号／成员版本、Calls、操作回执和 shutdown；新代际不复用已停止对象 |
| Linux 执行差异 | 普通 service UID、实际 SRT、固定程序及环境、Space 私有目录／临时凭据、进程退出和清理 | 原生产执行 factory、目录权限和受限进程机制；不以测试注入绕过隔离 |

实施边界：

1. 先列出实际部署组合、现有装配路径和适用／拒绝能力。复核 `space_server.go`、Space 运行时／凭据绑定、账号 HTTP／进程访问，以及 M3.2 新贡献查找的实际消费者；已满足的边界补证据，不为“优化”改写正常业务。只修复本批可复现的错装配、回退或隔离缺口，并复验个人部署相关入口。
2. 复用现有平台业务、唯一 Catalog、私有凭据后端及 Source／Use。不得回退个人默认账号、宿主 Keychain、另一 Space 的目录或凭据；不新增 Linux 平台实现、账号／通知／Workspace owner、通用权限开关或持久注册表。沿原部署模型绑定 User／Space，不要求每个 Space 新建操作系统用户。
3. 仅对当前部署允许的平台执行正向验证；平台虽已编入但部署禁用、当前不支持的授权形状和 Gmail 既有多用户限制继续明确拒绝，不因模块化而开放。作者或 Space 声明不能获得部署级应用管理权限，也不能更换冻结的程序／环境。
4. 验收在隔离 Linux 环境运行实际受验程序和生产 SRT factory，普通 UID 下执行受控 HTTP／CLI，使用本地受控平台与临时测试凭据，无需真实账号、远端业务写入或模型 turn。只有 `restricted=true`、模拟进程或开发机组件测试，不构成本阶段完整通过。
5. 聚焦实际 standard／多用户／SRT 组合及必要拒绝场景，复用通用矩阵与已有 Linux 差异探针／夹具，不新建另一套矩阵。隔离安装根、Home、身份、工作区和 systemd 环境；不访问日常业务数据，不安装、升级、重启或停止现有服务。已有 `build/linux_delivery_matrix.py` 的实际归档安装合同仍留 M4，本批不为运行边界验证提前要求两份升级归档。

验收出口：

- 两个用户／Space 经正常入口分别完成适用的账号 HTTP／CLI 和所选贡献操作，核对所用 Source、凭据根、程序、环境及结果归属；错 Space 的请求／执行凭据、错 callback 归属和越权管理均拒绝，不启动无关原生工作或回退另一账号。
- 慢请求／阻塞进程覆盖账号切换、成员撤权、取消、超时与关闭；Call 在实际请求／进程及私有凭据清理完成后结束，迟到结果不发布。失败后原 ID 可观察，关闭超时保留原 owner／恢复句柄；重开保持隔离并创建新运行代际。
- 实际 Linux 普通 UID／SRT 的程序解析、环境过滤、私有目录访问与清理通过；原平台支持／拒绝范围和个人部署行为保持。服务内存隔离与实际 SRT 执行分别留证，不能用其一代替另一项。
- 保存源码／组合／受验程序／SRT 输入摘要、环境事实、适用场景、持久结果与失败重跑记录。没有实际 Linux／SRT 证据时只报告已通过的组件范围，不标记 M3.2L 完成；不把本阶段通过扩大为归档安装、升级或真实平台验收。

复杂度：有界中等，取决于暴露的接线缺口与隔离环境准备。停止点：实际部署的差异组装与关键运行边界有证据，必要修复已回归；不扩大为所有 Linux 场景、全平台 16 组合重跑或全面多用户优化。

#### M3.3：联合验收与接口冻结

实施状态：**2026-12-04 已完成 M3 联合出口**。16 个唯一选择、七个内置资源／浏览器代表、独立作者及第二同型贡献、旧状态与生命周期回归通过；实际 Linux／SRT 证据逐项关联最终生产输入。合同、命令与覆盖限制见 [M3.3 实施记录](implementation/architecture/platform-modularization-m33.zh.md)。以下保留本单元的验收合同。

依赖：M3.1、M3.2、M3.2L 已完成且相关生产输入固定。目标：在同一最终源码、所选 SDK 和实际候选上建立 M3 的联合出口。

工作与验收：

- 对 GitLab、飞书、Scion、Gmail 全部 16 种静态选择执行构建、传递依赖和原生专属符号检查；核对实际生产输入和未 strip 候选。复用现有矩阵，显式遍历 `--platforms` 或在原入口增加有界模式；当前省略参数的旧八组合不能当作四平台 16 组合，不新增另一套验收器。
- 公共行为和实际资源／浏览器聚焦空集合、各单选、原三平台、四平台、独立作者及第二同型贡献代表；结合全部组合的选择／投影逻辑检查，不在每格重复真实远端业务。实际 HTTP／CLI、静态 imports、embed 字节、缺席资源／指导文本与原生执行围栏均与所属候选关联。
- 用有旧状态代表覆盖连接／授权、成员工具／通知、持久输入、原 ID 回执、unknown／pending、撤权、关闭超时和新运行代际重开；缺能力不删除或改写旧树。保留不同协议原有的取消、提交和实际完成顺序。
- 将 M3.2L 的实际 Linux 多用户装配／隔离／SRT 证据关联到最终源码、组合和候选；期间相关实现或输入发生变化时重跑受影响的差异检查，不重复无关矩阵，也不沿用失去来源对应的旧收据。
- 收紧 architecture 和矩阵规则，确认没有新旧并行实现或具体平台反向依赖。M1 临时允许清单在 M2c 已清空，本批验证其继续为空，不再把已完成的移除列为待迁移工作；中立历史值按职责审核，不能恢复平台纯值包豁免。
- 独立 module 经公开 API 验证最终作者合同，不直接导入 internal、调用私有入口或只返回固定候选；公开薄别名仍可使用。必要内部合同只需在所选内部组合中证明职责与排除。冻结公开／内部能力边界、错误和 wire／存储合同、剩余限制与执行示例。
- 每项报告代码证据、受控组件／浏览器、实际候选／包输入接纳、真实账号、归档安装及 Linux 的覆盖范围。前序阶段通过记录可用于回归选择，不能替代最终改动后的相关证据；失败／重跑保留，不据定向通过声称全仓全绿。

出口：16 组合与独立作者／第二同型消费者的适用检查通过，M3.2L 的 Linux 差异证据与最终输入对应，正常入口实际消费最终合同，缺失能力和旧状态保护成立。M3 完成后方可声明本方案的平台完整模块化，并进入 M4；不要求 G、任意第三方热插拔或相同的部署管理权限。

复杂度：中高。停止点：已有充分证据冻结合同，没有未完成的必要接线或未消费接口；不以继续减少接口／文件数量为由无限延长 M3。

### M4：core 默认产品与交付消费者收口

状态：**2026-12-04 已完成 M4 出口**，见 [M4 实施记录](implementation/architecture/platform-modularization-m4.zh.md)。新 core、默认 standard、显式旧 core、Gmail 自定义与 macOS full 的真实归档、快照／离线消费者，以及 macOS／Linux standard 安装、同组合升级与备份恢复通过。以下保留工作面与验收合同。依赖：M3 联合出口（含 M3.2L）通过，使用 M3.3 已冻结的合同与候选输入。不要在平台仍有专属残留、作者访问尚未贯通或多用户差异尚未验证时把 core 宣称为完整无平台产品。

实施第 8 节产品默认值、包名和兼容规则。同步自动配方、Go／JS 投影、Build 文件名、CI／release／offline 消费者、缓存、manifest／doctor、发布说明和安装指南。显式旧配方与无 composition 旧包按旧含义校验。

本单元消费稳定能力，不夹带账号访问、授权、通知或贡献查找的整体优化。若实际归档暴露必要架构缺口，回到对应 M3.1／M3.2／M3.2L 作有界修复，重跑受影响的 M3.3 检查，并重新关联候选／SDK／产物摘要后继续交付。无需重做无关矩阵，也不能沿用变更前候选的验收结论。

M3.2L 证明 Linux 多用户差异组装和运行边界，M3.3 冻结与最终输入对应的证据；本单元使用实际 Linux standard／SRT 归档证明安装后程序、普通 UID／systemd、同组合升级及备份恢复。源码／开发候选通过不能替代归档验收，归档安装成功也不能替代跨 Space 隔离验证。

出口至少包括：

- 实际新 core 归档完整 smoke：基础 Room／Agent／输入／历史正常，无平台业务符号、专属 API／CLI／资源、helper 或 CLI；无平台运行时探测。
- 默认 standard 的组合 ID、包名、安装／同组合升级保持；full 只在当前已允许目标上核对，原阻断仍生效。
- 新／旧 core 校验与显式旧 core 自定义构建通过，不能误解释旧数据或任意接受无摘要自定义包。
- standard 的实际安装、备份／恢复、同组合升级和跨组合拒绝；Linux 仅复验实际 standard／SRT 的关键差异，使用隔离实例。
- core 仍不能冒充 standard 常驻安装包，现有日常服务保持原版本。

复杂度：中高；纯默认配方修改较小，联合交付和旧消费者兼容是主要工作量。

## 10. 验收设计与执行入口

### 10.1 每个迁移单元必须同时证明

| 层次 | 必要证据 |
| --- | --- |
| 声明 | Compose 冲突／合法性、不可变快照、空组合，零凭据／CLI／目录／worker 获取 |
| 包依赖 | 独立入口的 go list -deps 和实际源码／embed 输入；核心不回引平台应用／原生实现 |
| 实际二进制 | 对开发候选用 go tool nm 检查专属实现符号，并结合入口和行为验证；不能只查字符串或文件名 |
| API／CLI | 已选入口可用，未选专属入口不存在；部署禁用和成员未授权仍在服务端拒绝 |
| 前端／资源 | selected/v1 实际字节与 HTTP 排除；桌面／手机页面消费实际候选资源 |
| 正确性 | 同请求／版本、重复／丢失应答、撤权、晚结果、取消后物理完成、unknown／pending、重开 |
| 交付 | manifest／SDK／产物关联、所选依赖供应、包名、安装／升级／备份合同 |

符号检查使用未 strip 的开发候选；正式包若 strip，使用对应编译事实／符号候选和正式包行为验证，不能因 nm 无输出就判定排除成功。公共 dispatch／提交桥仍会保留，测试应针对原生专属算法和处理器，不要求所有业务函数消失。

核心传递闭包允许必要的中立历史值，但只按具体类型／包职责审查，不按“移到 auth／settings 目录”自动豁免。共同 envelope 中出现 Provider 值不算业务分支；对该值执行平台特定条件判断、scope 算法、错误解释或调度即须迁出。

成熟流程以改造前后的同场景行为对照为准。每批至少选取适用的正常结果、重复／应答丢失、版本或成员变化、取消后晚成功、提交未知、关闭超时与重开场景；核对最终持久状态、是否产生外部副作用、是否保留恢复句柄及实际释放时点。内部调用栈可以变化，准入／提交／结清的顺序和业务证据不能变化。

### 10.2 组合与目标矩阵控制

- M1 只做空组合、GitLab 单选及必要原默认回归；M2 每个平台做单选、排除该平台、原默认和有旧状态代表。
- M3.1／M3.2 先验证各自的实际消费者、替代路径和生命周期，M3.2L 再验证实际 Linux 多用户／SRT 差异；由 M3.3 关联最终证据，并对当前四个内置平台做全部 16 种静态选择的构建／依赖／专属符号检查。公共行为聚焦空集合、单选、原三平台、全部、外部平台、第二同型贡献及状态恢复代表，不重复每格真实远端业务。
- M4 原生归档选新 core、默认 standard、一个非默认 selected/v1 组合及支持目标的 full；依赖投影逻辑覆盖全部组合／档位，实际安装聚焦当前支持的 standard。
- 通用矩阵优先在一个原生开发目标完成；M3.2L 的 Linux 运行边界与 M4 的普通 UID／systemd 安装、升级／恢复分别留证，均聚焦实际部署组合及必要拒绝场景，不做 16 平台组合 × 全部档位 × 执行模式的全量重跑。正式四目标矩阵、签名、公证、真实平台／模型另按发布门槛。

### 10.3 可复用的当前入口

以下为当前仓库已有命令；执行前确认实际 flags 和所需环境。扩展既有验收器，不复制一套并行矩阵。OUTPUT 必须为新的私有证据目录。

`testdata/platform-matrix/acceptance.py --all-combinations` 显式运行四平台的 16 个唯一选择并报告 expected／unique 数量；省略选择参数仍为原八组合，`--platforms` 保持单集合语义，三者互斥。`build/resource_matrix.py --representatives` 运行空、四个单选、原三平台及全部七个 SDK／资源／浏览器代表并保留候选。外部作者与第二同型来源复用原账号验收器；不要凭脚本名称或退出码推断覆盖数量。

~~~sh
go test ./internal/architecture
go test ./extension ./platform/... ./internal/app/platforms/...
go -C build test ./...
node scripts/generate-delivery-policy.mjs --check
node scripts/check-packaging.mjs

python3 testdata/platform-matrix/acceptance.py --teamx-root . --all-combinations --output OUTPUT_MATRIX
python3 build/resource_matrix.py --representatives --output OUTPUT_RESOURCES
python3 testdata/account-platform/acceptance.py --contracts-only --output OUTPUT_AUTHOR
python3 testdata/account-platform/acceptance.py --contributions-only --output OUTPUT_SECOND
python3 build/resources.py --output OUTPUT
python3 build/delivery_matrix.py --output OUTPUT
~~~

每批选择对应 Room 普通／integration／race 用例及受影响 Web／packaging 测试；具体验证命令在该批开工记录固定，避免把示意命令当成全套验收。重点复用 PlatformConnect、PlatformMemberCurrent、PlatformCallRevocation、PlatformMatrixPopulatedRecovery、SavedLarkUnknownAction、SpaceRuntimeShutdownTimeout 等现有用例，并随 owner 迁移断言位置。

Linux 入口复用 [既有差异验收记录](implementation/architecture/teamx-delivery-linux.zh.md)、`testdata/linux-delivery/srt_probe.go` 和原 Space／执行 factory 的适用用例；M3.2L 需要的多用户受控调用按该单元补齐，不能把旧记录当作本轮结果。`build/linux_delivery_matrix.py`／`build/linux_delivery_acceptance.py` 的实际归档、systemd 安装及版本升级合同用于 M4，M3.2L 不另造安装器或提前执行日常服务升级。

用例移动或包拆分导致旧测试不能访问私有方法时，优先保留原场景并经公开或实际宿主边界验证，不能通过删除场景降低门槛。正常提交、unknown 与物理完成相关断言不可用 mock Close 成功代替。

## 11. 可选 G：Gordis 运行时资源适配

### 11.1 进入条件

先列出一个实际服务存在的重复构造／依赖协调／启动回滚问题、将删除的生产路径，以及适配后新增成本。仅把 Start／Stop 包一层不进入实施。M1—M4 不依赖此项；不为了空描述或纯函数创建 Plugin。

候选优先考察 notification.Manager 等已有真实资源服务，但须先证明其原 Start／Stop、Ready、CancelRoomLocked／WaitRoom 和恢复协议可完整表达。实施前固定实际可获取的 Gordis 版本；当前根 module 没有 Gordis 运行时依赖，不把 Build SDK 的使用算成已具备此能力。

### 11.2 适配边界

如果进入，以一个 SpaceRuntime 内的业务服务为起点：Spec 声明真实 Requires／Provides，Scope 管理选定资源的创建、Ready、失败清理和释放；跨 Space 不共享账号、会话或业务对象。部署级只读基础设施如确需共享，另有明确 owner，不隐式从全局 Host 查找。

Room 的身份、成员、版本、提交、动作账本和关闭权威保持。Gordis 服务 Key／generation 表示运行资源身份，不能替代 RoomInstance、MembershipID、账号 Generation、ServiceEpoch 或 Session generation。

shutdown 必须在原规定位置完成冻结／取消／等待后，才进入相应资源的释放；不能先销毁通知服务，再让 Room 调用它等待结清。失败／超时继续保留原可重试 owner。若 Gordis 在当前版本的关闭／回滚语义无法保持这一点，暂缓 G，不改变业务证据或弱化错误来适配。

### 11.3 独立出口

正常入口实际消费新服务；旧构造／重复关闭路径已被完整替代并删除；启动中断、部分挂载失败、Ready 失败、运行中撤权、关闭超时重试、重开新对象及 Linux 实际组合补验通过。不得据此声明所有平台、Agent 或核心对象都已迁移。

G 复杂度为中高，其设计成熟度低于 M1 的已知读取接点。实现前需要针对选定服务完成一次独立设计复核；不在本提案中预先承诺全面迁移。

## 12. 收益、风险与评审结论

整体可行性较高：已有显式工厂、窄访问合同、Call、唯一 writer、Space 生命周期和选择交付链，主体是把剩余平台职责迁到正确 owner。整体复杂度中高，难点集中在 GitLab／飞书授权、成员配置、Workspace、旧记录和交付消费者，不能按“若干接口封装”估算。

| 设计范围 | 当前成熟度与推进方式 |
| --- | --- |
| M1、M2a—M2d | 已完成各自本地出口，保留对应记录的实际覆盖和限制；不代表独立作者／联合交付已经完成 |
| M3.1 | 已完成本地阶段出口；独立 module 的实际 HTTPS／进程查询、正常入口、取消结清、账号切换／重开与 race 通过；旧声明依赖和无消费者包装已删除 |
| M3.2 | 已完成本地阶段出口；第二同型仓库按来源查找／装配，原 Workspace owner、独立作者、四个实际资源代表及浏览器／race 验证；保留协议差异和支持限制 |
| M3.2L | 已完成阶段出口；实际三平台 Linux 普通 UID／SRT、双用户／Space 正常访问与隔离、所选贡献／拒绝能力、结清及重开通过；日常服务不变，归档交付另验 |
| M3.3 | 已完成 M3 联合出口；16 唯一组合、七个内置资源／浏览器代表、独立作者／第二同型贡献、旧状态与 race 通过，Linux 实际证据与最终输入对应，合同已冻结 |
| M4 | 已完成默认 core 与旧包／配方兼容、包名及消费者；六份本机归档、三份 Linux 归档、实际安装／同组合升级／备份恢复通过；M3.2 仅修复登录页资源依赖，保留正式发行及真实平台门槛 |
| G | 尚需选定实际服务并独立复核，继续不作为主路线前置 |

前序评审与各实施记录中的架构、Catalog／Extension、连接幂等、未知提交、成员配置并发和关闭超时等结果按各自源码基线与覆盖范围理解。M3.1 新增实际独立作者访问及其生命周期验收，范围以本批实施记录为准；M3.2 的本地范围见其实施记录；M3.2L 的实际 Linux 运行边界与候选证据见独立记录；M3.3 已对最终输入重新关联这些证据并完成联合冻结，范围见其实施记录。

| 风险 | 控制方式 | 停止条件 |
| --- | --- | --- |
| 平台经大 Host 回调重新耦合核心 | 按操作族绑定窄合同，检查真实 import 与提交路径 | 必须暴露 manager／Store／锁或另建 writer 才能推进 |
| 授权迁移改变取消／部分成功 | worker、lease、checkpoint、最终提交共同迁移并回归 | 无法证明撤权后晚结果不发布，或超时丢失可重试句柄 |
| RawMessage 化放松旧记录验证 | 保持原字段／schema，所选 codec 严格校验和历史样本对照 | unknown、摘要、显式零值或请求等价语义改变 |
| default 概念变化误认旧包 | 分离旧记录默认、配方默认、产品默认，保留组合 ID | 默认 standard 身份变化或旧 core 被解释为空平台 |
| 平台被排除但实现残留 | 包闭包＋符号＋API／CLI／资源＋运行副作用联合检查 | 只能靠隐藏入口或改目录名称满足测试 |
| 并行工作树与冻结候选不一致 | 每批记录相关差异，在隔离快照核验实际输入 | 无法确定候选来源或未获授权的改动被纳入 |

M3.3 的合同冻结与 M4 的默认产品／真实归档交付均已完成。M3 是完整模块化出口，M4 是默认产品交付出口；G 保持独立。无需再开一轮全面优化，也不为继续减少接口数量推迟既定出口。阶段完成要分别报告代码证据、受控组件／浏览器、实际归档、真实平台和 Linux 差异的覆盖范围。

本文不要求实施前估算精确人日；M1 的实际触达面、契约数量和回归成本可以校准后续投入。若只需要调整 core 默认平台，可单独安排产品配方工作，但在 M3 完成前应如实称“能力不启用／原生实现裁剪”，不能宣称平台全部代码已排除。

## 13. 与已有方案的关系

- [模块边界分析](ARCHITECTURE-MODULE-BOUNDARIES-ANALYSIS.zh.md)继续提供状态 owner 与原重构背景；本文不重做 R0—R8。
- [Gordis 与选择构建方案](GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)中的 P2r／P5／P6 已验范围保留；本文在新产品定位下提高“平台完整边界”的目标，不回写历史结果。G 延续其 P3 收益和业务关闭约束。
- [P6c 作者／交付记录](implementation/architecture/platform-author-delivery-extension.zh.md)及[所选资源记录](implementation/architecture/teamx-selected-resources.zh.md)作为现有能力基线复用，不作为本提案新增接口或全部平台业务排除的验收。
- [Gmail 方案](GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md)继续拥有原生认证、邮件语义和真实账号门槛；M2d 只负责本轮结构对齐。
- [Linux 差异验收](implementation/architecture/teamx-delivery-linux.zh.md)继续限定实际 standard／SRT 组合与隔离测试；本方案不授权修改现有部署。

各实施单元完成后同步入口文档、实施状态与验收记录。M3.1、M3.2、M3.2L 的既有完成范围保持；本轮另完成 M4 默认产品、真实归档与隔离安装／恢复出口，边界见独立记录；不扩大为完整 Room／e2e、真实平台或正式发行通过声明。
