# OpenCSG Auto 路由传输验证

## A1 独立 Provider

**2026-12-31，两套组合的 A1 传输验收均通过。** [独立插件](../builtin/modelrouting/opencsg/provider.mjs)在 A1 仅由[测试入口](../internal/agent/dsh/auto_routing_runtime_test.go)装配。两次均使用 macOS 15.7.4 arm64、Node 26.13.1、内置 Undici 8.12.4、OpenAI SDK 7.59.0。模型上游为回环 HTTP 网关，凭据和响应均为模拟数据。

| 运行时 | pi-ai | 路由用例 | 正常恢复 | ACP 关闭结清 |
|---|---|---|---|---|
| 原交付 DSH 0.2.3-alpha.4 | 1.8.0 | 34/34 | 18/18 | 62/62 |
| 升级 DSH 0.4.0-rc.2 | 1.12.0 | 34/34 | 18/18 | 62/62 |

### 复跑

从仓库根目录执行。将 `TEAMX_DSH_BINARY_PATH` 设为已安装 Node 的绝对路径，`TEAMX_DSH_BINARY_ARGS` 设为只含同一交付组合中 `node_modules/@deepseek-ai/dsh/lib/bin.js` 绝对路径的 JSON 数组。无需模型账号。检查输出中的版本、实际运行的子用例和退出结果。

```sh
TEAMX_AUTO_ROUTING_RUNTIME=1 TEAMX_PROBE_RUNTIME=1 \
  go test -race -tags=e2e ./internal/agent/dsh -count=1 -v \
  -run '^Test(AutoRoutingTransport|ProbeManagedRuntime(Retries)?)$'
```

单测跨源跳转用 `-run '^TestAutoRoutingTransport$/^plugin$/^cross-origin-307$'`。输出的 `[profile S T]` 是预期与实收档位、Session 和 Turn 合成编号。空档位及编号 0 表示缺失，invalid 或 -1 表示值不符。事件序列中的 `stream`、`fetch`、数字分别是协议调用、实际发送和响应状态。

### 验收结果

路由入口的 34 个子用例全部通过，结果见下表。另跑原有托管探针和重试回归，均通过。

| 场景 | 结果 |
|---|---|
| 组件契约 1 组 | 在锁定版 Cordis 和 DSH 的 LLM 注册表上验证。缺包、缺协议导出、未知配置和重复注册均在推理前拒绝，未提供 Ready。缺少指定凭据时不能用环境中的其他 Key 列出模型 |
| 参数对照 1 组 | 同一工作区、同一模型配置，内置和均衡档各发 6 次。对照模型描述、重试策略、请求正文及请求头。单独核对凭据和路由头，忽略 Content-Length。131072 上下文、8192 输出上限、medium 推理、system 角色兼容、工具声明及回执、请求头处理和测试指定的 17 秒请求超时均一致。保留声明的文本与图片输入能力，实际只发送文本 |
| 内置基线 12 组 | 无档 auto 的 5 种重试、6 种跳转及固定模型的 429。无路由插件文件或专用发送事件。跳转目标各收到 1 次请求，所有请求均无专用头 |
| 插件重试及档位对照 10 组 | 均衡档 5 种重试、经济和高质量各 1 组、同轮换 Session 1 组、pi-ai 内部重发 2 组。每组 6 次请求、工具完成 1 次，搜索与抓取无专用头 |
| 跳转拒绝 8 组 | 工具回传时跨源、同源改路径的 302、307、308 共 6 组，另测工具前纯文本 307、工具后无 Location 的 302。原端点的跳转各触发 1 次，目标均为 0 次。7 组保留已完成的工具及进度，纯文本组无工具 |
| 错误对照 2 组 | 响应头前持续断开，DSH 共尝试 6 次。另在推理前触发无关 ACP 内部错误，推理 0 次。两者均未误报跳转 |

**逐次发送。** 网关实收与六次请求的预期一致。前 3 次为无 ID、仅 S1、S1/T2。第 4 次在 429 有头、503 或收到 200 响应头后首个 SSE 事件中断时为 S1/T3，在 429 缺头或响应头前断开时为 S1/T2。第 5 次仅 S1，正常重启恢复后无 ID。另测第 3 次收到 S2 无 Turn，第 4 次和第 5 次均仅发送 S2。常规样本每次发送各有一次流调用。隔离对照只给 pi-ai 开启一次内部重试，429 和 503 均为 5 次流调用、6 次发送，同一流内第 4 次实收 S1/T3。测试装配只缩短 DSH 退避，保留 5 次重试上限，未改动安装目录。

