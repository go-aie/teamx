# M3a.1：查看与定位

日期：2026-12-11。范围依据：[合入方式与评审交互方案](../COLLABORATION-MERGE-MODES-AND-REVIEW-INTERACTION-PLAN.zh.md)第 10 节、11.2.1。

状态：M3a.1 已完成，组件／接口及真实 Room 浏览器查看旅程验证通过。M3a.2 的状态与处理人展示、M3b 的通知／授权，以及 M2 的自动完成均由各自阶段负责。

使用新构建时，从原会话进入关联协作，选择任务或历史执行，即可使用查看入口；“复制查看链接”保留原记录身份。

## 实现与共享合同

- 所选 `CodeReviewSource.ReviewURL(ReviewRef)` 是纯展示贡献。`Catalog.ReviewLink` 校验提供方、实例、scope、仓库和安全 http(s) URL；拒绝凭据、query／fragment 和跨实例链接。公共 `review_links` 只在已授权的 Room 人类 view 装配，不进入 Execution、原生门禁或持久回执。
- Scion 使用 `/src/<完整仓库名>/reviews/<正整数编号>`。已核对本地 Scion Web 的 `web/src/lib/routes.ts`：`/src/` 路由接受完整命名空间，避免从任务来源或代码仓库 URL 猜 Review 地址；没有使用 API land 地址。此项是所读前端路由合同证据，不代表远端部署采用同一 Web 构建。
- 当前任务详情增加“查看变更”“查看 Review 详情”“查看核验结果”和历史入口。`collaboration-viewer.mjs` 是独立只读展示模块，后续操作卡片可复用，不接入新的 interaction factory 或写动作。
- 内部链接合同为 `#collaboration/<installation>/<room_id>/<room_instance>/<assignment_id>/<kind>[/<object_id>]`，各段编码，固定原 origin 及具体 Space 路径（包括从默认根页面进入时），移除 URL 账号与 query。`kind` 为 `assignment / delivery / review / acceptance`；Review 对象引用原保存请求 ID，解析到该请求的准确快照，而不是只凭原生 Review 编号选择当前候选。
- 链接可复制、在新页面打开，并沿原登录恢复机制返回。查看对象绑定准确 delivery ID、Review 请求 ID 或 acceptance ID；刷新保留原查看对象。原对象缺失、旧 Room、无权限或其他安装实例明确提示，不替换成最新版本。历史 Review 的外部平台链接明确说明平台显示当前状态，内部保留原版本快照。
- 只读页展示作者版本、目标与目标输入、原核验对象、具名检查来源／执行者、失败和未验项；无网页来源仍有可点击的内部详情。成员已移除时保留说明和保存记录。原任务的正文、执行活动和写入口继续由原详情负责。
- 复用原右侧协作面板和浏览器导航 owner。对象查看可用键盘打开，返回恢复入口焦点；URL 随原导航位置更新，避免在 Back 时重新打开旧对象。
- 新模块已加入 `internal/web/resources.json`，使用 `build/cmd/teamx-build -write-default-web-embed` 生成资源嵌入文件。

## 验证与证据边界

组件／接口验证已通过：

1. 平台安全链接、Scion 网页路由、Room 原持久记录的读取与越权／旧实例拒绝；重复 view 后 execution、journal、config 和原平台读取日志逐字节不变。既有 `/v1/collaboration/view` 继续使用只读 POST 协议，GET 仍拒绝；未新增 GET 引发业务写入的入口。
2. `node --test internal/web/tests/*test.mjs`：1232 项通过，包括新增对象查看、历史、错误对象、安装隔离及登录返回链接。最终导航／查看／登录定向 47 项及全量 Web 复验通过。
3. `go test ./internal/web ./internal/app/platforms ./internal/app/builtinplatforms/scion ./internal/architecture -count=1` 通过。
4. build 子模块 `TestDefaultResourceInventoryMatchesLegacyAndCheckedInEmbed` 通过。
5. `TestCollaborationReviewDisplayReadOnlyAndAccess` 与显式启用的 `TestCollaborationReviewDisplayBrowser` 均通过。真实 manager／持久 view 与嵌入页面在 1440px、390px 下完成当前 Review、历史核验和原交付查看，覆盖具名失败检查、平台 URL、全新浏览器上下文的准确定位、具体 Space 路径、刷新、缺失对象、键盘 Enter／Escape 及返回入口焦点。捕获的协作请求仅为原 view，无授权／合入／派发等写请求。最终测试输出见 `.local/collaboration-merge-m3a1-browser-final.log`；截图见 `.local/acceptance/collaboration-merge-m3a1/review-view-{1440,390}.png`，已检查布局与溢出。

本阶段的核心 API 测试使用真实 Room manager、持久文件及原公开 view，原生对象与检查报告为合成记录；浏览器读取该真实应用接口，未拦截／替换 view 响应。无网页来源和安全拒绝另由真实模块的组件测试覆盖。没有调用真实模型，没有提交原生合入、批准或最终授权；这不是 M4、真实 Hub／模型或完整自动流程验收。

本机可复现：

```sh
node --test internal/web/tests/*test.mjs
go test ./internal/room -run '^TestCollaborationReviewDisplayReadOnlyAndAccess$' -count=1
TEAMX_COLLABORATION_REVIEW_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR="$PWD/.local/acceptance/collaboration-merge-m3a1" \
go test ./internal/room -run '^TestCollaborationReviewDisplayBrowser$' -count=1 -timeout=3m -v
```

本轮日志位于 `.local/collaboration-merge-m3a1-*.log`。开发中发现并修正了登录 VM 测试缺少新 parser 注入、资源清单顺序、隔离 code fixture 的交付范围和浏览器选错任务；说明保存在 `.local/collaboration-merge-m3a1-validation-adjustments.txt`。浏览器发现的历史位置／URL 更新顺序问题单独保留在 `.local/collaboration-merge-m3a1-browser-history-failure.log`，该问题修复后，最终 API／浏览器及全量 Web 复验通过。

工作区同时存在其他阶段的改动；这里只说明 M3a.1 的接点和验证，不把其他阶段的未提交修改算作本阶段交付。未提交或部署本轮修改；Mac 与 Linux 日常服务均未更新，现有服务是否存在新入口不能由本轮源码验证推断。
