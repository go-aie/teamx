# 隔离资源构建机制与预验

对应[选择性构建方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)的 **P5b.3a，已完成**。本页保留 3a 当时的实施与证据；后续前端切片及 **P5b.3b 已完成**，完整资源生成、八组合排除与当前打包接纳见[所选资源记录](teamx-selected-resources.zh.md)，P5b.3 已闭合。

## 实现范围

基于 TeamX `71776d46cd5bb5b108cff47679befb105a5f65a7` 加既有工作树，复用独立构建 module 和固定 Gordis Build，不改 SDK 或根 module 依赖。

- `teamx-build -isolate-resources` 与普通构建共用入口生成、SDK 解析／编译／记录、原链接元数据及 `extensions check`。不复制编译引擎，不改变运行时 Web FS、业务状态或部署能力。
- 构建侧先按实际所选公开入口执行原生 `go list -mod=readonly -deps -json`，仅导出 TeamX 编译所需 Go／embed 输入、module 文件、依赖锁及资源规则。没有整棵 checkout、Git 目录、测试、凭据或运行数据的复制；第三方模块继续由原 Go／SDK 解析。
- `internal/web/resources.json` 保存当前 118 个资源的显式完整清单；`embed.go` 由同一生成器生成并随源码保存。默认资源集合与原通配符集合一致，普通源码构建继续可用。资源新增时更新清单并用[构建命令](../../../build/README.zh.md#p5b3a隔离资源机制预验)重新生成，不另手改 embed。
- 当前唯一 Go 变换是生成 Web embed 声明；输入只接受同一清单的准确默认生成文件或已知旧通配符声明，遇到额外 Go 语句明确拒绝。路径、通配符、重复／未排序资源、缺文件、非普通文件及 symlink 均检查。未归属 Web 资源不导出，其他输入保留原字节；未引入全文品牌删除或任意改写规则。
- 原始 `source` 身份／版本仍指上游；SDK 的 TeamX 显式 replacement 如实指向派生目录，`localDevelopment` 保持 true。`recipe.json.resources` 保存生成器版本、规则摘要、原输入、派生输入及有序变换清单，经原 `manifest-link` 摘要关联。SDK 原记录另外盘点实际 Go／embed 输入，不把派生源码冒充未改动的已发布模块。
- 交付前与 `-verify-binary` 均重算原输入／规则并核对派生目录完整文件集合及摘要；多出文件同样拒绝。新目录独占创建，失败清理本次创建的视图，已有输出不覆盖。源码／模块缓存只读，视图保留供核验，使用者在核验后可清理。
- 隔离候选目前明确拒绝进入 `scripts/package.mjs` 的接纳路径。默认发行仍沿普通 Build；派生输入的实际打包盘点接纳由 P5b.3b 扩展同一机制。当前 `legacy-full/v1` 组合合同和安装／升级边界没有提前改变。

本批只生成 embed 声明，没有迁移 connections／notifications、修改平台 JS／CSS／HTML、建立新前端 registry 或处理完整平台资源归属；外部工具 Skill 和发布模块的隔离资源路径没有新增验收声明。

## 实际候选证据

```sh
python3 build/resources.py --output .local/acceptance/teamx-resource-check
```

本轮宿主为 macOS ARM64、Go 1.27.1，结果保存于 `.local/acceptance/teamx-p5b3a-20261202/summary.json` 和相邻 SDK 记录／命令报告。夹具从上述 HEAD 导出，只叠加本批两个 Web 生成文件，并在独立 Git 仓库提交；受控差异另恢复已知旧 embed 声明并增加一个无引用 `.mjs` 资源。原 HEAD、叠加摘要和各自夹具 commit 均单独记录，不将夹具 commit 当作原 TeamX commit 或正式发布源码。

| 样本 | 实际结果 |
| --- | --- |
| 默认全集，core 开发候选 | 普通／隔离构建和独立核验通过；SDK 实际 TeamX 输入均为 821 个且逐文件摘要完全一致，隔离导出另含锁／规则文件，共 823 个，变换清单为空 |
| 旧通配符的受控差异 | 普通输入 822 个且二进制含唯一资源标记；隔离输入 821 个，实际二进制不含标记。仅移除夹具资源并生成 embed 声明，其他编译输入摘要不变 |
| 同一生成机制重复构建 | 两个样本各追加一次隔离构建，除独立输出目录路径外，原输入、派生输入、生成器、规则及变换记录一致 |
| 身份与候选检查 | 两个样本的普通／隔离构建均经过同一 SDK，三平台静态扩展检查通过，空 HOME 无文件；元数据、binary、SDK／recipe／link 摘要及真实 replacement 核对通过 |
| 派生漂移与覆盖 | 修改派生 SVG 或增加 Go 文件均拒绝；重用已有输出拒绝且原 binary 摘要不变 |
| 源码与缓存 | 各夹具构建前后 Git status 均为空；日常工作树 status／tracked diff 前后一致；原模块及 builder module 的 `go mod verify` 通过，没有写入模块缓存源码 |

六次实际构建均成功。每份 binary 均为 37,517,650 字节，预验只证明资源字节与记录变化，不宣称缩包或提速。成功后已删除可恢复夹具源码、隔离视图和大二进制，保留完整 Build 记录、生成入口、摘要与命令输出。

最后另在当前 dirty checkout 上通过最终构建器实际构建并核验无平台候选，记录位于 `.local/acceptance/teamx-p5b3a-current-20261202/summary.json`。原身份明确保持 dirty，673 个编译／规则输入进入隔离视图、变换为空；没有复制无关工作树文件。这补充实际开发源码映射证据，不代替上表的受控差异与默认对照。

## 定向回归与交接

独立构建 module 普通测试、race、vet 和模块校验通过；边界测试覆盖默认生成物／原全集一致、确定性、未知 Go 改写、路径／symlink、规则及原输入漂移、额外原 Go 输入、派生漂移与输出碰撞。Web 的实际 embed 服务、传递资源引用及原架构边界检查通过；打包侧新增隔离预验拒绝反例，并复验原 Build 关联及交付投影，相关 6 项测试通过。

本批没有制作归档、安装、签名、部署、迁移日常数据或调用真实模型／平台；没有执行完整 Room／全仓、浏览器或八组合完整资源验收。P5b.2a–2c 完成前继续保留平台前端全集，P5b.3b 再扩展现有清单、固定变换及打包输入核对，不另造构建器。