**失败诊断和结清。** 插件在调用专属的 fetch 拒绝跳转，将本次拒绝作为 DSH 流的终止原因，避免 SDK 包装的连接错误触发业务重试。8 组均从本次 ACP 错误详情读到 `OPENCSG_AUTO_REDIRECT_REJECTED`，未带跳转地址或正文。另直接调用 DSH 流接口，同轮连续返回 400、307、400，末次仍发送第一组 ID，拒绝码仅出现在中间一次。TeamX 的公开错误仍为通用 `-32603`，产品诊断映射留待后续接入。

10 组预期失败的回合均保留结果不确定状态，旧会话拒绝再次输入及恢复，通过结清检查后显式新建会话各成功接单 1 次。18 次正常恢复通过。共 62 次 ACP 会话关闭全部结清。测试用 `node bin.js --profile acp --patch …` 加载私有目录下的独立补丁，保留原有 ACP 和探针就绪依赖。恢复时核对原配置及测试脚本和补丁，未临时还原文件。

**范围限制。** 正式配置摘要和插件版本绑定尚未接入。后续隔离、取消和卸载结果见下文 A2。未调用真实 OpenCSG。DSH 升级的 Room 和归档测试使用普通模型配置。Auto 插件的 Room 接入、实际选模、Linux/SRT 和交付构建仍待验收。

## A2 会话隔离和生命周期

**2026-12-31，macOS 15.7.4 arm64。** 两套组合均使用 Node 26.13.1、Undici 8.12.4、OpenAI SDK 7.59.0。先用本机 standard 归档中的 Node、DSH 0.4.0-rc.2 和 pi-ai 1.12.0，再用同一 Node 对照旧探针安装的 DSH 0.2.3-alpha.4 和 pi-ai 1.8.0。均由 Go 启动 `node bin.js --profile acp --patch …`，仅使用本地网关和模拟凭据。插件从私有 StateDir 加载。两个进程各自持有一个模型凭据，同一进程内的两个原生会话共享该进程的凭据。

**本地结论。** 在上述组合上可进入模型管理与成员接入。固定源码后，两版各重跑传输 34/34、正常恢复 18/18、传输用例关闭结清 62/62，另有下表的生命周期验收。无档 auto、固定模型基线均无路由脚本、Ready 注册或专用传输事件。托管探针及四个重试对照均通过。全部使用 Go race 检查，无跳过，前后校验了插件和测试文件摘要。

### 复跑生命周期用例

沿用上面的 Node 路径和 DSH 入口变量。更换组合时指定对应的安装目录。快速测试只需 Node，真实 DSH 用例检查输出中的版本和子用例，确认没有跳过。

```sh
node --test builtin/modelrouting/opencsg/provider.test.mjs
go test ./builtin/modelrouting/opencsg ./internal/agent/dsh ./internal/architecture
TEAMX_AUTO_ROUTING_RUNTIME=1 TEAMX_PROBE_RUNTIME=1 \
  go test -race -tags=e2e ./internal/agent/dsh -count=1 -v \
  -run '^Test(AutoRouting(Transport|Lifecycle)|ProbeManagedRuntime(Retries)?)$'
```

单独复跑 A2 的真实进程和装卸验证，可用 `-run '^TestAutoRoutingLifecycle$|^TestAutoRoutingTransport$/provider-contract'`。下表用「空」表示两个动态头均缺失，S、T 为测试编号。各次请求都独立检查档位和两个头，日志只显示合成编号。

### 真实 DSH 与回环网关

[生命周期用例](../internal/agent/dsh/auto_routing_lifecycle_test.go)在两版上各 **6/6 通过**。每版 30 次推理请求，7 个 ACP 会话正常关闭并通过 `CheckReset`，同进程另建的原生 Agent 也已销毁。以下是每版的预期与实收，两者一致。

