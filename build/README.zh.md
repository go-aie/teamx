# TeamX 构建配方

这是独立的构建期 Go module，交付配方构建、原流水线打包接纳、所选资源生成及归档／安装联合验收。固定消费 Gordis Build `v0.0.0-20261202100700-2752aefedf05`，不使用相邻 SDK checkout 或 SDK replace；根 module 和产品运行依赖不增加构建库。

从仓库根运行最小候选：

```sh
cd build
GOWORK=off go run ./cmd/teamx-build \
  -recipe recipes/minimal.json \
  -source .. \
  -output-dir ../.local/build-candidates
```

构建使用依赖锁中的原生 Go 版本，当前为 Go 1.27.1；`-timeout` 默认 5 分钟，中断或到期由 SDK 取消。输出 JSON 包含 binary、`.build` 记录目录及二进制摘要。产品默认组合使用 `teamx-${version}-${target}-${profile}` 名称；自定义组合追加完整组合摘要。SDK 对 binary／记录目录进行排他创建，已有输出不会被覆盖。

`recipes/minimal.json` 明确不选平台；省略 `platforms` 的 `recipes/default.json` 选择 GitLab、飞书、Scion。Gmail 是第四个可选内置平台，`recipes/gmail.json` 是仅 Gmail 的 standard／selected/v1 开发配方。空数组与省略含义不同，null、重复字段、重复平台、未知字段／平台／档位、移动版本查询以及冲突的版本声明均拒绝。内置平台与外部公开 Extension 工厂均可选择。

Gmail 不增加 CLI、helper 或下载依赖。个人原生开发交付的 16 选择、默认／旧身份、实际归档与消费者兼容可独立复验：

```sh
python3 build/gmail_delivery.py --output .local/acceptance/gmail-g4-new
./scripts/package.sh --offline --smoke full --recipe build/recipes/gmail.json
```

