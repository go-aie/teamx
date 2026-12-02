# TeamX 构建配方

这是独立的构建期 Go module，交付 P5a.1b／P5a.2 的配方构建及 P5a.3 的打包接纳。固定消费 Gordis Build `v0.0.0-20261202100700-2752aefedf05`，不使用相邻 SDK checkout 或 SDK replace；根 module 和产品运行依赖不增加构建库。

从仓库根运行最小候选：

```sh
cd build
GOWORK=off go run ./cmd/teamx-build \
  -recipe recipes/minimal.json \
  -source .. \
  -output-dir ../.local/build-candidates
```

构建使用依赖锁中的原生 Go 版本，当前为 Go 1.27.1；`-timeout` 默认 5 分钟，中断或到期由 SDK 取消。输出 JSON 包含 binary、`.build` 记录目录及二进制摘要。默认全集保留 `teamx-${version}-${target}-${profile}` 名称；自定义组合追加完整组合摘要。SDK 对 binary／记录目录进行排他创建，已有输出不会被覆盖。

`recipes/minimal.json` 明确不选平台；省略 `platforms` 的 `recipes/default.json` 选择 GitLab、飞书、Scion。空数组与省略含义不同，null、重复字段、重复平台、未知字段／平台／档位、移动版本查询以及冲突的版本声明均拒绝。三个内置平台与外部公开 Extension 工厂均可选择；P5a.2 已验八组合及飞书＋外部工具／Skill。

`teamx_version` 固定生成 module 的 TeamX requirement；开发样例 `v0.0.0` 是显式本地源映射的名义版本，不表示下载过该版本。指定 `-source` 时必须是明确的 TeamX Git 根目录，且原 `go.mod` 不含 replace。普通构建的 SDK 映射指向这份 TeamX 源码；记录保留绝对路径、实际 HEAD、dirty、status／tracked diff 摘要、依赖锁摘要和 Go 版本，SDK 另盘点实际 Go／embed 输入及最终模块图。不能将本地映射记录当作已发布模块解析的证据。

开发元数据沿原打包规则生成 `dev-${commit前12位}[-dirty]`。发行取值要求 `channel: "release"`、`version` 与 `teamx_version` 同为 `vX.Y.Z`，源码干净，且准确 `refs/tags/${version}^{commit}` 等于 HEAD；分支同名不能代替标签。这里也保留明确的 TeamX 源映射事实：干净标签候选可验证发行元数据，但正式发行／包接纳还须经过原流水线门槛，不接受临时 SDK 或依赖 replace。提交、状态、锁和工具链在交付记录前复核，来源改变拒绝。

生成入口只经公开 `extension.Compose`／`boot.Run`，保留 `boot.ExitError` 退出码。SDK 执行普通 `extensions check` 验证：生成入口在该只读检查中同时通过原 `boot.Run --version` 核对链接结果，再核对真实扩展集合。三项链接值仍写入原 `internal/room.distributionVersion`／`distributionCommit`／`distributionDirty`，没有运行期 setter；业务部署准入继续由 Room 判断。

## 组合与证据合同

组合身份使用以下 JSON 的紧凑编码 SHA-256（字段顺序按结构声明，入口排序），`composition.id` 为完整小写十六进制摘要：

```json
{
  "schema_version": 1,
  "entries": [],
  "fixed_base": "file-dsh/v1",
  "resource_variant": "legacy-full/v1"
}
```

平台版本、TeamX commit、工具链、时间、路径、包档位和元数据不进入组合身份，避免同组合更新被视为跨组合。它们通过规范化配方和实际 Build 记录进入构建证据；资源变体或固定基础变化会改变组合身份。`profile` 仍是 core／standard／full，`platform_program_supply` 只投影 host／bundled，不代表部署授权或实际程序已供应。P5a.3 从所选平台推导 Go 辅助程序；原全集依赖、资源、缓存与安装合同的裁剪留给 P5b。

每个候选的 `.build` 目录保留：

| 文件 | 合同 |
| --- | --- |
| `record.json` | 原 `gordis.build-record/v1alpha1` 完整 Facts：请求、解析、模块图、本地映射、实际 Go／embed 输入、命令、环境、生成文件及 binary 摘要 |
| `recipe.json` | 规范化配方、组合、固定 SDK／生成器版本、TeamX 原源码记录、实际链接元数据及原生 target |
| `manifest-link.json` | `schema_version: 1`，关联 `composition`、`profile`、`channel`、`target`、`metadata`，以及上述两个文件的完整字节 SHA-256 和编译 binary SHA-256 |
| `project/`、`dependencies.json`、`logs/` | 实际生成源码／module、真实产品依赖图和 SDK 全部命令输出 |