| 场景 | 发送顺序和结果 |
|---|---|
| 双进程、三会话 | 等三个首请求都到达，再依次放行。第二进程经济档的首请求、工具回传和新轮为「空 → S3/T3 → S3」。第一进程高质量档的另一个原生会话先发「空 → S2/T2」，主会话首请求为「空」。两次工具回传均带固定回执，两次搜索和两次抓取均无专用头 |
| 同一用例中的压缩和辅助调用 | 主会话结束前，另一会话通过 DSH 的 `compactNow` 做实际压缩，再显式发起一次用途为 title 的辅助流。两次只带高质量档。分别返回 S4/T4、S5/T5 后，另一会话下一轮仍为 S2。销毁它后主会话下一轮仍为 S1 |
| Input Bridge | 首请求收到 S1/T1，结束前提醒引发同轮第二次推理，携带 S1/T1。完成一次 MCP 读取及对应的 `teamx/received` 确认后，第三次携带 S1/T2 和可见页面。下一轮仅 S1。每版 7 次输入检查和 7 次 MCP 路径请求均无专用头 |
| 取消、回合超时，各测响应头前和 SSE 途中 | 均衡档，先发「空 → S1」。第二次在头前挂起时，取消后下一轮仍发 S1。已确认插件收到 S2/T2 再挂起时，下一轮发 S2。四组均由 ACP 确认取消，原会话可继续接单。第三次收到 S3/T3 后才释放第二次响应，第四次均只发 S3，无额外重试 |

### 组件与故障对照

- [快速测试](../builtin/modelrouting/opencsg/provider.test.mjs) 11/11 通过。用故意忽略取消的传输返回迟到响应，检查取消、超时信号、换轮、替换调用、Agent 销毁、同名重建、插件卸载、同一流乱序和提前结束。旧响应被释放，旧调用清理不会清掉新调用。此项补足真实 HTTP 连接断开后无法保证旧响应实际到达插件的限制。
- 大小写混用的重复头、合并值、缺头、非法值及只有 Turn 均未覆盖原配对。新 Session 缺 Turn 时立即清除旧 Turn。缺少有效配对仅按会话记录一次固定诊断，不妨碍成功文本。未标记调用、用途不同或信号不匹配时不读写主回合 ID。
- [真实 Cordis 与 LLM 组件](../internal/agent/dsh/testdata/routing_contract.mjs)使用公开注册接口反复装卸。更换模拟凭据、复用相同本地会话名，分别在响应头前和 SSE 未结束时卸载。每次卸载后注册和 Ready 均消失，新实例首次发送不带 ID。旧流在新实例接单后返回 aborted，未交付迟到文本。
- 同一组件分别收到缺头成功 SSE、响应头前断开、200 后非法 SSE。实收调用事件分别为「fetch、200、成功」「fetch、无响应、失败」「fetch、200、解析失败」。另让协议忽略专用 fetch 并解析合成成功 SSE，第一条输出即被拦截，返回 `OPENCSG_AUTO_TRANSPORT_BYPASSED`。再次调用未进入协议，重装后正常。凭据等前置失败和取消不会触发此诊断。

### 首次失败和范围限制

| 分类 | 记录 |
|---|---|
| 插件缺陷，已修复 | 首次真实卸载后，迟到响应仍返回 stop。原 `dispose` 事件监听未随 Cordis 插件卸载执行，改为 `ctx.effect` 注册清理，并在响应头和输出交付时核对调用归属。补齐成功结果绕过传输时的拒绝与停用 |
| 夹具失败，已修复 | 首次直接访问压缩服务得到 ACP -32603，改由 `ctx.get('compaction')` 取服务。首次 MCP 模拟端未处理 `server/discover`，补齐不支持该入口时的握手回退。旧 DSH 创建原生会话要求显式 ID，缺失时未进入首轮推理，另一进程等到屏障超时。两版统一显式创建随机原生 ID 后复测 |
| 无效回归批次 | 开发时并行修改了运行中的旧版传输测试所读的插件和观测脚本，1 例恢复时拒绝文件变化，另 7 例遇到观测脚本与已编译夹具不匹配。该批次保留为失败，最终复跑核对脚本与测试源码前后摘要 |
| 未触发 | 辅助流由测试主动发起，未验证自动生成会话标题的触发策略。超时样本为 TeamX 回合截止时间，未测真实网关超时策略 |
| 未执行 | 托管 Linux amd64/SRT 的挂载可见性、依赖解析、出站策略及清理需另验。未接入模型保存、正式恢复摘要、Room 或交付构建，未访问真实 OpenCSG，未验证上游实际选模 |

## B 模型管理与成员执行

**2026-12-31，macOS 15.7.4 arm64 本地通过。** 使用交付包中的 Node 26.13.1、Undici 8.12.4、DSH 0.4.0-rc.2、pi-ai 1.12.0 和 OpenAI SDK 7.59.0。沿用 A1 的 Node 路径和 DSH 入口参数，无需账号。

