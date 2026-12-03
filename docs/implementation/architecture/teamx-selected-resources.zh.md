# 所选平台资源生成与八组合排除

对应[选择性构建方案](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md)的 **P5b.3b，已完成**。与[3a 机制预验](teamx-build-resources.zh.md)共同闭合 P5b.3；八组合归档、安装和旧数据联合出口仍由 P5b.4 验收。

## 实现与使用

基于 `a88203da971f61ec6b9f752a15a3511bbb192c67` 加既有工作树，扩展原独立 Build module 与固定 Gordis SDK；不增加运行时文件系统过滤、动态加载器或资源 owner。

配方增加可选 `resource_variant`。省略时保持 `legacy-full/v1` 及原普通 Build，旧配方不会悄悄更换组合身份；显式 `selected/v1` 自动使用同一隔离源码机制，并从同一个 `composition.platforms` 推导资源。示例：

```json
{
  "schema_version": 1,
  "teamx_version": "v0.0.0",
  "platforms": ["gitlab", "lark"],
  "profile": "standard",
  "resource_variant": "selected/v1"
}
```

从 `build/` 运行原 `teamx-build -recipe FILE -source .. -output-dir DIR` 即可，不必另传 `-isolate-resources`。`v0.0.0` 仅为显式本地源码映射的开发 requirement；发布来源仍按原固定解析及元数据规则处理。本批没有新增当前 HEAD 的无映射发布验收。

- `internal/web/resources.json` schema 2 保留 129 个完整资源的显式清单，并声明 GitLab 10 项、飞书 8 项、Scion 11 项专属归属。其余 100 项属于共享页面、导航、聊天／Inbox、Markdown、交互协调、设置及 vendor 依赖。
- `platform-contributions.mjs.tmpl` 是原静态装配入口的源码模板。只生成所选平台的 import、卡片／消息／设置构造；未选平台保留共享协调所需的无状态空接口，不创建专属 DOM、读请求或通知实例。默认生成文件随源码保存，生成器先校对默认文件准确一致才允许派生。
- 平台专属 HTML 仍在各自的 `*-settings-dom.mjs` 中，随模块整体选入／排除；不重写业务 HTML。共享 `index.html` 的挂载槽、连接类型选项、Workspace 与历史解释用的品牌／协议文字继续保留，既有能力投影决定可用项，不做品牌全文删除。
- CSS 只移除准确的未选平台 `@import`，保持共享规则及原顺序；embed 声明从最终所选清单生成。唯一业务 Go 文件变换仍是 `internal/web/embed.go`。共享成员视图的飞书图片权限解释改经原 `larkUI` 接口取得，避免其直接 import 将专属辅助模块拉回全集。
- `gitlab-project-*` 选择器同时被 GitLab 项目与 Scion 仓库选择消费，`gitlab-events-actions/records` 同时被三平台通知表单消费；这些历史名称对应真实共享样式，继续留在 member-details／settings／notifications，不按名称误裁剪或强行重命名。
- 生成前验证路径、归属、缺文件、未知默认 Go／JS 内容和传递 JS／CSS／HTML 引用；原源码／模板／规则及派生目录的漂移、额外文件、symlink、输出碰撞继续拒绝。资源生成不复制测试、Git、凭据或日常数据，也不修改上游工作树／模块缓存源码。
- `recipe.json.resources` 使用 `teamx.resources/v2`，关联清单、模板、平台集合、原／派生输入和排序变换。SDK 如实记录派生目录的显式本地映射，原 `source` 仍指上游；原 SDK／recipe／manifest-link 摘要链继续使用。

更新资源清单或装配模板后，从 `build/` 执行 `go run ./cmd/teamx-build -source .. -write-default-web-embed`，同时生成默认 embed 与默认静态装配文件。默认普通源码构建仍嵌入全集，使用同一份已保存生成物。

## 打包接点

原 `scripts/package.mjs` 已接纳 `selected/v1` 与 v2 派生记录；3a 的 legacy v1 隔离预验仍拒绝作为新资源交付。接纳、组包及 smoke 后都通过原构建器重算源与派生证明，不把派生文件同名内容直接当作日常源码。

`manifest.source.build_inputs[].sha256` 保留原输入摘要，实际编译字节变化时另存 `derived_sha256`；SDK 记录继续盘点准确的最终编译字节。`compilePrograms`、两次输入复查及 `checkPackagedBuild` 核对这两份来源；辅助程序仍从原源码编译，复用所选程序计划。包内原 Build 记录和生成入口保持原字节，不反写 SDK 记录。