发行 manifest 的组合描述使用同一个 `composition` 对象；构建关联使用 `manifest-link.json` 中的摘要与元数据字段，不复制一份选择事实。P5a.3 已接通发行 manifest 及归档检查；P5b.1b 已接通安装记录和升级合同，见[交付消费者记录](../docs/implementation/architecture/teamx-delivery-consumers.zh.md)。`resource_variant` 明确为 `legacy-full/v1`：有效能力已随选择，资源字节尚未裁剪。`build.programs` 分别记录编译和签名后的包内摘要；交付合同为 `delivery/v1`，安装及备份保留组合身份，同组合可更新、跨组合拒绝；自定义归档仍待资源与安装联合出口。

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

上述 P5a.1b 验收不制作发行归档，不执行模型／平台业务或部署。实施证据见[记录](../docs/implementation/architecture/teamx-build-recipe.zh.md)。

## P5a.2：矩阵与外部工具

```sh
python3 build/matrix.py --output .local/acceptance/teamx-build-matrix
python3 build/published.py --version v0.0.5 --output .local/acceptance/teamx-build-published
```

矩阵直接验收 SDK 交付候选，复用 `testdata/platform-matrix/acceptance.py` 的依赖与启动规则；离线 ACP 夹具通过真实成员 CLI 读取平台 Skill，外部工具另核对发现、完整 Skill 和主题读取。每格保留生成源码、原 SDK 输入／模块图、元数据、三份关联摘要、命令与隔离运行数据；成功后删除大二进制。夹具不连接真实模型或平台。

外部工具在配方 `tools` 数组声明 `package`、`module`、固定 `version` 和公开 Extension 的 `name`。包必须属于声明 module，并导出 `Extension() extension.Extension`；构建检查实际模块／版本和扩展名称。可显式指定绝对 `source_directory` 供开发夹具使用，由 SDK 记录为本地映射；release 外部工具拒绝该映射。重复包／名称、版本／来源冲突与未知字段拒绝。组合 entries 是排序后的平台及外部包路径，版本与本地路径仍只进入构建证据；加入外部工具后不沿用默认包名称。

省略 `-source` 则解析固定已发布 TeamX module，不添加 TeamX replacement，记录模块校验和和完整来源提交。要求 Go 下载记录包含 Origin；代理可能省略该字段，因此 `published.py` 先以 `GOPROXY=direct` 在独立空缓存获取准确版本及来源，再执行同一构建器。缺版本、来源或校验和即拒绝，不回退相邻源码。固定版本验收目前使用已发布 `v0.0.5`；当前 HEAD 尚未发布，不能将该证据当作当前 HEAD 的无映射发行构建。旧版本 HTTP 不含当前 `platform_guidance` 字段，其验收限定为解析、实际编译、版本／帮助／静态扩展检查；当前行为由源码矩阵独立验证。

P5a.2 的历史记录见[入口构建矩阵](../docs/implementation/architecture/teamx-build-matrix.zh.md)。

## P5a.3：原流水线接纳

默认 `./scripts/package.sh` 从同一配方构建候选并接纳；不再从 `cmd/teamx` 重编 TeamX。`--profile`／`--channel`／`--version` 决定自动配方，显式 `--recipe` 须与这些参数匹配。Go 辅助程序从已核验的所选平台推导，原下载、缓存、签名、归档及 smoke 继续使用。

已有候选可直接接入，无需重编主程序（以下命令在仓库根执行）：

```sh
./scripts/package.sh --binary /absolute/teamx-candidate \
  --build-record /absolute/teamx-candidate.build \
  --recipe build/recipes/default.json --smoke full
```

`--binary` 与 `--build-record` 必须同时提供。构建模块的 `-verify-binary FILE -build-record DIR` 先核对期望配方、当前来源、SDK 请求／元数据、生成入口及原 Go／embed 输入摘要。打包器在执行前检查真实二进制目标，再以空 HOME 核对实际版本和 `extensions check`；组包前和 smoke 后重复核验，来源或摘要变化即拒绝。

自定义候选只接纳检查，不制作归档：

```sh
./scripts/package.sh --recipe build/recipes/minimal.json --accept-only \
  --accept-report /absolute/new-acceptance.json
```

