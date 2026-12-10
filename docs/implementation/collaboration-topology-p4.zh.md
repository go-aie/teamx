# 协作任务拓扑 P4

状态：已实施；本地验证结果见下。日期：2026-12-10。对应[主方案](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)第 8 节与 P4；依赖已落地的 P1／P3。真实模型与真实 Scion 组合验收仍归 P5。

## 实现

- 在现有任务／成员页签旁加入“拓扑”，继续消费原 `view.tasks` 与 `progress.tasks`。阶段、原因和当前执行都来自原投影，不在 Web 推算完成、原生 ready 或派发资格。
- `collaboration-graph.mjs` 提供无 DOM 的关系归一和布局：完整 TaskRef 去重，`blocked_by` 与反向 `blocks` 合为“前置 → 后继”；parent 与 Epic 保留为归属／范围信息，不画成依赖或可执行节点。详情使用同一依赖归一结果，因此仅有反向关系时仍可访问准确前置。
- 对强连通分量分层，保留所有环边、自依赖和下游节点；环给出诊断及列表访问，不删除关系伪装 DAG。未知编号、范围外完整引用及范围容器关系保留文字说明，不猜仓库、不扩大查询。重复身份明确提示合并。
- `collaboration-topology.mjs` 使用可聚焦 HTML 按钮与装饰 SVG 连线；节点依次展示两行标题、同源阶段和两行必要说明，预留各行空间并统一采用紧凑高度。完整标题可悬停查看或打开详情；完整前置关系保留在连线、无障碍描述及详情中，外部依赖和环仍有文字提示。
- 支持缩小／放大、适配、重置、滚动、鼠标拖动、触屏单指平移和双指缩放，Ctrl＋滚轮处理显式缩放。普通滚轮保持滚动。控件在画布之外，缩放范围 50%–200%；大图适配到下限后继续滚动查看，保留任务可点击尺寸。
- ResizeObserver 与字体加载事件触发节点测量／重排。同层按固定次数的双向重心扫描减少交叉，以交叉数、连线跨度选择布局；任务完整身份与编号自然顺序提供稳定兜底。布局不依赖状态、运行阶段或来源返回顺序。无新运行时依赖、轮询器或持久状态。256 项以内完整绘制；超出展示上限明确返回列表，不静默裁掉任务。
- 筛选淡化无关节点，保留所有依赖上下文。详情、活动、Escape、关闭重入沿现有导航与草稿 owner；画布缩放、位置、选中任务按 Room 隔离，返回恢复节点焦点。沿用公共来源更新时间、连接和陈旧提示。
- 两个新增 Web 模块声明在 `internal/web/resources.json` 的 shared core 集合；通过原 `teamx-build -write-default-web-embed` 生成 `embed.go`。

## 验证与证据边界

本轮前端 **284 项通过**（其中纯图测试 7 项），P4 Chromium 专项的 `-race` 检查通过；原单任务浏览器、P3 侧栏浏览器与 UI 投影检查通过。core／Scion 资源候选、默认清单／所选闭包及 packaging inventory 检查通过。

扩展执行整个 `TestCollaborationUI` 集合时，原多任务浏览器曾在最终完成阶段因 `input_page_pending` 超时，随后当前实现单独复跑通过。用修改前的 `collaboration.mjs` 做只读资源替换对照也通过（浏览器日志确认实际加载了原文件），未取得稳定复现；该完成／输入结清路径的波动保留为组合验收观察项，本次不改其业务 owner，也不将整组首轮执行记为全绿。

