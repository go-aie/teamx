# P6c：独立作者、前端与交付联合出口

日期：2026-12-03。基线为 `7fd4b63` 加已有 P6a／P6b 工作树。本记录对应 P6c 的公开作者合同与静态交付出口；真实 Gmail、Google 认证及其他正式发布目标仍按其独立门槛核验。

## 公开作者与原 owner

`extension.Extension.Accounts` 接受 `platform/account.Declaration`，仅公开受控作者实际使用的 profile 连接、有界消息读取、InternalOnly 工具、通知设置／状态转换、codec 与现有引用／动作绑定。转换仍进入同一个 Catalog，未公开整个内部 `Definition`，没有 manager、Store、凭据 writer、内部锁或全局注册表。普通无账号 `Tools`／`Notifications` 保留原范围。

工具作者的 `Host` 仅含 `Messages`、`Resolve`、`Execute`；原宿主继续执行成员／账号准入、输出后复查及 Call 结清。引用作者收到一个已准入账号和窄检查／严格解码回调；宿主桥持有最终 dispatch 检查、提交前复查、取消合并和关闭，不向作者传递动作账本或内部 commit 锁回调。没有增加新的动作 operation。

`testdata/account-platform` 的实现改为公开声明，原 P6a／P6b HTTP／CLI／worker／Inbox／动作验收也使用公开 Compose → Catalog 路径。另一 Provider 标识复用相同实现。新桥另验声明快照隔离，以及缺少／拒绝最终 dispatch 时不进入原生执行。

作者验收器将这些 Go 源文件逐字节导出到独立 `example.com/teamx-account-platform` module，保存原始摘要；独立源码没有 TeamX `internal` import。先实际构建其 Compose／boot 候选，再通过既有 Build 配方的外部工厂入口构建／接纳；直接作者构建所用的本地 TeamX replace 在交给 SDK 前删除，由 SDK 的显式 Request 供应两个源映射。根模块不增加样例依赖或 replace。

## 静态资源、选择与兼容

交付静态描述升级为 schema 2，`default_platforms` 是原三平台默认集合的唯一静态来源。Go 配方、生成的运行时投影、JS 打包器都从该值读取默认集合，已知 keys 仅用于合法性／全部已知资源校验；旧 schema 1 描述仍按其原全集读取。组合 wire schema、entries、resource variant、ID 算法、默认包名和频道不变。旧无 composition 清单继续得到原三平台，不随新增已知 key 扩大。

前端生成模板从固定三个布尔字段改为 `Selected` map，平台自己的静态 import／贡献仍位于外层模板；没有动态 JS 加载器。现有资源清单、准确 embed、原始／派生输入摘要、SDK 记录、打包和安装兼容机制继续使用。普通源码 embed 只包含默认平台资源；可选资源从明确清单逐项读取，不能复制任意目录。可选 CSS 不写进普通默认 `style.css`，选择生成器按稳定顺序添加所属样式的静态 import。`selected/v1` 按确切选择裁剪，`legacy-full/v1` 保留原三平台资源，只有显式选入后来扩展时才附加其资源，旧 ID 不变。JS 的 helper 排除校验遍历全部已知程序元数据，避免显式默认集合引入后漏查未选 helper。

第四平台只在隔离 SDK 副本中静态选入：其工厂使用与独立作者完全相同的公开源码，前端提供自有消息投影和 CSS marker，连接／成员／轮询设置继续消费 P6a／P6b 的公共模板。工厂、前端模板 import、资源清单及交付程序元数据属于外层静态装配，不修改共享业务处理器。样例不进入日常 `builtin/platforms.Extensions()`。

受控程序采用现有 Go helper 编译供应，独立 `controlled-native` 依赖明确记为宿主供应；helper 只输出受控版本 marker，不伪造下载的第三方 CLI。真实 CLI 下载、许可、私有 profile、keyring 或 OAuth 不由此继承验收。

## 验证记录

主要收据位于 `.local/acceptance/teamx-p6c/`。静态矩阵及归档使用隔离源码副本；HTTP／CLI／浏览器、持久状态及恢复测试使用临时根，不读取或修改日常服务数据。

已通过的证据：

