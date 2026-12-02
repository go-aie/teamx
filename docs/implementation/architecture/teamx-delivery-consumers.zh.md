# P5b.1b 交付消费者与升级边界

2026-12-02，基于 `3311c12` 加既有工作树实施。接续 [P5b.1a](teamx-delivery-dependencies.zh.md)，交付消费者与组合边界已接通；P5b.1 闭合。资源变体仍为 `legacy-full/v1`，自定义候选仍只接受 `--accept-only`，不制作或交付自定义裁剪包。下一步为 P5b.3a 资源机制预验。

## 合同与消费者

- 平台归属仍由 `build/recipe/platform-delivery.json` 拥有，档位供应仍来自原依赖锁。`scripts/generate-delivery-policy.mjs` 将两者生成到 `internal/delivery/policy.json`；普通 Go 构建直接 embed 该窄投影，不引入构建模块或 SDK 运行依赖。`check-packaging.mjs` 检查生成物漂移，生成器进入打包输入记录。调整来源后执行 `node scripts/generate-delivery-policy.mjs`，检查使用 `--check`。
- `internal/delivery` 只解释交付事实。它按既有序列化算法核对稳定组合 ID、规范化入口／平台、默认组合、固定基础和资源变体，推导 CLI 供应与 Go 辅助程序。模块版本、程序版本及提交不进入组合 ID，同组合版本更新继续可用；不新增运行时能力或授权事实。
- 新包使用 `build.packaging_contract=delivery/v1`，顶层 `composition`／`delivery` 与 Build 记录关联。依赖集合、辅助程序、Build 原始记录／生成源码／编译和包内摘要、元数据／来源以及实际文件相互核对；未知 schema／合同、漏项、额外程序和错摘要拒绝。默认包仍采用既有名称；服务接纳的自定义夹具目录含完整组合 ID，避免同版本组合碰撞。
- smoke 将原固定辅助程序和 CLI 探测改为所选投影，核对实际供应、原生目标、版本／帮助及提取后主程序的 `extensions check`。core 仅对所选平台保留宿主 CLI 缺失提示，standard 仅检查所选随包 CLI；Git／Node／DSH 的原固定职责保留。
- doctor 删除独立的档位依赖全集表，校验 manifest 投影、所选辅助程序的执行权限／摘要及声明 CLI 版本。不查找或执行未选平台 CLI；所选 core 宿主 CLI 缺失仍为按需提示，不因此要求安装所有平台工具或阻止服务启动。共享 Git 探测保留。
- 服务归档继续使用原 SHA-256、完整 inventory、权限／链接及私有目录保护，再核对新交付合同和实际程序。没有组合字段的历史包沿原 standard 全集检查；带组合的 `legacy-full/v1` Build 包仅接受默认全集。不能通过删掉部分新字段退回历史解释，未知描述版本拒绝。

## 安装、升级与恢复

- `service.json` 保存完整版本化 `composition`；程序归档登记和 v3 备份中的 registration／program references 携带同一身份。原 `installation.json` 的实例 ID／根路径合同不变，备份格式版本、整包只读对象、硬链接复用、原路径恢复和维护锁协议不变。
- 归档发布和最终版本选择均核对安装／当前组合；同组合的新版本允许，跨组合在停服或备份前拒绝。current 丢失不能清除已登记的组合边界。托管启动在创建 Home／打开业务状态前核对所选 manifest 与安装登记。
- 在线 `service upgrade` 仍只服务默认组合；自定义组合在联网前提示使用 `--archive FILE`。安装脚本的在线 `--upgrade` 过渡入口也在下载前拒绝自定义组合，离线入口继续交给 Go 验证完整合同。未增加 core 常驻安装、八组合在线渠道或跨组合迁移。
- 恢复预检查核对当前／安装身份与备份／程序记录。原程序目录丢失时允许使用可信安装登记恢复；解出程序后再核对其实际组合，旧 v1／v2 备份的每个 release 也在复制程序或替换 Home 前复核，不能借“缺组合即全集”带入自定义程序。未知版本／跨组合失败保留原业务数据。
- 历史安装／程序／备份记录缺组合字段时按默认全集解释；新自定义组合缺记录不会被猜成可用。保留旧备份独立于安装树的恢复能力，不要求旧程序仍在原目录。新旧消费者不承诺任意互通：裁剪组合须由支持新合同的安装入口接纳，旧客户端需要时先经过默认全集过渡版本。
- 同组合升级继续使用原配置／执行身份、授权、codec 和未结操作保护；本批不改变 Room、平台账号／授权 writer、通知交付、动作 unknown 或业务恢复 owner。

## 验证与证据

证据目录为 `.local/acceptance/teamx-delivery-p5b1b/`。测试使用本地归档、程序及安装记录夹具，不调用真实平台、模型或 OS 服务管理器。