组合 ID 原本已包含资源变体，现在同时识别 `legacy-full/v1` 与 `selected/v1`，未知值拒绝。相同平台集合切换资源变体也是不同组合，沿原跨组合拒绝处理；默认全集保持原归档命名。安装、在线渠道和升级协议没有扩展，自定义组合仍只开放 `--accept-only`，其真实归档／安装出口留给 P5b.4。

## 实际验收

```sh
python3 build/resource_matrix.py --output .local/acceptance/teamx-resource-matrix
```

本轮为 macOS ARM64／Go 1.27.1。`.local/acceptance/teamx-p5b3b-resources-final/summary.json` 保存八集合、飞书＋外部工具和空平台＋外部工具共 10 格结果；每格经同一 SDK 构建、公开依赖门槛、独立 Verify、隔离启动、成员 Skill／主题读取及原打包 `--accept-only`。后续仅同步旧 3a 夹具的源码覆盖清单及生成命令帮助／写入顺序，生成规则和产品资源没有再变；最终普通构建测试、实际输入盘点和默认归档另按最后工作树复验。

| 平台集合 | 实际 Web embed 项数 | 结果 |
| --- | ---: | --- |
| GitLab＋飞书＋Scion | 129 | 通过，资源变换为空 |
| GitLab＋飞书 | 118 | 通过 |
| GitLab＋Scion | 121 | 通过 |
| 飞书＋Scion | 119 | 通过 |
| 仅 GitLab | 110 | 通过 |
| 仅飞书 | 108 | 通过 |
| 仅 Scion | 111 | 通过 |
| 无平台 | 100 | 通过 |
| 飞书＋外部工具／无平台＋外部工具 | 108／100 | 两格通过，外部 Skill 和主题实际可读 |

每格检查实际 SDK Go／embed 集合与逐资源摘要、二进制内专属资源完整字节、所选平台指引及外部 Skill 正文的包含／排除。由真实候选服务读取嵌入资源，所选字节与 SDK 摘要一致，未选路径为 404；再用这些实际 HTTP 字节运行桌面／手机 Chromium，加载完整模块／CSS 图，检查专属 DOM、平台选项及未选请求。共 20 个页面样本通过，代表截图已检查。

普通默认与所选默认两份实际 SDK TeamX 编译输入均为 832 项且逐文件摘要相同；所选默认隔离视图另含规则／锁，共 835 项。空平台视图从 685 项原输入派生为 656 项，29 个专属资源排除并修改装配、CSS、embed 三个文件。追加一次空平台实际构建，除输出路径外生成器、规则、原／派生输入与变换完全一致。矩阵前后 Git status／tracked diff 不变，根模块及 build module 的 `go mod verify` 通过。

`.local/acceptance/teamx-p5b3b-input-bundle-report.json` 另外记录最终 GitLab＋飞书候选的真实辅助程序编译、原包内记录保存及 `checkPackagedBuild`：只编译 GitLab helper，准确盘点三个派生文件的双摘要并通过两份来源校验。该受控输入束不是发行归档。

默认全集 `selected/v1` 的 macOS ARM64 standard 开发归档另经原流水线及完整 smoke 通过，见 `.local/acceptance/teamx-p5b3b-package/` 和 `.local/p5b3b-package.log`。其实际 binary、原 SDK 记录、manifest 与归档摘要相互关联；归档 SHA-256 为 `27f1f1262595d6f34cde7e21f2da5ed8e0847fcc695b68935e2f5f2ff690827e`。没有签名、安装或推广到发布渠道。

定向回归：独立构建 module 普通／race／vet、根 Web／delivery／架构检查、完整 1076 项 Web 和 54 项打包消费者测试通过。旧 3a 默认／受控差异验收器同步覆盖新默认文件，并另行复验。最初两次矩阵分别因 HTTP 夹具漏认证、浏览器夹具直接点击隐藏的设置菜单项失败；修正夹具后全矩阵通过，初次报告保留。

P5b.3 已闭合。本批没有进行八组合实际归档、core／standard 原范围安装、升级／备份／缺 codec 或未结动作的联合验收，不声明 P5b 完成或裁剪包可发行；没有部署、迁移日常数据或调用真实模型／平台业务。