- `joint-final/summary.json`：独立作者模块直接构建及 SDK 外部工厂 Build／Verify 通过；受控第四平台加原三平台的 **16 种选择及省略 platforms 的默认入口**，共 17 个实际候选全部构建和接纳。检查传递依赖、SDK 输入和原始／派生资源摘要、准确 embed、Skill／help 及独占 JS／CSS 字节；默认集合及相同 resource variant 的旧组合身份保持。
- 默认、第四平台单选、全部及空选择共 4 组实际 boot／HTTP smoke 和 **8 个桌面／手机 Chromium 页面**通过；所选自有消息投影、profile 编辑入口、排除资源 HTTP 404、历史只读回退和未选程序不执行均有独立收据。此组浏览器读取实际候选服务导出的 embed 字节，API 是有界前端夹具；正常账号／成员／通知提交另由下面的真实服务浏览器覆盖。
- macOS ARM64、`selected/v1` 的默认／全部 core 与第四平台单选／空集合 standard，共 **4 份实际未签名开发归档**，通过原打包器的 quick smoke、SDK／主程序摘要和 helper 供应校验；Go 运行时接纳两份 standard，并按既有受管服务合同拒绝两份 core。`controlled-native` 按宿主供应声明，独立 helper 实际编译且仅在选入的平台包中出现。没有新增网络下载协议或伪造随包的第三方 CLI。
- `fourth-upgrade-boundary.json`：原升级测试通过 test overlay 扩展到 16 种集合，验证同组合第二版本升级／切换和跨组合拒绝；另用真实第四平台 standard 归档及真实空集合 standard 归档，验证同组合重新接纳及跨组合在修改安装树前拒绝。升级版本矩阵使用既有合成包夹具；真实归档用于原生接纳和拒绝核验，不把它写成真实部署升级。
- `legacy-summary.json`：`legacy-full/v1` 的默认、第四平台单选、空集合 3 个额外实际 Build／Verify 候选通过；旧三平台资源保持，第四平台资源只在显式选入时增加。普通默认源码 embed 也排除其专属文件。
- `race-browser-final.log`：17 项 P6a／P6b 顶层用例在最终运行代码的 integration＋race 产物上全部通过，包括真实嵌入页面的桌面／手机配置、两账号／两成员隔离、独立作者 SDK 候选 CLI 的准确读取、持久 Inbox、取消／晚结果、缺 codec 不改保存树及原动作去重／unknown 恢复。没有 race 报告，页面错误为空；连接／成员／通知截图已人工检查。此组服务使用同一公开声明的受控原生实现，不调用真实平台或模型。
- 完整 `web_*` 1076 项、后端 P6 与旧 ServiceDelivery／BundleDoctor 定向组、公开合同与默认身份／资源组件、Catalog／架构／embed、Build 模块全组及受影响 vet 均通过。可选 CSS 稳定排序后，资源选择和兼容的定向组件再次通过；本次不宣称完整旧 Room 包、全发布目标或真实平台联合通过。

早期收据保留：首份 core 包被标准包专用的受管服务消费者正常拒绝，核验器随后以 test overlay 正向检查 core 拒绝，并补 standard 接纳／升级包，没有放宽生产安装门槛。公开 Source 转换起初遗漏通知 Application 所需的 `BindExecution` 桥，修正后沿原 Catalog 校验通过，没有放宽声明规则；独立模块最初带有本地 replace，SDK 正常拒绝后改为由 Request 统一供应映射。第一轮完整选择矩阵留存，但在发现普通默认 embed／旧资源格式的可选资源边界后停止，不把它与最终产物拼接；`joint-final` 使用补齐后的生成规则独立完成全部选择与归档。后续 CSS 稳定排序只影响多个后来可选样式的次序，当前单一第四平台输出保持一致，定向资源组件已重验。最终 verifier 的摘要和 legacy 补验单独记录，不修改已留存 SDK 原始记录。

## 完成与交接

**P6c 已完成，P6a／P6b／P6c 的受控完整平台接入出口闭合。** 新增同类 profile 工具／通知平台所需改动限于所属实现／贡献、测试和外层工厂／前端／资源／依赖元数据；共享业务中没有受控平台名称、Provider 分支或原生 DTO。作者所需公开声明均有实际消费者。

本批没有安装或重启日常服务，没有迁移日常数据、正式发布、真实平台／模型调用或 Gmail 原生能力实施。归档证据限定 macOS ARM64 的上述 core／standard 开发包；其他目标／档位及真实依赖供应保留原验收门槛。Gmail 后续使用这里的实际字段／入口，再由 G0 校准其认证、凭据隔离、程序、增量与 Google 确认语义。