| 项目 | 范围 |
| --- | --- |
| 服务归档八组合 | 实际制作、解包并核验八种 standard 夹具，登记组合；同组合版本更新可发布／切换，跨组合归档拒绝且安装目录 inventory 不变 |
| 错包反例 | 缺 CLI／辅助程序、额外 CLI／辅助程序、依赖缺项／额外项、组合／delivery／Build schema、错误 ID／default／合同、记录摘要及辅助程序计划均拒绝；旧全集漏 glab 检测保留 |
| doctor | 八组合 × core／standard；宿主和包内均放置未选 CLI 探测哨兵，确认未选程序不执行；所选程序 required 与供应一致；缺失或变化的辅助程序单独拒绝 |
| 恢复 | 默认旧备份及现有独立恢复回归；空集合／仅 Scion 的新组合保存身份并恢复原正文，覆盖升级后整个程序树丢失和悬空 current；旧全集备份夹带新自定义 release 在修改 Home 前拒绝 |
| 在线与安装脚本 | 自定义 `service upgrade` 无 HTTP client 仍提前拒绝；安装脚本自定义在线升级无下载／无部署，精确离线入口保留；原安装器回归保留 |
| 打包与实际默认归档 | 见同目录日志及 `frozen-package/summary.json`；候选接纳／错身份拒绝、默认 standard 开发归档、完整 smoke 与服务端真实归档核验分别记录 |

主要命令：

```sh
node --test scripts/package-*.test.mjs
node scripts/check-packaging.mjs
node scripts/generate-delivery-policy.mjs --check
go test ./internal/room -run 'Test(Bundle|Service|Managed|ServerLayout)' -count=1 -timeout=180s
go test -race ./internal/delivery ./internal/room -run 'Test(ServiceDelivery|BundleDoctor|ServiceProgram|ServiceConsistentBackup|ServiceRestore)' -count=1 -timeout=180s
go vet ./internal/delivery ./internal/room
(cd build && GOWORK=off go test ./... -count=1)
python3 build/package.py --offline --output <不存在的隔离输出目录>
TEAMX_DELIVERY_ARCHIVE=<本机standard归档> go test ./internal/room -run '^TestServiceDeliveryRealArchive$' -count=1 -v
```

首次默认归档在验证期间继续修改源码，被原候选源码身份校验拒绝，未计成功。随后将 tracked 工作树文件及明确列出的新增公开构建源冻结到独立本地 checkout，固定原 HEAD，记录脏源码和显式本地映射；共享原可校验依赖缓存，重新执行相同打包入口。冻结源码和验收日志保留在证据目录，后续结案文档不反写该构建快照，不将其冒充干净版本或正式发行。

本批不声明八组合实际裁剪归档／安装联合出口，也没有执行真实平台／模型、浏览器、签名、公证、正式发行、日常数据迁移、常驻安装或部署。P5b.2、3、4 仍待各自验收。


最终回归：打包测试 **125 项全部通过**，包含安装器原有用例及自定义组合在线拒绝／离线入口；服务／Bundle 消费者回归、定向 race、vet 和独立 build module 普通测试通过。默认 macOS ARM64 standard 开发归档通过原 **12 项完整 smoke**，覆盖受限 PATH、CLI 版本／帮助、首次启动／init、锁与令牌、HTTP／团队／Room、信号关闭与持久化、只读包及离线 ACP 进程清理。记录分别为 `packaging-tests.log`、`go-consumers.log`、`go-race.log`、`go-vet.log`、`build-tests.log` 和 `frozen-package/summary.json`。

实际归档 `teamx-dev-3311c124684d-dirty-darwin-arm64-standard.tar.gz`：

- archive SHA-256：`e8a3f187ddb89a955c8fc9baa0f27cd68fbee6eaf82a53aaca3b9359b3c314b8`
- manifest SHA-256：`a9486f26f1f6f0011d272bf9402261c17d24d08e5d9cd230c1196e6ee9394ffc`

上一阶段真实默认归档（archive SHA-256 `18d9dc718fdd06593120a77acc2bd6980687cde0c24330be31be34379fb1dbfc`）已由新增服务校验器独立解包／核验通过，见 `legacy-archive.log`，确认 `legacy-full/v1` Build 合同的窄兼容分支。源码冻结清单见 `source-snapshot.json`；首次源码变化拒绝见 `package-source-change.log`，冻结后重跑见 `package-frozen.log`。

新 `delivery/v1` 真实归档亦由同一服务校验器独立解包／核验通过，见 `new-archive.log`；摘要与上述默认完整 smoke 归档一致。最终局部验收收据为 `closure.json`，P5b.1a／1b 联合闭合 P5b.1。
