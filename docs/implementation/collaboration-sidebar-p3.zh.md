# 协作侧栏与入口统一 P3

状态：已实施并通过本地组件／浏览器／资源验收。日期：2026-12-10。对应[主方案](../COLLABORATION-EXECUTION-AND-UI-REFINEMENT-PLAN.zh.md)的 P3；实现依赖已落地的 P1／P2a／P2b，新增验收诊断与 Agent 纠错留 P3.1，拓扑留 P4，真实模型与真实平台组合留 P5。

## 改动

- 私信和普通房间均隐藏“协作开发”的桌面入口、手机菜单及固定项，旧固定偏好不会覆盖可见性；只有协作任务房间显示“协作”。统一注册生成线框图标、名称和展开语义，刷新不重建图标。
- 私信和普通房间继续使用自然语言、原账号／仓库卡片、`plan`／`launch`／`launch-status`。创建与修改 Epic 仍走现有对话与平台工具。Agent guide 和 usage 明确普通开发与任务协作的区别、按需选择、启动授权、完整请求直接执行、原 ID 失败接续及实际 Room 结果。没有新增启动器或配置存储。
- 保留来源关联“进入协作”，并接入房间列表原有的打开流程；目标尚无可读运行服务时也能打开原 Room，不重新创建协作。断线时保留关联，待连接可用再操作。
- 标题栏接入公共展开／还原、关闭和逐层返回，沿用 `collaborationWidth`；手机详情只保留一级返回。400px 容器、长标题与 390px 手机均使用同一布局，移除协作专属标题定位和换行覆盖。
- 总览直接展示 P1 的叶任务阶段计数、待答复／需处理、占用名额和模型运行数量；列表使用同一阶段、原因、下一责任人与准确执行序号，不再用前端条件猜测完成或就绪。TaskRef 匹配使用完整平台／实例／scope／编号。
- 全局控制放在总览“协作控制”中，详情保留全局限制提示；任务暂停／停止／核对收进“任务操作”。无执行者时不展示活动按钮；工具缺口指向原负责人成员配置入口。
- 详情先展示阶段、阻塞和下一步，然后展示要求、进展、交付／验收、依赖、原问题与协作记录。原生状态／认领／观察时间、准确采用版本和验收证据分别保留；历史执行／原交付及诊断折叠，同 commit 的再次执行明确表示复核原交付。
- 要求与验收正文复用原受限 Markdown 渲染器，HTML／链接协议保护不变，代码和表格局部滚动。任务选择、列表位置、目标、草稿、焦点、IME 和展开记录沿原 Room 隔离；活动返回和跨房间迟到响应保持原语义。
- 新增纯展示模块 `collaboration-presentation.mjs`，在原资源 inventory 声明并通过生成器更新 embed；业务阶段、计数和完成判定仍由 Go 投影提供。

## 验证入口

```sh
node --test internal/web/tests/web_app_test.mjs \
  internal/web/tests/web_auxiliary_test.mjs \
  internal/web/tests/web_navigation_test.mjs \
  internal/web/tests/web_update_connection_test.mjs \
  internal/web/tests/web_conversation_tools_test.mjs \
  internal/web/tests/web_collaboration_presentation_test.mjs

go test -race ./internal/room \
  -run 'TestCollaboration(Conversation|LaunchStatus|Lead|Progress|UIProjection|UIMultiProjection)|TestScopedHelp|TestUsageSkill' \
  -count=1 -timeout=5m

TEAMX_COLLABORATION_UI_BROWSER=1 \
TEAMX_COLLABORATION_SCREENSHOTS_DIR="$NEW_PRIVATE_OUTPUT" \
go test -race ./internal/room -run '^TestCollaborationUI(Browser|MultiBrowser|SidebarBrowser)$' \
  -count=1 -timeout=6m

go test ./internal/web -count=1
(cd build && go test ./recipe -run 'Test.*(Resource|Web|Selection)' -count=1)
node scripts/check-packaging.mjs
make test-e2e-check TEST_PACKAGES=./internal/room
```