可同时提供已有 `--binary`／`--build-record`；省略则通过同一 SDK 自动构建。报告保留规范化事实与摘要，自动构建的临时交付目录清理；要长期保留原 SDK 全部日志，请先独立运行 `teamx-build`。自定义候选保留既有组合摘要命名，未解禁跨组合归档／安装。

默认归档新增顶层 `composition`、`build`，将原 `record.json`、`recipe.json`、`manifest-link.json` 及生成 project 按原字节保存到 `share/teamx/build/`。`binary_sha256` 保持编译摘要，`build.programs[].packaged_sha256` 表示实际签名后的包内字节，外部报告关联 manifest／Build 记录与最终归档摘要；不会反写原 SDK 记录。归档继续交付原全集辅助程序及资源（`legacy-full/v1`），旧 manifest 沿原全集解释，未知描述版本拒绝。证据见[打包接纳记录](../docs/implementation/architecture/teamx-build-packaging.zh.md)。

可复现实际验收：

```sh
python3 build/package.py --offline --output .local/acceptance/teamx-build-packaging
```

该入口验证自动默认构建、已有默认 binary 的真实 standard 开发归档／完整 smoke、自定义 Scion 候选接纳及拒绝场景；不签名、安装、部署或调用真实平台／模型。

## P5b.1a：依赖供应与缓存

`build/recipe/platform-delivery.json` 是 Go 辅助程序和 JS 打包侧共用的静态平台归属描述，版本和下载来源仍由原依赖锁负责。确切候选接纳报告新增 `delivery`：所选平台、辅助程序、随包依赖及平台宿主 CLI；打包器核对 Go 计划与该投影。core 依赖所选宿主 CLI，standard 只供应所选 CLI，full 保留固定 Git 和原门槛。实际供应集合、相关输入与共享 SRT 决定 prepared 缓存身份，CI 复用相同推导。

当前仍只制作默认全集归档，自定义配方继续使用 `--accept-only`。交付消费者与安装升级已由 P5b.1b 接通；前端／embed 资源选择和完整八组合归档尚未开放。实现、矩阵反例及实际离线准备证据见[供应与缓存记录](../docs/implementation/architecture/teamx-delivery-dependencies.zh.md)。


## P5b.3a：隔离资源机制预验

在同一 Build 路径显式启用构建侧资源视图（从仓库根执行）：

```sh
cd build
GOWORK=off go run ./cmd/teamx-build \
  -recipe recipes/default.json -source .. \
  -output-dir ../.local/resource-candidate -isolate-resources
```

仅复制所选公开入口的实际 Go／embed 编译输入、module 文件、依赖锁与资源规则，保存于输出目录相邻的 `.resources` 目录。Web 的完整显式清单位于 `internal/web/resources.json`，唯一的 Go 变换是从它生成 `internal/web/embed.go`；默认生成文件已随源码保存，资源集合与旧全集相同。当前不选择平台 HTML／CSS／JS，不证明平台专属资源排除。

清单增删后，用同一生成器更新默认源码（仅写 `internal/web/embed.go`）：

```sh
GOWORK=off go run ./cmd/teamx-build -source .. -write-default-web-embed
```

`recipe.json.resources` 记录 `teamx.resources/v1`、规则 SHA-256、原／派生文件摘要和变换清单。原 `source` 记录不变，SDK 请求与 `localDevelopment` 如实保留派生目录的显式本地映射；固定发布源也不能伪装为未经变换的发布模块。原 SDK、recipe 及 manifest-link 摘要链继续使用。生成目录不包含 Git／日常数据，源和模块缓存不被改写；保留目录供核验，核验后可自行清理。

原 `-verify-binary` 无需另传生成选项，会根据已关联的 `resources` 重新发现原输入、执行相同固定变换并逐项核对目录文件与 SDK 编译输入；原／派生漂移、额外文件、未知 Go 内容、越界路径及已有输出均拒绝。普通 `Build`、版本来源和运行时 FS 保持原合同。隔离候选暂不进入打包接纳，实际派生资源的打包输入盘点由 P5b.3b 接续。

实际预验从仓库根执行：

```sh
python3 build/resources.py --output .local/acceptance/teamx-resource-check
```

默认和受控差异均通过同一 SDK 构建、静态候选检查及独立核验，另重复生成验证确定性。差异样本只在隔离夹具中恢复旧通配符并增加无引用资源，核对其被派生输入及实际 binary 排除；不作为平台裁剪证据。原工作树前后比较、模块校验及失败反例包含在报告中。实现与证据见[隔离资源记录](../docs/implementation/architecture/teamx-build-resources.zh.md)。