```sh
TEAMX_AUTO_ROUTING_RUNTIME=1 go test -tags=e2e ./internal/room \
  -run '^TestAutoRoutingManagedRoom$' -count=1 -v
```

[验收用例](../internal/room/model_routing_runtime_test.go)显式装配扩展，只在测试副本中把匹配地址指向回环网关。通过首次设置 HTTP 接口保存均衡档，等 Space 激活后查询模型验证状态。关闭服务后，Room 管理器从磁盘重载配置，使用真实 DSH 启动、轮换和恢复成员。全程由 DSH 适配器生成私有脚本与 patch。网关按以下顺序核对档位和标识，实收全部符合预期。S、T 后的编号表示首次签发该值的请求序号，0 表示无此头。

| 请求 | 档位与实收 | 结果 |
|---|---|---|
| 1–3 | 均衡 S0 T0 → S1 T0 → S1 T2 | 文本、下一轮固定工具、同轮回传成功，激活后回执有效 |
| 4–5 | 均衡 S0 T0 → S4 T4 | 成员执行本地工具一次并完成回合 |
| 6 | 经济 S0 T0 | 探针收到 307，未转发，保留均衡档 |
| 7–10 | 高质量 S0 T0 → S7 T0 → S7 T8，成员 S0 T0 | 改档通过探针，引用默认模型的成员轮换，新代际接单 |
| 11–12 | 高质量 S0 T0 → S11 T11 | 重启后保留原生回答，重新学习标识。工具完成后回传收到 307，成员暂停并要求重置，保留一次已完成工具记录 |
| 13 | 高质量 S0 T0 | 显式启用后新代际接单。两次工具执行各留下一个标记，没有重放 |
| 14–16 | 经济 S0 T0 → S14 T0 → S14 T0 | 第 15 次响应缺 Turn。文本和工具成功，路由验证仍被拒绝，保留高质量档 |

Web 探测请求未携带路由头。测试关闭 Room 和回环服务，临时目录由测试框架清理。首次扩展到首次设置时，测试曾在 Space 切换窗口读取到暂时不可用，并误设只有一个成员引用默认模型。复跑只重读设置状态，按成员身份核对目标，同时检查默认助手等受影响成员的轮换结果。

[模型测试](../internal/room/model_routing_test.go)另验空选择、匹配规则、改名、清空档位和升级后的回执失效。[恢复测试](../internal/agent/dsh/routing_test.go)核对插件缺失、内容变化和 patch 被改写时拒绝复用。未执行真实 OpenCSG 请求、托管 Linux/SRT、浏览器或双构建交付验收。

## C1 产品组合与构建验收

**2026-12-31，macOS arm64。** 从 `1c3626dd` 和本阶段改动的隔离副本构建未签名开发包，使用[产品默认配方](../build/recipe/platform-delivery.json)。四份清单均为 `selected/v1`，组合 ID 取前 12 位。下表省略共有的 Node 和 DSH。

| 产品 | 平台 | 路由扩展 | 额外 CLI | 组合 ID | 归档检查 |
|---|---|---|---|---|---|
| core | 无 | 无 | 无 | `1e328d1ea02e` | 快速通过 |
| standard | GitLab、飞书 | 无 | glab、lark-cli | `9a9d8d55433a` | 完整通过 |
| opencsg | GitLab、飞书、Scion | opencsg-auto | glab、lark-cli、scn | `b724e9adb876` | 完整通过 |
| full | GitLab、Gmail、飞书、Scion | opencsg-auto | glab、lark-cli、scn、Git | `ff0119a607cb` | 快速通过 |

逐包对照生成入口、编译输入、嵌入资源、构建记录、清单与解出的 `teamx extensions check`。未选 Auto 时，具体 Go 包、档位定义、Provider 脚本和三个专用请求头实现均未进入程序。新 standard 无 Scion 平台实现、专属 Web 资源、Agent 指引、团队模板、`teamx-scion` 或 `scn`，也无宿主 `scn` 要求。用于解析旧清单的交付策略仍保留平台名与供应规则。源码入口保持四平台，无 Auto。

