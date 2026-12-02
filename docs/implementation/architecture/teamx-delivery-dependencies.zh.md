# P5b.1a 依赖供应推导与缓存

2026-12-02，基于 `3311c12` 加既有工作树完成。P5b.1a 已闭合，当时 P5b.1b 尚未实施（现已接通，见[消费者与升级记录](teamx-delivery-consumers.zh.md)）；当前仍只允许默认全集归档，自定义候选通过 `--accept-only` 检查。没有修改平台业务 owner、根运行依赖、依赖版本／下载来源、日常数据或部署。

## 实现与边界

- `build/recipe/platform-delivery.json` 保存三个平台的 CLI／Go 辅助程序归属，不复制版本或来源。Go 构建模块 embed 同一描述推导平台名称和辅助程序，删除原 `Programs` 的固定 switch；JS 打包侧读取该描述，并从原 `dependencies.lock.json` 档位清单投影实际供应集合。
- `deliveryPlan` 输出版本 1 的平台集合、档位、随包依赖、平台宿主依赖及辅助程序。core 保留所选平台 CLI 的宿主供应语义；standard 只随包供应所选 CLI；full 继续保留固定 Node／DSH／Git 和原发行阻断。Git 的宿主要求、共享 SRT 资源及其目标／档位规则仍由原合同负责，不混入平台宿主 CLI 列表，也不改变启动准入。
- 确切 Build 候选接纳时，JS 独立核对 Go 辅助程序计划与供应投影。`assemblePlatformDependencies`、manifest 依赖记录和构建侧 `checkManifestProfile`／`checkBinaries` 接收相同平台选择；`checkDependencySupply` 额外核对实际目录和程序，拒绝缺失或多带已知未选 CLI。manifest 保留原锁定依赖内容、目标 artifact 和实际 runtime 摘要，新增 `delivery` 投影，不能用自报清单替代预期校验。
- `bundle-files.json` 的 CLI 许可证及 Git 许可证／源码说明明确标记 dependency，随实际供应选择复制。上游 CLI 归档仍完整保留其文档和许可；公共安装文档、Go／Web 许可、团队样例继续共享。Scion 团队样例不是 Scion CLI 的供应附件，不随平台选择删除。预检查拒绝未知资源归属，并核对默认辅助程序声明。
- prepared-dependency 缓存使用版本 2 的实际随包集合、目标／libc、SRT 供应和相关锁／装配输入作为身份，不再仅用 profile 区分。未选 CLI 的独立锁／launcher 不进入相应输入；总依赖锁仍保守参与校验。实际供应相同的组合允许共享，宿主 CLI 和稍后编译的 Go 辅助程序不污染该缓存。原下载／npm 缓存、摘要、inventory、独立解包、原生核验及并发发布机制保持。
- CI 快照指纹复用同一依赖输入推导，包含实际供应与装配代码；release 的指纹合并 core／standard 两份计划，避免仅取第一份。现有 workflow 消费字段不变，没有新增八组合在线发行渠道。

包内 `build.packaging_contract` 与资源变体仍为 `legacy-full/v1`。`delivery` 目前是构建侧可核对投影；旧 manifest 的全集解释保持。smoke、doctor、服务归档、安装／升级／恢复的组合消费者和拒绝合同属于 P5b.1b，不能据此交付自定义归档或声明 P5b.1 完成。前端与 embed 物理资源裁剪仍未实施。

## 验证

证据位于 `.local/acceptance/teamx-delivery-p5b1a/`，源码包括既有工作树改动。归档完成后仅补结案文档；它是 macOS ARM64 开发快照，不能作为干净源码或正式发行证据。

```sh
node --test scripts/package-*.test.mjs
(cd build && GOWORK=off go test ./recipe -count=1)
(cd build && GOWORK=off go test -race ./... -count=1 -timeout=120s)
(cd build && GOWORK=off go vet ./...)
python3 build/package.py --offline --output .local/acceptance/teamx-delivery-p5b1a/package
```

最后一个输出目录须不存在。该命令复用 P5a.3 的确切候选／默认归档验收，不制作自定义归档。新供应矩阵与缓存反例在 `scripts/package-delivery.test.mjs`。

| 项目 | 结果与证据 |
| --- | --- |
| 八种集合 × 三档位 | 供应、平台宿主 CLI、辅助程序、静态许可证／文档投影通过；full 固定 Git 保留 |
| CLI 归档夹具 | 八种集合 × core／standard 使用实际装配函数组装受控 ELF／文档／许可归档；仅下载所选 artifact，目标检查、缺依赖、实际 runtime 摘要变化通过；这不是上游 CLI 真实调用 |
| 拒绝场景 | 清单漏项／额外项、错误投影／schema、辅助程序计划额外项、实际缺／多带 CLI、跨组合缓存串用和输入变化均覆盖；默认全集漏 CLI 反例继续通过 |
| 实际离线供应 | 直接调用 `preparePackageDependencies`：空选择 standard 只有 Node／DSH（74953 项）；全平台 core 仍只有 Node／DSH，宿主列表为 glab／lark-cli／scn（74953 项）；仅飞书 standard 增加 lark-cli（74958 项）。保留各自 inventory、锁定记录和缓存身份于 `dependency-preparation.json` 及同名日志／inventory 文件 |
| 实际缓存共享 | 空选择 standard 和全平台 core 的身份完全相同；后者实际提取、核验并复用前者缓存，日志有明确 reuse；仅飞书选择独立缓存 |
| 默认真实归档 | `build/package.py` 通过自动默认候选、Scion 候选接纳、错误目标／组合／档位／摘要／来源／元数据／生成入口／schema 拒绝、自定义归档拒绝和已有默认 binary 组包，见 `package/summary.json` |
| 完整 smoke | 默认 standard 归档通过原 12 项检查，涵盖实际归档内容／权限／链接、受限 PATH 的 CLI、启动／init／并发所有权／token、HTTP／团队／Room、信号关闭／持久化和只读包离线 ACP／进程清理 |
| 回归 | 打包相关 124 项全部通过，见 `packaging-tests.log`；独立 build module 普通测试、race 和 vet 通过，race 原输出见 `build-race.log` |

实际默认归档 `teamx-dev-3311c124684d-dirty-darwin-arm64-standard.tar.gz`：

- archive SHA-256：`18d9dc718fdd06593120a77acc2bd6980687cde0c24330be31be34379fb1dbfc`
- manifest SHA-256：`4897c7734faecc8b76cd2818e29c77ff689a33171eeec7bf8599e77850b1a598`

开发验证先修正了两个新 CLI 夹具的锁文件父目录／输入缺失，随后实际组装矩阵暴露清单生成将飞书源码契约误当 JSON 锁的问题；已限定 JSON artifact 读取为 glab／scn。最终 124 项回归及实际默认归档均在修正后通过，不把首次失败计作成功。

本批没有执行其他目标的原生构建、真实平台／模型、浏览器、Developer ID 签名、公证、安装升级或部署。八种集合的真实资源／归档／安装联合出口继续由 P5b 后续切片负责。
