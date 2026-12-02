# P5a.3 原流水线接纳 Build 产物

2026-12-02，基于 `47e1104` 加既有工作树及 P5a.1b／P5a.2 构建模块完成。P5a 配方、入口矩阵与原流水线接纳三批闭合；资源裁剪及安装升级留给 P5b。没有修改根运行依赖、相邻 SDK、平台业务实现或日常数据。

## 实现

- `teamx-build -verify-binary FILE -build-record DIR` 复用同一配方规范化、来源与元数据规则，核对原 SDK 请求、目标／工具链、生成入口及 Go／embed 输入、配方／记录／binary 摘要；从已核验的平台集合推导 Go 辅助程序计划。显式本地源映射要求原来源仍可复核，不接受来源替换。
- `scripts/package.mjs` 的默认路径通过独立构建模块生成候选，再接纳确切 binary；`--binary`／`--build-record` 可以接纳已有候选。没有对 `cmd/teamx` 的重复编译或固定入口依赖扫描；辅助程序按已核验计划编译，并保存实际输入、命令和编译摘要。
- 打包器先检查实际 binary 目标，再以空 HOME 核对 CLI 版本及真实扩展声明；初次接纳、组包前和完整 smoke 后均复核来源／输入，保留原原生目标、固定 Go、离线、准确标签／干净源码和正式签名门槛。
- 原 SDK `record.json`、`recipe.json`、`manifest-link.json` 和生成 project 按原字节进入 `share/teamx/build/`。manifest 新增版本 1 的 `composition`／`build`，关联生成入口、来源、原始 Build 摘要及实际辅助程序。`binary_sha256`／`programs[].compiled_sha256` 保留编译字节身份，`programs[].packaged_sha256` 表示签名后的包内字节；外部报告关联 manifest、Build 记录及最终归档摘要。不会用签名后的内容反写 Build 记录。
- 原完整 smoke、快速检查、CI 快照检查和正式候选检查消费同一包内关联。旧 manifest 保持原全集解释；未知描述版本、记录或包内字节变化拒绝。当前仅制作默认全集归档，原 `bundle-files.json` 全集声明、辅助程序、依赖／资源供应和安装合同保留。自定义候选只允许 `--accept-only`，继续使用原稳定组合身份，不进入安装或升级。
- 打包预检查对齐已迁出的版本常量 owner：飞书 `larkauth/contract.go`、Scion `scionauth/contract.go`，继续核对原锁定版本，没有放宽检测。

操作与字段说明见 [build README](../../../build/README.zh.md) 和[打包指南](../../../packaging/README.zh.md)。

## 实际验收

```sh
python3 build/package.py --offline --output .local/acceptance/teamx-build-packaging-p5a3-final
```

macOS ARM64、Go 1.27.1。`summary.json`、每项命令原始输出、默认／自定义 Build 原记录及归档保存在上述目录。源码包括既有工作树改动，明确为开发快照；结案文档、构建 CLI 用法文字、发行测试复制夹具及本地验收输入清单随后更新，不将该包称为正式发行或干净源码构建。

| 项目 | 结果 |
| --- | --- |
| 自动默认构建 | 同一 Gordis Build／接纳路径通过，817 项实际 TeamX Go／embed／module 输入；选入 GitLab／Scion 两个 Go 辅助程序 |
| 自定义 Scion | 实际构建并接纳，辅助程序计划仅 Scion；资源仍为 `legacy-full/v1`；制作自定义归档明确拒绝 |
| 反例 | 错实际二进制架构、错组合、错档位、binary／record 摘要变化、来源或元数据替换、生成 main 改动、未知 schema 均拒绝 |
| 已有默认候选组包 | 直接接纳外部交付 binary／SDK 记录，主程序无重复编译；两个辅助程序实际编译，生成源码及原记录进入归档 |
| 完整 smoke | 原 12 项检查通过：归档／权限／内部链接、受限 PATH 的 CLI、版本／帮助、首次启动／init／并发所有权／token、HTTP／团队／Room、信号关闭／持久化、只读包与离线 ACP／进程清理 |
| 身份关联 | CLI、配方、Build、manifest 元数据一致；归档内 binary 与原编译摘要一致，原 SDK 记录未被改写；最终归档及 manifest SHA-256 核对通过 |

该开发归档为 `teamx-dev-47e1104d96e7-dirty-darwin-arm64-standard.tar.gz`：

- archive SHA-256：`a16a0905fee5974813d2666164b62a8c30a754d14912e645d295557651932dff`
- manifest SHA-256：`49c25736d51f965522b424443f0cc4a912fc385b2fbc0753619a37ce1cd3e9ec`
- 编译／包内 TeamX SHA-256：`79511737a9719f4040e1f42554e070e8e6cee504e3fe7c77ac3208c7f96baee7`
- SDK record SHA-256：`9f211c7b29aeb5ab32843ff9e01cf61bc3d0c6833310c38c0bd1edc888a6a1aa`

## 回归与限制

独立 build module 普通／race 测试、vet、模块校验通过；Go 辅助程序测试通过。Go 合同测试覆盖源码状态变化、忽略文件中的实际输入变化、SDK 请求／目标／schema、生成文件／记录／配方／binary 损坏和选择差异；包侧测试模拟签名修改字节，验证原编译摘要保持、签名后摘要单独记录，并覆盖身份、schema、缺辅助程序及证据损坏。

打包相关 121 项测试首轮 119 通过，两项发行 CLI 夹具未复制新增 `package-build.mjs`；已补齐复制清单，发行相关 46 项定向复验全部通过，见同目录 `release-tests.log`。本地验收输入清单也纳入新增包内关联校验模块，相关 6 项测试通过，见 `build-link-tests.log`。首轮默认归档曾在开发中继续修改打包代码，来源复核正确拒绝；冻结源码后以上完整验收通过，不将首轮失败计作成功。首个 Go 接纳 fixture 还修正了 macOS `/var` 与 `/private/var` 路径别名，仅影响测试。

签名前后身份合同经过模拟字节变化测试；本轮没有执行真实 Developer ID 签名、公证、正式发行、其他三个目标原生构建、真实模型／平台、浏览器、安装或部署。P5a.2 的八平台集合及无本地映射发布模块证据沿用其[独立记录](teamx-build-matrix.zh.md)，当前 HEAD 尚未发布，不扩大该结论。裁剪归档、前端／资源字节排除、跨组合安装升级及 P5b 均未实施。