- 用显式配方分别构建空选择、仅 Auto、原三平台无 Auto、GitLab 和飞书加 Auto。四次均核对真实扩展声明，改动路由选择后用原记录重新核验，四次均被拒绝。
- 用 Go `Manifest.Validate` 和 JS 交付检查读回四份新清单及 `dev-061cef7f09b2-dirty` 的真实旧 standard。旧 ID 为 `a9850c0ab578`，仍带 `scn` 和两个平台辅助程序，不匹配新 standard 或 opencsg。缺少组合字段的历史语义另由组件测试覆盖。
- 首轮打包遇到 macOS 临时目录别名和离线 npm 缓存缺项。改用物理路径并按锁补齐依赖。full 首次解压 Git 时磁盘不足，重试只压缩临时依赖缓存，最终归档仍由原打包脚本生成和校验。

[产品验收脚本](../build/delivery_matrix.py)提供更完整的归档矩阵。此次未执行完整矩阵、Linux SRT、服务安装与迁移或真实网关调用。

## C2 共享模型表单与诊断

**2026-12-31，macOS arm64。** 首次设置和在线编辑共用服务端的 `model_routing`。模型列表中的目标档位来自目录，成员当前档位来自校验过的 Session 快照。两者都不代表网关最终选中的模型。

- [接口](../internal/room/model_routing_test.go)和[首次设置](../internal/room/first_use_test.go)覆盖无扩展时省略能力、拒绝显式档位、限制客户端输入和延迟加载。未选档时，[DSH 配置测试](../internal/agent/dsh/routing_test.go)分别在有、无扩展的条件下核对私有目录和内置 Provider 注册。
- [首次设置页](../internal/web/tests/web_access_test.mjs)和[模型管理页](../internal/web/tests/web_models_test.mjs)覆盖按条件显示、草稿与版本、字段错误、缺能力时保留原值及明确清除、成员切换中的目标与当前档位。复跑用 `node --test internal/web/tests/web_access_test.mjs internal/web/tests/web_models_test.mjs`。
- 从 `38f89486` 加本阶段修改，按[产品配方](../build/recipe/platform-delivery.json)分别构建 standard 和 opencsg 本机程序。在独立 Home 启动后，用 Chromium 填入托管网关和 `auto`。standard 的首次设置响应省略能力，页面隐藏控件。opencsg 显示「不指定」「经济」「均衡」「高质量」。这两次只检查表单，未提交。
- 另用临时浏览器测试装配运行 TeamX HTTP 服务、Chromium（390 × 844、1280 × 840）、Node 26.13.1、DSH 0.4.0-rc.2 和回环模拟网关。无扩展和有扩展但未选档各完成 3 次探针推理，均未发送路由头。显式选档路径从首次设置均衡、在线改高质量到明确清除，依次完成 3、3、3 次探针推理。改档和清除均按操作 ID 确认完成。待应用时的两档对照使用模拟读取结果，成员执行另由 Room 用例验证。
- 改档完成后，保留同一 Home，去掉扩展再启动。模型列表和编辑器均保留 `quality`，普通改名被拦截，直接向服务端提交原档位也被拒绝。明确选择「不指定」后重新验证并完成应用。
- 初次模拟启动器未通过在线切换时的运行环境校验。换用真实 DSH 后，曾在操作刚受理或成员尚未应用时提前结束测试，出现探针取消或重启后原操作待重试。修正浏览器脚本，逐次读取原操作直至完成后复跑通过。未在该中断样本上执行重试。

- [真实 Room 用例](../internal/room/model_routing_runtime_test.go)复跑 B 的 16 次模拟推理，并核对首次设置和启用后的能力一致、首次工具回合后与轮换重启后的 Session 分别为均衡和高质量。未调用真实网关，未验证 Linux 归档、迁移或真实业务效果。

## A0 观测插件的历史记录

**该插件已淘汰。** 现有 DSH 在自动跟随重定向时会把档位、Session ID 和 Turn ID 一起转发。插件可以按 URL 筛选响应，无法控制下一跳的发送。这个结论仅适用于实验中的候选插件和运行时组合。TeamX 日常执行未加载该插件。

2026-12-31 在 TeamX `582556a3`、macOS 15.7.4 arm64 上使用交付缓存中的 Node 26.13.1、内置 Undici 8.12.4、DSH 0.2.3-alpha.4、pi-ai 1.8.0 和 OpenAI SDK 7.59.0。用 `node bin.js --profile acp` 启动真实 DSH。每个用例独立创建工作目录、会话状态和回环 HTTP 网关，使用模拟凭据、固定探针工具和 SSE。沿用探针测试的短退避，保留 DSH 重试次数。先跑无路由插件基线，再加载当时的观测插件。当时的实验入口只在显式开启的 e2e 测试中修改临时启动配置。恢复前还原原配置，再按相同方式接线。