新增私信浏览器夹具使用实际私信、原人类消息与同一 launch owner，重试相同请求并确认同一 Room，浏览器通过真实来源关联进入。模型与原生任务服务均为受控组件；正文安全与长标题的对照在 HTTP 投影边界注入，未伪造执行或技术验收结果。原单／多任务夹具继续覆盖真实 HTTP、Room、MemberAgent、Runner、原问题、丢响应恢复、100 次静默进展、并发调整、停止归档、准确依赖和验收后的最终完成。

本地结果：前端 277 项通过；Room 进展／Lead／来源 launch／状态查询及 help／usage 定向 race 通过（67.049 秒），完整 stdin 示例与 help／usage 再验通过（4.853 秒）；单任务、多任务和新增私信侧栏三条 Chromium＋race 在同一批次通过（110.328 秒）。默认 Web embed／HTTP 测试通过；含 core／Scion 实际资源编译与 HTTP 的 recipe 回归通过（15.929 秒）；packaging inventory 检查通过；e2e-check 编译通过，不能算实际 e2e 执行。

浏览器曾暴露输入保持时答复按钮未重新启用、来源关联未走原房间打开流程，以及刷新重建来源按钮造成点击丢失；修复后上述整批通过。夹具同时改为等待原来源观察，避免以准备中的投影断言“执行中”，并在关闭 Chromium 前等待投影拦截请求结清。400px／展开／390px 的实际截图已人工检查。复验使用新的私有输出目录；此前失败批次不计通过。

真实来源 Agent 的自然语言决策、按需卡片选择及自主技术验收，以及隔离真实 Scion 的组合，均不由上述夹具代替，留 P5 单独验收。`TestSelectedResourceHTTP` 将 core／Scion 原资源派生结果写入隔离编译目录，实际编译 Web 包并运行原 embed／HTTP／引用可达性测试；资源选择矩阵仍由原 recipe 测试覆盖。这属于本地资源证据，不计归档发行矩阵通过。日常 Mac／Linux 服务未升级，现场房间与远端任务未操作。

2026-12-10 入口收敛：普通房间与私信遵循相同的自然语言发起路径；协作房间的观察／控制入口及来源“进入协作”关联保留。单／多任务与启动预检夹具由受控来源 Agent 沿绑定实际人类消息的 `plan／launch` owner 发起，并重放原 launch 验证同一 Room；浏览器通过实际来源关联进入，不再点击旧创建表单，也不冒用来源 Agent 的 HTTP 身份。它们证明受控来源 Agent 请求下的 Room 与浏览器 HTTP 行为，不代替真实模型理解自然语言或真实 Epic 修改验收。

同日补充修复：桌面快捷图标与更多菜单中的“协作”均支持再次点击关闭，关闭沿原侧栏流程保存任务草稿和 Room 视图，不执行任务暂停／停止；菜单关闭后焦点回到更多按钮。任务／成员为一级页签，列表／依赖图只由独立的 `taskView` 决定内容与选中状态，移除用 `tab=topology` 重复表达任务视图的路径。打开面板前先同步当前 Room，旧视图不会在新视图恢复后重置页签。回归覆盖关闭重开、菜单切换、普通／协作 Room 切换、成员返回任务及刷新后恢复依赖图。

本次前端回归 **289 项通过**；扩展后的 `TestCollaborationUISidebarBrowser` 在当前工作区通过 race＋Chromium 验证（17.086 秒），实际检查顶部／菜单开关、焦点、关闭重开、完整页面刷新和成员返回任务后的依赖图一致性。普通／协作标记切换及旧固定偏好由组件回归覆盖。缩放菜单的展开状态也在来源重绘时保留，原拓扑浏览器专项通过。资源候选、packaging inventory、diff whitespace 检查通过。本轮未提交或更新 Mac／Linux 日常服务。

扩展多任务组合不计通过：两次运行在完成任务后的自动归档阶段等待超时，调度记录为 `room commit or unread page already pending`；该后端归档／输入结清流程未在本次入口与视图修复中改动，不将定向 UI 通过解释为整个多任务组合通过。启动预检及单任务浏览器已另行通过；浏览器中的来源 Agent 请求为受控组件，不代表重新完成真实自然语言／Epic 修改验收。
