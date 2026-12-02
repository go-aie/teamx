# TeamX 最小配方与构建元数据

本记录对应[选择性构建方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)的 **P5a.1b，已完成**。结合[SDK 切片](gordis-build-linker-sdk.zh.md)，P5a.1 合同闭合；八组合／外部扩展、打包接纳及资源裁剪仍分别属于 P5a.2、P5a.3 与 P5b。

## 实现与保留边界

基于 TeamX `47e1104d96e74c48ccc85765782e5f6b29d7b9f0` 加原有工作树，新增独立 [`build/`](../../../build/README.zh.md) module。固定消费已可下载的 Gordis Build `v0.0.0-20261202100700-2752aefedf05`，没有修改根 module、SDK 仓库、日常配置或运行数据。

- 配方只包含本次消费者需要的版本、三个内置平台选择、包档位及渠道／发行版本。省略平台为默认全集，空数组为无平台；排序规范化，重复／未知／null 和移动版本查询明确拒绝。开发版本按原规则由实际 TeamX HEAD／dirty 生成；发行取值沿原干净源码、准确版本标签等于 HEAD 的门槛，不能手填 commit 或 dirty。
- 稳定组合摘要覆盖规范化入口、固定文件／DSH 基础与资源变体；版本、工具链、路径和包档位不改变组合身份。默认名称保留，自定义名称包含完整组合摘要，SDK 复用原输出排他创建，不新增锁协议。
- 生成入口仅使用公开 Compose／boot；普通 `extensions check` 额外核对原 `--version` 实际输出及组合，SDK 通过该只读命令验证候选。链接继续使用原三个 distribution 变量；多用户部署的版本准入 owner 未变。
- SDK 完整 `record.json`、`recipe.json` 与版本 1 的 `manifest-link.json` 关联原输入、元数据、生成源码、模块图及编译产物摘要。字段与组合算法见构建模块说明；原发行 manifest／包消费者未接通，不能将关联文件当作可安装发行包。
- TeamX 源码由必填 `-source` 明确映射，记录本地路径与实际来源，并在交付前重查；拒绝 TeamX `go.mod` 内的隐含依赖 replace，构建器拒绝 SDK 非固定版本／SDK replace。发行取值夹具使用干净标签源，仍明确 `localDevelopment: true`，并不宣称已从公开 TeamX 固定版本解析。脱离相邻 checkout 的完整 TeamX 发行解析是 P5a.2 的出口。
- 当前资源标记为 `legacy-full/v1`，不声明专属字节排除。profile 的 host／bundled 只是供应意图；实际程序、缓存、许可证及安装消费留给后续阶段，不改变原档位或部署权限。

## 验证结果

宿主为 macOS ARM64，Go 1.27.1。独立构建模块普通测试、race、vet、`go mod verify` 通过。组件验证包含规范化／组合升级边界、默认与自定义命名、冲突拒绝、解析版本冲突、准确 tag／branch 区别、dirty／tag-HEAD 拒绝、原链接值、记录摘要、交付前来源／目标复核及隐含 replace 拒绝。

真实候选复验入口：

```sh
python3 build/acceptance.py --output .local/acceptance/teamx-p5a1b-check
```

本轮最终证据保存在 `.local/acceptance/teamx-p5a1b-20261202-final/summary.json` 及相邻 Build 记录：

| 候选 | 实际结果 |
| --- | --- |
| 开发，无平台 | `dev-47e1104d96e7-dirty`，commit 为 TeamX 原 HEAD，dirty 为 true；实际 `--version` 与配方、链接 argv 和 Build 记录一致 |
| 发行取值，无平台 | 从 HEAD 导出的隔离 Git 夹具，干净准确 `v0.0.0` 标签；实际版本为 `v0.0.0`，commit 为夹具自己的 HEAD，dirty 为 false；未冒用原 HEAD 或生成 main 的 VCS 信息 |
| 静态与依赖 | 两候选 `extensions check` 均为空平台／工具／通知，空 HOME 无文件；实际产品依赖不含 Gordis Build、TeamX build module 或平台 builtin 工厂 |
| 记录／交付 | 实际 binary、SDK 记录、配方、生成文件及原本地 Go／embed 输入摘要逐项一致；重用相同输出拒绝且原字节不变；dirty 发行在发布输出前拒绝 |

另通过原 Room 的 `TestMultiUserDevelopmentBuildAdmission`、`TestAgentExecutionSelectionRejectsBeforeCredentialsAndListener` 和 `TestDistributionVersionWithoutConfiguration`，以及 `internal/architecture`、`boot`、`extension` 的普通包测试。原版本门槛分别接受 dev／dev-*、拒绝发行版本；这与两候选实际输出结合验证取值语义，不表示在 macOS 完成 Linux 多用户／SRT 真实运行验收。

首轮实际候选已构建成功，但验收器用文本包含关系检查平台依赖时将 `XTestImports` 误判为生产依赖。失败保留在 `.local/acceptance/teamx-p5a1b-20261202/`；已改为审计实际 `ImportPath`，最终重跑两候选全部通过。另一次误发起的根目录宽筛选已主动中断，不计作全仓通过；本轮不宣称完整仓库测试、八组合、外部扩展、真实平台／模型、浏览器、归档／签名／安装或部署验收。

成功验收后已删除可恢复的源码导出和大二进制；报告、Build 记录、生成源码及命令日志保留。没有修改日常服务、执行远端业务写入或发布发行包。下一步为 **P5a.2**。