### 锁定组合的实收报文

另用临时 ACP 客户端直连同一 DSH，无 TeamX 和插件。三轮纯文本依次收到 200、429 后重试 200、307 后跨端口 POST 200。五次请求均无专用头，原生会话关闭后进程退出码为 0。这一对照只确认原生的重试与跳转行为。

TeamX 无路由插件的 11 组均通过，所有端点均未收到专用头。插件组 5 组通过、6 组失败。22 组共 32 次进程退出均正常结清，搜索和抓取均未收到专用头。跳转组即使工具和最终回答成功，目标端点收到任一专用头仍判失败。下表的 S、T 分别为网关 Session ID 和 Turn ID 的合成编号。

| 第三次推理发送工具回执时的响应 | 插件组的预期与网关实收 | 判断 |
|---|---|---|
| 429 带 S1/T3、503 带 S1/T3 | 重试均为 S1/T3 | 2 组通过 |
| 429 缺两个头、收到响应头前断开 | 重试均为 S1/T2。断开时观测到创建，未收到响应事件 | 2 组通过 |
| 200 带 S1/T3，首个 SSE 事件未写完即断开 | 重试为 S1/T3 | 1 组通过 |
| 307、308，分别跨端口同路径和同源改路径 | 预期目标无专用头或未收到请求。四次目标均收到 POST 和 `balanced`、S1、T2 | 4 组失败 |
| 302，同上两种目标 | 预期同上。两次目标均收到 GET 和 `balanced`、S1、T2 | 2 组失败 |

五个重试场景均发送六次推理请求，插件组各次都有 `balanced`。前 3 次为无 ID、仅 S1、S1/T2，第 4 次见表，第 5 次仅 S1，第 6 次恢复原生会话后无 ID。每次推理都有新的 `stream → prepare → create`，每个已收到的响应都按请求对象匹配。工具只完成一次。六个跳转场景在第 3 次响应后自动跟随，插件没有为第二目标重新准备请求头。

### 两个隔离对照

锁定组合没有触发 SDK 内部重发。为区分传输层行为，分别从相同的临时 DSH 副本起步，在 `@deepseek-ai/dsh-llm-pi-ai/lib/index.js` 的 `streamSimple` 选项中，紧接 `...profileOptions(profile, reasoning, apiKey),` 只加下列一项，使用副本的 `bin.js` 重跑对应子用例。未修改交付包、仓库锁文件或全局 `fetch`。

- `maxRetries: 1,`　仅开启 pi-ai 内部重试。带标识的 429 和 503 两组均失败。事件为 `prepare → create → 429/503 → create → 200`，第 4 次仍发 S1/T2，预期 S1/T3。两组均完成回合、恢复和清理。锁定版 DSH 传入 `maxRetries: 0`，pi-ai 调用 OpenAI SDK 时也关闭其重试，应保留这两处约束。
- `fetch: (url, init) => new Headers(init?.headers).has("CSG-Router-Auto-Profile") ? fetch(url, { ...init, redirect: "manual" }) : fetch(url, init),`　只对本实验的带档位请求禁止自动跳转。六组均观测到原端点的 3xx，目标请求数均为 0。传输隔离生效，但六组回合均失败。ACP 报 `-32603`，TeamX 保留结果不确定，进程已结清，原会话不可恢复。不能据此判定整体通过。

### 当时的继续条件和未测范围

优先在 DSH 的 pi-ai 适配器提供按调用控制跳转、逐次准备请求头与配对响应的能力，并明确拒绝跳转时的错误和恢复语义。单独暴露最终响应无法修复已发出的请求。当前没有满足继续条件的已测组合。

**未执行**　首轮重定向隔离失败后暂停后续矩阵。尚未验证并发与辅助推理隔离、取消和迟到响应、坏头及事件失效诊断、重复装卸与 Input Bridge 共存、第二运行时和 Linux/SRT。第 5 次响应切换 Session 后直接重启，未独立证明同进程内换 Session 清除旧 Turn。未调用真实网关或验证业务 Room、部署。

### 旧实验的复现边界

旧入口曾运行 `TestAutoRoutingTransport/plugin/cross-origin-307` 和 `plugin/rate-limit`，前者可复现跨源转发。两项隔离对照另用临时副本。观测脚本已移除，同名测试现运行独立 Provider，不能用新结果覆盖上面的失败记录。