该验收器使用新隔离源码副本与临时 HOME，原打包器保持原生目标、各档位依赖及安装准入。开发归档不执行生产安装、签名或发布。真实 Google 验收见 [Gmail 通知](../docs/testing.zh.md#gmail-通知)。

`teamx_version` 固定生成 module 的 TeamX requirement；开发样例 `v0.0.0` 是显式本地源映射的名义版本，不表示下载过该版本。指定 `-source` 时必须是明确的 TeamX Git 根目录，且原 `go.mod` 不含 replace。普通构建的 SDK 映射指向这份 TeamX 源码；记录保留绝对路径、实际 HEAD、dirty、status／tracked diff 摘要、依赖锁摘要和 Go 版本，SDK 另盘点实际 Go／embed 输入及最终模块图。不能将本地映射记录当作已发布模块解析的证据。

开发元数据沿原打包规则生成 `dev-${commit前12位}[-dirty]`。发行取值要求 `channel: "release"`、`version` 与 `teamx_version` 同为 `vX.Y.Z`，源码干净，且准确 `refs/tags/${version}^{commit}` 等于 HEAD；分支同名不能代替标签。这里也保留明确的 TeamX 源映射事实：干净标签候选可验证发行元数据，但正式发行／包接纳还须经过原流水线门槛，不接受临时 SDK 或依赖 replace。提交、状态、锁和工具链在交付记录前复核，来源改变拒绝。

生成入口通过 `extension.Compose` 组合声明，保留原退出码。SDK 执行只读的 `extensions check`，核对链接版本与实际扩展集合。链接值仍写入原 `internal/room.distributionVersion`、`distributionCommit`、`distributionDirty`，部署准入继续由 Room 判断。

## 选择登录和个人网关

[仅本地登录配方](recipes/local.json)在 standard 的 GitLab、飞书和 `selected/v1` 上指定 `"application_plugins": ["teamx/auth/local"]`。从仓库根目录执行以下命令。多用户运行条件和匹配配置见[本地账号示例](../docs/plugin-architecture.zh.md#多用户本地账号)。

```sh
./scripts/package.sh --offline --smoke full --profile standard --recipe build/recipes/local.json
python3 build/matrix.py --applications --output .local/acceptance/application-entries
python3 build/delivery_matrix.py --applications --output .local/acceptance/application-archives
```

- 产品默认值和显式配方均可使用 `application_plugins`。省略沿用 `boot.Run`、`teamx.main/v1` 和组合 v1。现有四个产品的默认组合和名称不变。显式列表使用 `boot/selected.Run`、`teamx.main/v2` 和组合 v2，配方版本仍为 1。`[]` 保持个人访问可用，平台与路由另选。
- [受信映射](recipe/platform-delivery.json)关联类型 ID 与扩展短名。允许单选 `teamx/auth/opencsg`，选择 `teamx/model-gateway/opencsg` 还要选择该登录。拒绝未知项、重复项和 `null`。实际启用哪种登录、issuer、凭据引用、准入和 Hub 都留在部署配置。
- 入口矩阵用五个样本核对 Go 依赖、SDK 输入、实际声明和两种 TOML，另检查错误构建记录。交付矩阵在 macOS 比较默认和仅本地两个 standard 开发包，验证跨组合拒绝、同组合更新和恢复。在原生 Linux amd64 加 `--archives-only` 制作三份归档，再运行下文的 Linux 服务验收。每次使用新输出目录。

## 组合与证据合同

组合身份使用紧凑 JSON 的 SHA-256，`composition.id` 为完整小写十六进制摘要。下面是 v1 的字段顺序和空入口示例。

```json
{
  "schema_version": 1,
  "entries": [],
  "fixed_base": "file-dsh/v1",
  "resource_variant": "legacy-full/v1"
}
```

v2 将 `schema_version` 改为 2，`entries` 包括选中的应用入口，最后在 `resource_variant` 后追加 `application_plugins`。入口和类型 ID 分别排序，空数组编码为 `[]`。显式列全原有能力也无法沿用 v1 升级身份。

平台版本、TeamX commit、工具链、时间、路径、包档位和元数据不进入组合身份，避免同组合更新被视为跨组合。它们通过规范化配方和实际 Build 记录进入构建证据；资源变体或固定基础变化会改变组合身份。`profile` 选择[已声明的产品](recipe/platform-delivery.json)，`platform_program_supply` 只投影 host／bundled，不代表部署授权或实际程序已供应。打包器从所选平台推导 Go 辅助程序；依赖、资源、缓存与安装合同按同一解析结果投影。

每个候选的 `.build` 目录保留：

| 文件 | 合同 |
| --- | --- |
| `record.json` | 原 `gordis.build-record/v1alpha1` 完整 Facts：请求、解析、模块图、本地映射、实际 Go／embed 输入、命令、环境、生成文件及 binary 摘要 |
| `recipe.json` | 规范化配方、组合、固定 SDK／生成器版本、TeamX 原源码记录、实际链接元数据及原生 target |
| `manifest-link.json` | `schema_version: 1`，关联 `composition`、`profile`、`channel`、`target`、`metadata`，以及上述两个文件的完整字节 SHA-256 和编译 binary SHA-256 |
| `project/`、`dependencies.json`、`logs/` | 实际生成源码／module、真实产品依赖图和 SDK 全部命令输出 |

发行 manifest 的组合描述使用同一个 `composition` 对象；构建关联使用 `manifest-link.json` 中的摘要与元数据字段，不复制一份选择事实。省略 `resource_variant` 继续保持 `legacy-full/v1`；显式 `selected/v1` 按同一平台集合生成资源并参与组合身份，见[所选资源与打包输入](#所选资源与打包输入)。`build.programs` 分别记录编译和签名后的包内摘要；交付合同为 `delivery/v1`，安装及备份保留组合身份，同组合可更新、跨组合拒绝；自定义 selected/v1 归档与安装见[所选归档与安装](#所选归档与安装)。

## 验证

独立模块：

```sh
GOWORK=off go test ./... -count=1 -timeout=90s
GOWORK=off go test -race ./... -count=1 -timeout=120s
GOWORK=off go vet ./...
GOWORK=off go mod verify
```

仓库根可执行实际候选验收（输出目录必须不存在）：

```sh
python3 build/acceptance.py --output .local/acceptance/teamx-build-check
```

验收器构建一个无平台开发候选和一个干净标签发行取值夹具，检查静态命令、所有关联摘要、生成文件及本地输入、模块映射、实际编译参数和输出碰撞保护；候选静态检查使用空 HOME。它审计实际 `ImportPath`，不将 Go 输出的 `XTestImports` 当作生产依赖。成功后删除可恢复源码导出和大二进制，保留报告、生成源码、Build 记录及日志。夹具源仅导出 HEAD，不复制工作树、凭据或运行数据；它不是已发布 TeamX 版本的验收。

上述验收不制作发行归档，不执行模型／平台业务或部署。

## 矩阵与外部工具

```sh
python3 build/matrix.py --output .local/acceptance/teamx-build-matrix
python3 build/published.py --version v0.0.5 --output .local/acceptance/teamx-build-published
```

矩阵直接验收 SDK 交付候选，复用 `testdata/platform-matrix/acceptance.py` 的依赖与启动规则；离线 ACP 夹具通过真实成员 CLI 读取平台 Skill，外部工具另核对发现、完整 Skill 和主题读取。每格保留生成源码、原 SDK 输入／模块图、元数据、三份关联摘要、命令与隔离运行数据；成功后删除大二进制。夹具不连接真实模型或平台。

外部工具在配方 `tools` 数组声明 `package`、`module`、固定 `version` 和公开 Extension 的 `name`。包必须属于声明 module，并导出 `Extension() extension.Extension`；构建检查实际模块／版本和扩展名称。可显式指定绝对 `source_directory` 供开发夹具使用，由 SDK 记录为本地映射；release 外部工具拒绝该映射。重复包／名称、版本／来源冲突与未知字段拒绝。组合 entries 是排序后的平台及外部包路径，版本与本地路径仍只进入构建证据；加入外部工具后不沿用默认包名称。

省略 `-source` 则解析固定已发布 TeamX module，不添加 TeamX replacement，记录模块校验和和完整来源提交。要求 Go 下载记录包含 Origin；代理可能省略该字段，因此 `published.py` 先以 `GOPROXY=direct` 在独立空缓存获取准确版本及来源，再执行同一构建器。缺版本、来源或校验和即拒绝，不回退相邻源码。固定版本验收目前使用已发布 `v0.0.5`；当前 HEAD 尚未发布，不能将该证据当作当前 HEAD 的无映射发行构建。旧版本 HTTP 不含当前 `platform_guidance` 字段，其验收限定为解析、实际编译、版本／帮助／静态扩展检查；当前行为由源码矩阵独立验证。

## 打包流水线如何接纳候选

默认 `./scripts/package.sh` 从同一配方构建候选并接纳；不再从 `cmd/teamx` 重编 TeamX。`--profile`／`--channel`／`--version` 决定自动配方，显式 `--recipe` 须与这些参数匹配。Go 辅助程序从已核验的所选平台推导，原下载、缓存、签名、归档及 smoke 继续使用。

已有候选可直接接入，无需重编主程序（以下命令在仓库根执行）：

```sh
./scripts/package.sh --binary /absolute/teamx-candidate \
  --build-record /absolute/teamx-candidate.build \
  --recipe build/recipes/default.json --smoke full
```

`--binary` 与 `--build-record` 必须同时提供。构建模块的 `-verify-binary FILE -build-record DIR` 先核对期望配方、当前来源、SDK 请求／元数据、生成入口及原 Go／embed 输入摘要。打包器在执行前检查真实二进制目标，再以空 HOME 核对实际版本和 `extensions check`；组包前和 smoke 后重复核验，来源或摘要变化即拒绝。

自定义候选可先只做接纳检查：

```sh
./scripts/package.sh --recipe build/recipes/minimal.json --accept-only \
  --accept-report /absolute/new-acceptance.json
```

可同时提供已有 `--binary`／`--build-record`；省略则通过同一 SDK 自动构建。报告保留规范化事实与摘要，自动构建的临时交付目录清理；要长期保留原 SDK 全部日志，请先独立运行 `teamx-build`。新建自定义归档请显式使用 `selected/v1`，操作见下文。跨组合替换继续拒绝。

默认归档新增顶层 `composition`、`build`，将原 `record.json`、`recipe.json`、`manifest-link.json` 及生成 project 按原字节保存到 `share/teamx/build/`。`binary_sha256` 保持编译摘要，`build.programs[].packaged_sha256` 表示实际签名后的包内字节，外部报告关联 manifest／Build 记录与最终归档摘要；不会反写原 SDK 记录。显式配方省略平台选择时继续使用原三平台（`legacy-full/v1`）；产品打包器不传 `--recipe` 时采用下述各档位产品默认值，显式 selected/v1 按选择交付；旧 manifest 沿原三平台解释，未知描述版本拒绝。

可复现实际验收：

```sh
python3 build/package.py --offline --output .local/acceptance/teamx-build-packaging
```

该入口验证自动默认构建、已有默认 binary 的真实 standard 开发归档／完整 smoke、自定义 Scion 候选接纳及拒绝场景；不签名、安装、部署或调用真实平台／模型。

## 依赖供应与缓存

`build/recipe/platform-delivery.json` 是 Go 辅助程序和 JS 打包侧共用的静态平台归属描述，版本和下载来源仍由原依赖锁负责。确切候选接纳报告新增 `delivery`：所选平台、辅助程序、随包依赖及平台宿主 CLI；打包器核对 Go 计划与该投影。core 依赖所选宿主 CLI，standard 和 opencsg 只供应所选 CLI，full 保留固定 Git 和原门槛。实际供应集合、相关输入与共享 SRT 决定 prepared 缓存身份，CI 复用相同推导。显式应用选择还把组合 ID 纳入 prepared 缓存和 CI 指纹。

所选平台同时决定供应与资源，自定义 `selected/v1` 配方可通过原入口制作归档。归档与安装的联合验证见下文。


## 隔离资源机制预验

在同一 Build 路径显式启用构建侧资源视图（从仓库根执行）：

```sh
cd build
GOWORK=off go run ./cmd/teamx-build \
  -recipe recipes/default.json -source .. \
  -output-dir ../.local/resource-candidate -isolate-resources
```

仅复制所选公开入口的实际 Go／embed 编译输入、module 文件、依赖锁与资源规则，保存于输出目录相邻的 `.resources` 目录。Web 的完整清单位于 `internal/web/resources.json`，唯一的 Go 变换是从它生成 `internal/web/embed.go`。源码开发入口包含 full 的四平台资源。开发入口与历史三平台不同时，构建器会自动为 `legacy-full/v1` 生成资源视图，保留原三平台和显式添加的平台。要按所选平台精确裁剪，使用下节的 `selected/v1` 配方。

清单或静态装配模板变更后，用同一生成器更新默认源码（写 `internal/web/embed.go` 及 `internal/web/assets/platform-contributions.mjs`）：

```sh
GOWORK=off go run ./cmd/teamx-build -source .. -write-default-web-embed
```

`recipe.json.resources` 记录生成器版本、规则 SHA-256、原／派生文件摘要和变换清单。原 `source` 记录不变，SDK 请求与 `localDevelopment` 如实保留派生目录的显式本地映射。原 SDK、recipe 及 manifest-link 摘要链继续使用。生成目录不包含 Git 或日常数据，源和模块缓存不被改写。保留目录供核验，核验后可自行清理。

原 `-verify-binary` 无需另传生成选项，会根据已关联的 `resources` 重新发现原输入、执行相同固定变换并逐项核对目录文件与 SDK 编译输入。原／派生漂移、额外文件、未知 Go 内容、越界路径及已有输出均拒绝。打包器对两种资源变体的派生输入都核验 `teamx.resources/v2` 记录。旧清单和没有派生记录的历史包沿用原合同。

实际预验从仓库根执行：

```sh
python3 build/resources.py --output .local/acceptance/teamx-resource-check
```

预验对比旧配方自动生成和显式隔离的资源视图及 SDK 编译输入。差异样本只在隔离夹具中恢复旧通配符并增加无引用资源，核对源码嵌入列表含该资源、派生输入与实际二进制均排除它。原工作树前后比较、模块校验及失败反例包含在报告中。

## 所选资源与打包输入

配方显式设置 `"resource_variant": "selected/v1"`，普通 Build 自动导出所选资源的隔离编译视图。例如：

```json
{
  "schema_version": 1,
  "teamx_version": "v0.0.0",
  "platforms": ["gitlab", "lark"],
  "profile": "standard",
  "resource_variant": "selected/v1"
}
```

使用原 `teamx-build -recipe FILE -source .. -output-dir DIR`，不必另传 `-isolate-resources`。省略该字段保持原 legacy-full/v1 与旧组合身份。切换资源变体也是跨组合，不默认放宽升级；未知资源变体拒绝。

`internal/web/resources.json` schema 2 声明完整清单及四个平台的专属文件；共享资源保持原字节。构建侧从 `platform-contributions.mjs.tmpl` 生成准确静态 JS 装配，平台专属 HTML 随其 DOM 模块整体选择，只删除未选平台的精确 CSS import，再生成 embed。生成前核对已保存的默认装配／embed，传递引用不闭合或源／派生漂移拒绝；不用运行时 FS 过滤或品牌全文删除。默认普通源码构建继续用全集生成文件。

`recipe.json.resources` 的 v2 记录关联生成器、规则、平台集合、原／派生输入及变换，SDK 保留真实本地映射。原打包器已接纳该记录；manifest 的 `source.build_inputs[].sha256` 记录原输入，变更时额外保存 `derived_sha256`，原 SDK 记录仍保存实际编译摘要。辅助程序继续从原源码编译，组包及 smoke 后同时核对两份来源；包内关联校验不依赖构建机目录仍然存在。

实际验收（仓库根，输出目录必须不存在）：

```sh
python3 build/resource_matrix.py --output .local/acceptance/teamx-resource-matrix
```

定向验收可追加 `--platforms scion`、`--platforms gmail`、`--platforms gitlab gmail lark scion` 或显式空的 `--platforms`；每次使用不同且不存在的输出目录。不传 `--platforms` 仍运行原八组合及外部工具代表的资源矩阵。相同候选同时核对原生符号、所选 API／CLI、SDK 输入、实际资源与桌面／手机浏览器和包输入接纳。四平台 16 种选择见[平台组合验证](../docs/testing.zh.md#平台组合验证)。

覆盖八平台集合与两组外部工具、实际二进制／HTTP 资源、Skill／主题、桌面手机 Chromium、普通默认编译输入对照、重复生成和打包接纳。Playwright 使用原 `packaging/verifier` 已有安装；不安装或调用真实模型／平台。

自定义归档与安装按下节联合验证。

## 所选归档与安装

将上文 `selected/v1` 配方保存为文件，从仓库根通过原打包入口制作本机归档：

```sh
./scripts/package.sh --recipe /absolute/selected.json --profile standard --offline --smoke full
```

自定义组合的归档、输出锁和报告名均追加完整 `composition.id`，例如 `teamx-dev-COMMIT-darwin-arm64-standard-COMPOSITION.tar.gz`；只有当前产品默认组合保留原名。`legacy-full/v1` 仍允许原三平台且无附加扩展的历史组合归档，其他旧资源配方仅支持 `--accept-only`。版本更新不改变组合身份，平台、扩展入口或资源变体变化则拒绝跨组合升级；旧全集记录按 legacy-full/v1 解释，不能直接替换成 selected/v1。

standard 和 opencsg 使用包内 `install.sh --archive FILE` 或原 `service install`；已有同组合安装用 `service upgrade --archive FILE`，自定义组合不使用默认在线渠道。core 只验包、隔离 init／启动及宿主依赖，不增加常驻服务安装范围。离线 ZIP 保留同一组合名和原归档字节。

macOS 原生联合验收会创建独立目录、端口及临时 launchd 标签，并在结束后停止这些任务：

```sh
python3 build/delivery_matrix.py --output .local/acceptance/teamx-delivery-matrix
```

八集合 standard、全集／空集合 core 均制作真实归档并完整 smoke；另制作相同空集合的新版本，验证同组合升级。standard 安装验证使用原服务 owner 和真实 launchd，随后用安装后 HTTP 资源运行桌面／手机 Chromium；保留每份归档、manifest／Build 摘要和报告。`--resume` 可重新核对已有归档；未完成安装目录须先检查停止状态并移走，避免覆盖证据。该入口不覆盖其他 OS／架构、签名、正式发行或真实模型／平台验收。

分别验证各选择的归档、standard 安装与停止、浏览器页面、同组合升级及备份恢复。其他原生目标、签名及正式发布仍需独立验证。

Linux 服务采用前优先补实际部署组合的关键差异，复用已验证的八组合选择逻辑。两份同包型、同组合的 standard 或 opencsg 归档均须先在原生 Linux 完整 smoke；再通过独立 systemd 环境验证 SRT、升级和恢复：

```sh
go build -o /PRIVATE/tools/srt-installed-probe ./testdata/linux-delivery
sudo python3 build/linux_delivery_matrix.py \
  --archive /PRIVATE/initial/INITIAL-standard.tar.gz \
  --next-archive /PRIVATE/next/NEXT-standard.tar.gz \
  --deployment-only --srt-probe /PRIVATE/tools/srt-installed-probe \
  --source /PRIVATE/frozen/source --output /PRIVATE/evidence \
  --image EXISTING_SYSTEMD_IMAGE
```

仅本地变体使用 `local`、`local-next` 的归档作为上面两个输入，另传 `--other-archive /PRIVATE/product-standard/ORIGINAL-standard.tar.gz`。该模式使用 managed Profile，在隔离环境创建本地账号，核对密码登录、跨组合拒绝、升级重启和恢复后再次登录。

使用独立的 systemd 容器、受保护的源码快照和普通服务账号，不挂载日常 Home，不操作宿主的 `teamx.service`。Linux 重点检查实际部署组合及必要的拒绝场景。探针在容器内用回环模拟网关对普通模型执行两轮。opencsg 产品另验 Auto 插件的私有文件、依赖加载、档位和跨轮标识。探针使用同一源码和安装包内的 DSH，未调用真实模型。容器镜像须包含 `libatomic1`，用于运行包内 Node 26。


## 产品默认值与交付

[产品声明](recipe/platform-delivery.json)版本 3 在 `product_defaults` 中维护产品。只有无配方打包采用产品默认选择。显式配方省略平台、旧清单没有组合时仍沿用历史三平台。显式空平台保持为空。核验快照时从指定源码读取声明和依赖锁，版本 1、2 的旧声明沿用当时的选择和同名供应。

在隔离副本的 `product_defaults` 中加入下面的条目即可复用已有能力。产品名用小写字母开头，可包含小写字母、数字和连字符。平台按名称排序且不重复。供应名引用 [dependencies.lock.json](../packaging/dependencies.lock.json) 的 `profiles`。服务目标取自同一锁的 `targets`，空列表禁止常驻安装。路由使用声明文件内 `model_routing_entries` 的 ID。

```json
{
  "custom": {
    "platforms": ["gitlab", "scion"],
    "resource_variant": "selected/v1",
    "supply": "standard",
    "service_targets": []
  }
}
```

在仓库根目录重新生成并检查投影，然后构建开发包。

```sh
node scripts/generate-delivery-policy.mjs
node scripts/generate-delivery-policy.mjs --check
node scripts/package-ci.mjs plan custom
./scripts/package.sh --profile custom --smoke full
```

生成器同步更新独立构建模块的 [supply.json](recipe/supply.json) 和运行时的 [policy.json](../internal/delivery/policy.json)。前者仅含依赖名和目标，后者还包含平台归属、路由和产品声明。两份投影均随源码提交。示例包包含 GitLab、Scion、glab、scn 和两个辅助程序，没有飞书、Gmail、Auto 或 SRT。产品名保持 `custom`，不能借用 standard 的服务、发布、下载或迁移权限。GitHub Actions 手动入口和远程部署入口仍有各自的选择限制。

四种产品统一使用 `selected/v1`。core 不选平台，standard 选择 GitLab 和飞书，opencsg 再加入 Scion 与 OpenCSG Auto，full 另含 Gmail 和 Git。详见[包型与构建目标](../packaging/README.zh.md#包型与构建目标)。普通 `cmd/teamx` 沿用 full 的平台和 Web 资源，不加载 Auto。

自定义配方独立选择模型路由。例如，下列配方只启用 Auto，既不加载平台，也不要求平台 CLI。

```json
{
  "schema_version": 1,
  "teamx_version": "v0.0.0",
  "profile": "opencsg",
  "platforms": [],
  "resource_variant": "selected/v1",
  "model_routing": "opencsg-auto"
}
```

省略 `model_routing` 或填写空字符串会排除插件。未知值、与所选外部工具重名均被拒绝。路由工厂与平台和工具的入口一起排序并参与组合 ID 计算。`composition.default` 仅标记 v1 历史三平台且无其他扩展的集合，产品匹配还要核对资源变体和应用选择。当前产品默认组合使用简洁包名，其他组合追加完整 ID。旧 standard 与新 standard、opencsg 的组合 ID 均不同，常规升级不能跨组合。

验证产品归档可运行以下命令。去掉 `--archives-only` 会在支持的 macOS 环境中额外运行隔离安装测试。

```sh
python3 build/delivery_matrix.py --products --archives-only --output NEW_PRIVATE_DIR
```

该模式在独立副本中加入上述 custom 产品，另覆盖 core、standard、opencsg、目标允许时的 full、一个 Gmail 自定义组合、显式旧 core 和第二个 standard 版本。检查归档、完整冒烟、实际编译输入、生成入口、插件脚本和平台资源。新旧 core 和 custom 均须拒绝常驻安装。
