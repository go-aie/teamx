# 打包指南

本文供维护者从源码构建分发包，包含固定依赖、平台矩阵、本地与 CI 打包。下载、安装和运行见[安装与运行](../docs/installation.zh.md)；自动发布、可选签名公证和独立本地验收见[正式发行指南](releasing.zh.md)；组件原理见 [Server 架构](../docs/server.zh.md)。

Linux 维护者从构建到服务器操作的路径、当前生产门槛与 alpha 环境留存信息，见 [Linux 打包、部署与升级](../docs/linux-deployment.zh.md)。

从本地最新 commit 经 SSH 自动构建／部署 Linux amd64 standard，使用 [deploy-linux.sh](../scripts/deploy-linux.sh)；配置示例为 [deploy-linux.example.json](deploy-linux.example.json)，操作见[一条命令部署](../docs/linux-deployment.zh.md#8-一条命令部署本地最新-commit)。脚本只部署已提交 HEAD，支持预演、仅构建、依赖与已验证归档复用，并输出阶段耗时；不更改代理或复制本地运行数据。

SSH 目标用 `--host` 指定，端口可用 `--port` 覆盖；JSON 不接受 host／port。示例只含占位值，实际目录、工具链及 SRT 上游写在被 Git 忽略的 `.local/deploy-linux.json`；私钥由 SSH 配置管理。

| 目的 | 入口 | 产物位置 |
| --- | --- | --- |
| 用 GitHub Actions 构建开发快照 | [Package snapshots](../.github/workflows/package.yml) | 对应 Actions 运行的 Artifacts |
| 在本机打包 | [scripts/package.sh](../scripts/package.sh) | 默认 `dist/` |
| 推送版本 tag 自动发行 | [正式发行操作指南](releasing.zh.md) | CI 检查、8 包构建与下载复验后自动发布到 GitHub Release |

## 包型与构建目标

| 包型 | 归档内容 | 使用与构建边界 |
| --- | --- | --- |
| `core` | 无平台的基础协作、TeamX、Node/DSH、公开团队模板 | 不含平台业务、专属资源、helper、平台 CLI 或 Git |
| `standard`（默认） | core 的内容，加 glab、lark-cli、scn 及配套资源 | 平台账号由用户连接；不包含 Git |
| `full` | standard 的内容，加完整 Git 运行时 | 保留 Git／TLS 运行库和对应源码材料约束；仅用于开发／实验 |

各包均按统一 lock 组装，不从开发机复制运行时或私有状态。standard／full 包含固定 scn 0.1.33，原生文件、README 与许可证来自官方发布归档。DSH 固定为 `0.2.3-alpha.4` 预发布版本，包内 Node 为 `26.13.1`，精确依赖见 [dependencies.lock.json](dependencies.lock.json)。

仅 `linux-amd64 standard` 追加可显式选择的 SRT 资源，默认仍为原生 DSH。SRT 使用 [runtime.lock.json](srt/runtime.lock.json) 和与执行层完全一致的 npm lock，构建通过包内 npm `ci --ignore-scripts` 安装完整依赖，不使用实验目录、home 或 `latest`。SRT 锁与组装脚本也进入归档的源码输入摘要；离线缓存使用独立的目标／锁摘要目录。归档 inventory、npm lock、运行时摘要和无凭据模块加载检查纳入原 smoke。

bwrap、socat、ripgrep 选择为固定宿主前置，版本、`.deb`／程序摘要、下载地址和动态库要求随归档交付，不从构建机复制。显式 SRT 安装按合同选择 Ubuntu 22.04／glibc 2.35 或 Ubuntu 24.04／glibc 2.39 的完整依赖组，核对辅助程序及动态库，生成实际 release 的部署描述和 systemd 权限约束。此增量不改变其他目标的发行基线。普通 native 安装不检查这些依赖。配置、宿主 namespace 前置、安装与升级规则见[安装指南](../docs/installation.zh.md#linux-amd64-的可选-srt-执行)。

正式矩阵为以下四个目标 × core／standard，共 8 包。列入矩阵不代表已完成该系统、设备或真实平台的全部测试。

| 目标参数 | 系统与架构 | 验证基线 |
| --- | --- | --- |
| `darwin-arm64` | Apple Silicon Mac | macOS 15 |
| `darwin-amd64` | Intel Mac | macOS 15 |
| `linux-amd64` | Linux x86-64 | Ubuntu 24.04／glibc 2.39 |
| `linux-arm64` | Linux ARM64 | Ubuntu 24.04／glibc 2.39 |

目标包的运行条件见[安装指南](../docs/installation.zh.md#下载与校验)及 manifest 的 `qualification_baseline`；构建通过不替代该目标的用户环境验收。

**当前仍为开发预览，完整矩阵和正式发行闭环尚未验收完成。** Linux full 存在 `git_tls_runtime` 阻塞：固定 Git 归档没有携带 HTTPS helper 所需的完整 TLS 动态库。脚本会拒绝组装该包；构建机恰好安装了这些库也不能消除缺项。standard 不携带 Git，不受这一组包阻塞影响。

## 用 GitHub Actions 构建开发快照

先将打包代码及 Workflow 文件提交到 GitHub 仓库。手动入口需要 Workflow 已进入默认分支，所选构建分支也应包含完整打包代码；只推送到其他 Git 托管服务不会触发 GitHub Actions。入口条件见 [GitHub 手动运行说明](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow)。

1. 打开仓库的 **Actions → Package snapshots → Run workflow**。
2. 选择构建分支和 `profile`，通常使用 `standard`；只需团队协作时选 `core`，依赖齐全时才选 `full`。
3. 等待各平台的构建和下载复验完成。一次运行覆盖全部四个目标，不提供单目标选择。
4. 在该次运行的 **Artifacts** 下载对应平台的 `snapshot-<target>-<profile>-<attempt>`。

也可使用已登录的 GitHub CLI；将 `OWNER/REPO` 和 `BRANCH` 换成实际仓库与分支：

```sh
gh workflow run package.yml --repo OWNER/REPO --ref BRANCH -f profile=standard
```

Artifact 内含 `.tar.gz`、同名 `.sha256`、构建检查报告和 `snapshot.json`。先解开 Artifact 的外层压缩包，再按[使用说明](../docs/installation.zh.md#下载与校验)用安装器消费原始 standard 归档。名称中的 attempt 区分同一次 Workflow 的不同执行轮次。

Pull request 也会自动构建快照，默认使用 standard。快照流程不需要模型或平台账号，不执行真实模型回合，也不发布 GitHub Release。它会在匹配架构的 runner 上组装并检查最终归档，再下载同一归档重新检查；结果用于开发预览。快照 Artifact 保留 7 天。

## 在本机打包

在 Apple Silicon Mac 上，开发包和正式包都需要安装含 Swift 编译器的 Xcode 命令行工具。打包和仓库根目录的 `make build` 共用 [Mac 控件构建脚本](../scripts/build-mac-control.sh)，将 `teamx-mac-control` 和 Chrome 转接程序 `teamx-worktab` 放在 `teamx` 旁边。工作页扩展内嵌在 TeamX 程序中，用户主动安装后才写入个人目录并注册 Chrome Native Messaging。安装和复验见[仅浏览器](../docs/implementation/computer/local-c9a-2.zh.md)。完整电脑组合复用这两个程序，无需增加运行时；验收进度见 [C9a-3](../docs/implementation/computer/local-c9a-3.zh.md)。打包时还会校验随包 DSH 的原生应用签名。

Chrome 扩展默认使用本地加载。商店发布后，将 [StoreID](../internal/computer/browser/registration/registration.go) 设为已核验的商店条目 ID，重新构建 TeamX 和转接程序。商店包应使用商店分配的身份，勿沿用不匹配的开发版 manifest 公钥。用户点击安装后，TeamX 注册两个本机通信入口，并按 [Chrome 的 macOS 外部安装流程](https://developer.chrome.com/docs/extensions/how-to/distribute/install-extensions) 写入用户级 External Extensions 配置。Chrome 启动时检查安装，用户确认启用后由 Chrome 管理更新。发布前需在隔离的 Mac 用户环境验证首次启用、旧版迁移、停用和商店更新。


在目标系统与架构上准备 Go **1.27.1**、Node、Git、curl 和 tar，以下命令在仓库根目录执行。Node 用于运行编排脚本；包内 Node 与 npm 由 lock 固定并校验。tar 需要支持目标依赖的压缩格式，Linux 解包 Node 还需 xz。

```sh
# 为当前机器生成默认的 standard 开发包。
./scripts/package.sh --channel dev --profile standard

# 缓存齐全时禁止联网下载。
./scripts/package.sh --channel dev --profile standard --offline
```

`--target` 选择目标，默认是当前 Node 进程的系统与架构。**当前入口要求匹配的目标环境，不支持直接跨平台打完整包。** 例如以下命令须在 Linux amd64 环境执行；在 Mac 上设置该参数仍会被拒绝：

```sh
./scripts/package.sh --channel dev --profile standard --target linux-amd64
```

| 参数 | 含义 |
| --- | --- |
| `--profile core\|standard\|full` | 依赖供应档位；默认 standard |
| `--channel dev\|release` | 开发快照或版本构建；开发快照会记录 commit 和 dirty 状态 |
| `--smoke quick\|full` | 开发包默认 quick；正式发行和 CI 要求 full |
| `--cache-dir DIR` | 依赖缓存目录，默认 `.packaging/cache/` |
| `--output-dir DIR` | 产物目录，默认 `dist/` |
| `--offline` | 缺少任何固定依赖、目标 npm 缓存或 Go 模块缓存即失败 |
| `--recipe FILE` | 显式构建配方，档位／渠道／版本须与打包参数匹配 |
| `--binary FILE --build-record DIR` | 接纳已有 Build binary 与原 `.build` 记录，主程序不重新编译 |
| `--accept-only [--accept-report FILE]` | 只核验候选及来源，不交付归档 |

未传 `--recipe` 时按产品默认值构建：core 明确选择 `platforms: []` 和 `selected/v1`；standard 保留 GitLab、飞书、Scion 及 `legacy-full/v1`；full 默认包含 GitLab、Gmail、飞书、Scion，使用 `selected/v1`。普通开发入口也包含四平台，Gmail 当前仅支持个人部署。`profile` 决定供应方式，显式配方中的 `platforms` 决定能力；显式旧配方省略 `platforms` 仍选择原三平台，省略资源变体仍为 `legacy-full/v1`。新旧 full 属于不同组合，跨组合升级仍拒绝；需要原三平台 full 时使用显式旧配方。

新 core 与历史 core 的组合不同。历史缺 `composition` 的包仍按原三平台解释；需要原行为时提供 `{"schema_version":1,"teamx_version":"v0.0.0","profile":"core"}` 旧配方。新旧 core 均不支持常驻服务安装，不能跨组合升级或自动裁剪旧数据；已有数据须使用匹配的兼容组合。standard 在线包名、默认组合和安装升级语义保持。相同版本的不同组合使用独立输出目录，打包器拒绝覆盖已有归档。

默认构建通过独立 `build/` module 的固定 Gordis Build SDK 生成公开入口，再由原打包链核验、组包。构建期模块需要自己的固定 Go 模块缓存；`--offline` 缺缓存即拒绝。归档保存组合、原 SDK 记录、生成源码以及编译／签名后摘要，完整说明见[构建配方与接纳](../build/README.zh.md)。自定义组合使用显式 `resource_variant: "selected/v1"` 配方，辅助程序、CLI、许可证与嵌入资源按同一平台集合交付；自定义 legacy-full/v1 候选仅限接纳检查。

成功后生成 `teamx-dev-<commit>[-dirty]-<target>-<profile>.tar.gz`、同名 `.sha256` 和 `-report.json`。自定义组合在 profile 后追加完整组合摘要，输出锁和报告使用相同名称；历史默认平台组合及当前档位的产品默认组合保留原名。归档通过检查后才进入成功产物目录；参数、依赖或检查失败均以非零状态退出。

开发包使用 gzip level 1 流式压缩，正式发行使用 level 6，均保持 `.tar.gz` 格式且无需额外压缩工具。依赖装配与应用打包、压缩模块分开计算缓存身份，修改应用或压缩方式无需重装相同依赖。构建日志和 `-timing.json` 分别记录依赖装配、缓存扫描／归档／哈希与压缩成本；完整 smoke 单独记录列目录、解压和内容扫描耗时。

开发包默认快速检查真实应用启动、匿名登录资源依赖、私有路由鉴权、认证后的模型设置和干净退出；不调用上游模型或平台。需要完整归档检查时，打包传入 `--smoke full`。报告通过 `smoke_level` 区分快速和完整检查，快速报告不能作为 CI 快照或正式发行证据。

可以对归档单独重跑完整检查；将路径替换为实际文件：

```sh
./scripts/package-smoke.sh /absolute/teamx-archive.tar.gz --report /absolute/new-report.json
```

归档检查覆盖内容、权限、依赖、初始化、服务启停与固定 ACP fixture，不会调用真实模型或登录平台。真实 DSH、浏览器及用户环境测试由维护者在打 tag 前按需独立安排，CI 不消费这些报告。

## Scion 发布依赖

standard／full 使用 [scn.lock.json](../tools/scion/scn.lock.json) 中固定的官方 Scion 发布文件；四个平台分别锁定归档与二进制 SHA-256。组包保留上游 README、Apache-2.0 许可证，并将原生程序装到 `bin/scn`，封装无需依赖宿主 PATH。

上游仓库当前需要登录。冷缓存构建可向构建进程安全注入 `TEAMX_SCN_DOWNLOAD_TOKEN`（有该 Scion 仓库读取权限的原生 core token，可通过隔离的 `scn login` 换取；不是 GitHub token）；不要把 token 写入命令行、Git、部署配置或日志。下载器只对固定仓库的 asset API 使用该凭据，通过 curl 标准输入传入认证头，不随跨主机重定向转发；最终归档、摘要、缓存身份和服务配置均不保存 token。GitHub Actions 的 package／release 构建步骤读取同名仓库 Secret；外部 PR 无法访问 Secret 时须已有匹配缓存，否则构建明确失败。

也可使用已登录的原生 `scn release asset get` 下载该发布的官方文件、对照发布的 `SHA256SUMS` 及 lock 校验后，预填缓存。缓存文件名为 `<sha256>-<archive>`，默认目录 `.packaging/cache/`，与 `--cache-dir` 一致；已有缓存或 `--offline` 不需要下载凭据。Linux 远端构建使用远端缓存，可由管理员预填对应文件，无需复制本机平台账号或运行数据。

## 正式发行与维护

正式发行的包型由 lock 中的 `release.profiles` 固定为 core 和 standard。维护者完成本地检查后推送干净源码对应的 `vX.Y.Z` tag，CI 在同一次运行中自动完成检查、原生构建、独立下载复验、汇总和发布，无需模型凭据、人工 JSON 或环境审批。发布时使用已检查的原始归档，不重新构建。

本地版本构建统一使用 `./scripts/package.sh --channel release --version vX.Y.Z --profile standard`；要求精确 tag、干净源码与原生目标，使用新输出目录防止覆盖。完整操作、可选 Apple 签名与失败重跑见[正式发行操作指南](releasing.zh.md)。默认允许未签名、未公证的 macOS 包，实际下载后的系统行为仍需验证。

正式资产使用逐包 `*-verification.json` 记录 CI 检查，`release.json` 记录源码、批次、矩阵与资产摘要；报告不包含人工验收结论。安装器、许可和校验和的说明见[发行材料与许可](../docs/installation.zh.md#发行材料与许可)。

升级依赖时显式更新统一 lock、对应 npm lock、许可证及相关版本契约，重新验证受影响目标。公开模板与随包文件由 [bundle-files.json](bundle-files.json) 明确列出；本机配置、`.env`、Room 数据和平台登录资料不属于分发内容。

## 按需生成单文件离线包

用户无法访问 GitHub、需要直接转交一个压缩包时，在维护者机器上准备已有的 **standard** `.tar.gz` 和同名 `.sha256`，运行：

```sh
make package-offline ARCHIVE=/absolute/teamx-vX.Y.Z-darwin-arm64-standard.tar.gz
```

文件名替换为实际归档。默认生成 `dist/offline/<原归档名去掉.tar.gz>-offline.zip`；也可用 `OUTPUT=/absolute/delivery.zip` 指定新的输出文件。生成需要 Node、tar 和 zip；测试还需要 unzip。已有输出不会覆盖。

脚本校验原归档 SHA-256、standard 包型及 manifest 中的版本／平台，从该归档提取对应安装器，封装原始归档、摘要、安装器、`install-offline.sh` 和简短使用说明。可在维护者机器上处理其他目标的归档，不执行包内程序，不重新构建或修改原始应用包。输出单独放在 `dist/offline/`，保留候选／快照目录原有内容。

只把生成的 ZIP 发给用户。用户解压 ZIP、在其中的目录打开终端，执行：

```sh
bash ./install-offline.sh
```

无需填写归档名或解压内层 `.tar.gz`；之后使用 `teamx service` 管理。自定义 home／命令目录等参数可追加到这条命令后。底层安装器仍负责本机平台、完整包、权限、系统服务及访问认证的校验。

直接调用脚本的等价入口是 `node scripts/package-offline.mjs --archive FILE`，支持 `--output FILE.zip`；只有原始归档时，可用 `--sha256 HEX` 提供事先核对的摘要。该入口是按需转交辅助，不修改原始归档或默认 Release 资产清单。

## 随包文档

普通用户统一安装常驻服务。归档白名单包含 [install.sh](install.sh)，支持离线 `bash install.sh --archive FILE`；正式发行另外导出固定到该版本和仓库的 `install.sh`，用户可以通过 `curl …/releases/latest/download/install.sh | bash` 一次完成下载、校验、部署、启动和命令入口配置。安装器内部调用 `teamx service install`，不会要求用户再执行 install 或 init。macOS 的 `~/.local/bin/teamx`、Linux 的 `/usr/local/bin/teamx` 指向受管 `current/bin/teamx`，后续管理统一使用 `teamx service`。

`start`／`init` 保留为开发诊断入口，终端前台运行方法见[Room 开发说明](../internal/room/README.zh.md#归档调试运行)。它们不再作为普通安装的准备步骤；开发快照和旧归档不获得额外正式支持声明。

通用安装、运行和维护指南统一维护在 [docs/installation.zh.md](../docs/installation.zh.md)。[bundle-files.json](bundle-files.json) 将它原样复制为包内 `README.zh.md`；正式发布脚本也将同一来源复制为 Release 的 `README.zh.md`。指南使用文档内锚点导航，独立下载后可完整阅读，不依赖仓库中的其他文件。不再分别维护 bundle、Release 或 Server 使用说明模板。仓库内的 [Linux 维护者手册](../docs/linux-deployment.zh.md)另负责串联原生构建、部署前置、运维与环境交接，不作为另一份随包 README。

需要追溯设计、历史归档摘要或当时的验收范围时，查阅[实施记录](../docs/implementation/packaging/README.zh.md)。这些记录不作为当前操作入口。

## 选择性依赖供应的当前边界

P5b.1a 已接通构建侧供应推导：配方的平台集合与原档位规则共同决定 Go 辅助程序、随包 CLI、许可证和 manifest 的 `delivery`／`dependencies`。core 将所选平台 CLI 列为宿主依赖，standard 随包供应所选 CLI；full 固定 Git、共享 Node／DSH 和原 SRT 规则保持。prepared 缓存及 CI 指纹覆盖实际供应集合和对应输入，不能仅用同一个 profile 复用不同供应内容；相同供应可以共享已校验缓存。

自定义 selected/v1 配方现可沿原流水线制作归档；standard 使用支持新组合合同的包内安装器或 CLI，core 仍只验包、init／启动和宿主依赖，不增加常驻安装范围。同组合离线升级保留，平台或资源变体变化均按跨组合拒绝。自定义组合不进入默认在线渠道。依赖供应的历史证据见[实施记录](../docs/implementation/architecture/teamx-delivery-dependencies.zh.md)。

P5b.1b 已将 smoke、doctor 和服务归档接到同一供应投影。新包的 `build.packaging_contract` 为 `delivery/v1`，安装／程序／备份记录保存稳定组合；同组合版本更新保留，跨组合替换拒绝，旧记录缺组合时按默认全集解释。自定义在线升级在下载前提示改用精确离线归档，安装范围仍只接受本机 standard 常驻包。省略资源变体仍为 `legacy-full/v1`；显式 `selected/v1` 的隔离资源及原／派生输入盘点见[所选资源记录](../docs/implementation/architecture/teamx-selected-resources.zh.md)。切换这两种资源变体也会改变组合，原实例不能直接跨变体升级。生成运行侧窄投影使用 `node scripts/generate-delivery-policy.mjs`，原打包预检查会拒绝生成物漂移。交付合同历史证据见[消费者记录](../docs/implementation/architecture/teamx-delivery-consumers.zh.md)，真实归档／安装验收入口为 `python3 build/delivery_matrix.py --output NEW_DIR`；本机八组合 standard、两份 core 和同组合新版的联合结果见[交付结案记录](../docs/implementation/architecture/teamx-delivery-closure.zh.md)，其他正式目标仍按原发布门槛验收。