- 无 DOM 图测试：完整身份／重复身份／parent／Epic、正反向去重、外部与未知引用、环／自依赖及下游、八任务串并行与第二次执行的同源进展；256 项链、宽图和断开分量的确定性、有限坐标与非重叠布局；257 项回退。
- 前端回归覆盖原侧栏、导航、更新连接、私信入口及状态展示；具体运行命令如下。
- `TestCollaborationUITopologyBrowser` 使用原 Room／HTTP／派发／执行 owner 与受控任务源、受控模型。先验证原三任务图和列表阶段一致，再验证 400px／展开／390px、键盘详情与焦点、任务草稿／活动返回、缩放位置和筛选上下文。额外八任务异常图与 256 项容量图通过只读 HTTP 投影夹具提供，证明浏览器呈现与交互，不声称这些样本已实际派发或完成。
- core／Scion 资源候选经 `TestSelectedResourceHTTP` 实际编译，并沿原 Web handler 检查 embed／HTTP／传递资源引用；默认 inventory 和所选资源闭包同时检查。
- 截图使用 `TEAMX_COLLABORATION_SCREENSHOTS_DIR` 保存于本机独立临时目录，人工检查 400px、展开、手机、异常图及容量图。不将截图中的受控后端解释为真实 Scion 或真实 Lead 证据。

```sh
node --test internal/web/tests/collaboration_graph_test.mjs \
  internal/web/tests/web_collaboration_presentation_test.mjs \
  internal/web/tests/web_app_test.mjs internal/web/tests/web_auxiliary_test.mjs \
  internal/web/tests/web_navigation_test.mjs internal/web/tests/web_update_connection_test.mjs \
  internal/web/tests/web_conversation_tools_test.mjs

NODE_PATH="$PWD/packaging/verifier/node_modules" \
TEAMX_COLLABORATION_UI_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR=/absolute/new-private-output \
go test -race ./internal/room -run '^TestCollaborationUI' -count=1 -timeout=6m

(cd build && go test ./recipe -run 'TestDefaultResource|TestSelectedResource' -count=1)
node scripts/check-packaging.mjs
```

本次不部署或重启 Mac／Linux 日常服务，不操作现场房间、远端任务或已有分支。P5 的真实模型／隔离真实平台组合、主方案其余组合矩阵仍待独立验收。

## 状态与刷新完善（2026-12-10）

- 列表与依赖图共用状态图标和文字，颜色作为辅助：中性等待、蓝色执行、绿色完成、琥珀色待处理与红色异常。移除左侧色条，选中框独立于状态色；列表宽屏标题在左、状态在右，窄屏依次显示标题、状态和必要说明，执行元信息在详情中查看。
- 只有实际运行的准备／执行／返工／补充核验回合，以及正在完成／停止的处理阶段显示旋转标记。排队、空闲、暂停、等待答复及陈旧事实不显示运行动画；尊重系统减少动态效果设置。
- 任务工具栏增加“刷新任务状态”。原自动维护周期与 SSE 更新保留；手动通过 `/v1/collaboration/refresh` 立即读来源，复用维护缓存并合并正在进行的来源读取；无在途来源读取时等待原派发迭代结束再读，不执行派发或控制命令。失败保留原事实并显示来源陈旧，普通 `/view` 仍不查询远端来源。
- 手动刷新防止重复点击，并隔离旧视图回执；保留筛选、画布缩放与位置。拖动或双指缩放中延后应用新来源投影，手势结束后更新，避免重建画布中断手势。
- 验证覆盖来源刷新、权限、缓存与失败、在途读取合并及取消；图布局覆盖交叉分支、来源返回顺序变化、运行状态变化和编号自然排序。浏览器检查增加刷新按钮去重、状态样式、实际动画、减少动态效果及手势中的来源更新。原 P4 的模型／平台证据边界保持不变。

本次前端回归 288 项通过；`TestCollaborationRefreshSource`、原 UI 投影／进展／派发集合的 race 检查通过。扩展后的 `TestCollaborationUITopologyBrowser` 最终连续两次通过，覆盖刷新失败恢复与拖动中的来源刷新。浏览器检查过程中发现并修复了更新及尺寸测量重绘中断触屏手势的问题；样式断言改为在当前连接的 DOM 上等待，避免读取重绘前已脱离的节点。架构检查、默认／所选资源检查、packaging inventory 与 diff whitespace 检查通过。截图人工检查了窄侧栏、手机、展开图及列表；本轮仍未部署或重启日常服务。
