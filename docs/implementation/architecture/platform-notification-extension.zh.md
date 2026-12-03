# P6b：通知配置到持久 Inbox 接入

日期：2026-12-03。基线为 `7fd4b63` 加已有 P6a 与当前工作树。本记录仅覆盖 P6b；P6c 独立作者、平台已知／默认集合和选择性交付另行验收。

## 实际路径与职责

| 入口／旧接点 | 本批路径 |
| --- | --- |
| 人类通知配置 | `NotificationApplication.Settings` 贡献严格 Decode、公共 admission header、默认值和可选固定轮询编辑器；普通 `/v1/platform/notifications/configure` 选择所选 Source，调用原 `Configure` 后经 `saveNotificationLocked`／`SaveFrom` 提交。核心不存储未校验 JSON，不增加第四平台专用 DTO 或分派 |
| 同步、停用与恢复 | 同步核对完整物理 key、目标与 observed version 后唤醒原 worker；停用保存同一个来源状态并取消、等待原 worker 和关联 Calls。普通账号核验调用所选恢复贡献，沿原订阅 writer 提交；启动仍按所选声明恢复 |
| 成员通知 | `member get` 投影所选来源的原视图；完整命令使用 `--notification-channel`／`--notification-config`，原 member receipt 冻结严格配置；短开关从确切保存配置恢复。原 human source、成员／账号／版本复查、操作 ID、unknown 围栏和结果持久化保持。新载荷使用 schema 5，旧 schema 1–4 与原生字段继续按原规则读取 |
| 前端 | Catalog 投影可选的固定“接收通知／检查间隔”编辑器。普通成员平台入口可保存、暂停、恢复及同步，按完整账号／成员／Room／服务作用域绑定；旧响应不能回填新视图，未结写入不重发，dirty 编辑不随外部版本静默重基。卸载和关闭移除表单及事件 |
| 来源引用与动作 | 受控工具经 Host.Resolve／Execute 接入原 ReferenceApplication 和动作账本。引用运行内部请求读取 Catalog 的 ToolType，保留确切 entry 的账号约束；Provider 与 ToolType 可以不同。最终 dispatch、账号／绑定重查、policy／人类证据、幂等 ID 和 unknown 结清仍由原 owner 负责 |

旧 GitLab events／todos 的共用配置 owner、飞书原生授权和 Scion 仓库／Workspace 配置保留，兼容端点继续指向原实现。新增平台无需扩展这些原生分支。所选通知接点与旧专属接点共用订阅持久化、后台运行和投递路径，没有第二个订阅文件、权限缓存、游标表或关闭协调器。

本批的轮询编辑器只支持既有开关／间隔形状，不是任意表单、OAuth、HTTP 或 shell 框架。复杂原生配置仍由所属平台实现。当前受控采集通过账号作用域内的有界 native 回调运行，没有为了未来 Gmail 提前增加任意 HTTP 转发。

## 受控平台

`testdata/account-platform` 沿 P6a 的同仓 Compose／boot 装配增加 `updates` Source／Runner、严格 Config／State／Input codec、默认值／诊断和指引。`alice`／`bob` 各产生一条可区分的通知；另一个 Provider 标识重复后端及 Web 合同。Fixture 只替换原生端行为，不写连接／绑定／订阅文件伪造接入。

Runner 每步从 StepHost 读已提交状态；候选同时包含游标和 pending，提交失败不保留运行时游标。原 Inbox 持久收件后才确认 pending；丢失来源确认并重开时复用 delivery ID。原生凭据拒绝保留同一账号和进度，正常核验后由原恢复接点继续。

受控动作使用已有 `object.comment`，从该来源引用解析目标，并通过正常工具 entry 和原动作服务执行。受控原生结果可返回 unknown；它不模拟真实 Gmail 的认证或发送语义。

## 验证

收据位于 `.local/acceptance/teamx-p6b/`，全部使用隔离根和受控原生端：

- 当前源码 `go test ./internal/room -run '^TestNotificationExtension' -count=1 -timeout 120s` 通过，覆盖七项后端顶层用例（浏览器按开关另验）。两账号／两成员与另一 Provider 标识、实际 worker 到持久 Inbox、同步／暂停／恢复与重开无重复、严格参数／observed version、成员 CLI 和原 ID 重试、错成员拒绝均通过。候选写失败／容量不推进、正式收件后的来源确认失败与重开去重、账号替换不继承旧主体、缺 codec 先拒绝且原文件树不变、取消／关闭等待原生结清及晚结果拒绝亦通过。
- 受控来源引用经正常确切工具 entry 执行已有 `object.comment`；人类授权／policy、错成员拒绝、重复 action ID 不再次调用原生端、unknown 结果与重开后只读恢复通过，没有替换动作账本或给普通 CLI 添加写入保证。
- 同一 integration＋race 产物的收敛定向回归 26 项顶层用例全部通过，无 race 报告；另有两个未启用的可选浏览器用例跳过。覆盖 P6a 工具／读取消与账号隔离、本批通知／动作、旧 member 来源围栏／unknown／总开关、GitLab 动作和所选／未选通知边界。收据为 `race-targeted-final.log`。当前源码新增的账号替换结清切片另在上述普通后端组通过，不把未重新编译进该 race 产物的测试补项算入 race 数量。
- 真实 Chromium 在 1440／390 两种视口，经实际 embed 页面分别新增／核验两账号、绑定两成员、为各来源保存／停用／恢复并同步。每个视口的 14 次写请求均为 HTTP 200，页面异常为空，后台验证两份实际持久 Inbox 各只有一条收件。功能链在 race 产物通过；复用通用控件样式后，又以当前源码两视口完整复验通过，收据为 `browser-controls-final.log`，截图已人工检查，没有横向溢出。
- 完整 `web_*` 回归 1076 项通过；最后的控件样式复用后，新增的 5 项通知编辑器用例再次通过，包括另一 Provider 标识、晚写不回填、贡献移除清理及 dirty 编辑不自动推进 observed version。36 项账号／通知定向组也通过。完整 Web 计数与后续窄复验分别记账。
- Catalog／Source、架构、真实 embed 引用及构建资源测试通过，`go vet ./internal/app/platforms ./internal/app/platformtools ./internal/room` 通过。默认及受控候选实际构建；依赖扫描确认默认不包含受控平台，受控候选不包含三个旧平台的原生实现及 builtin 应用适配。纯值／settings／认证合同的既有依赖保留，不以品牌字符串一概判定回引。

早期运行与限制：最初使用仓库根执行测试二进制，导致旧 native fixture／浏览器脚本相对路径失效；改为包目录及绝对二进制路径，没有改写 fixture 路径规则。真实页面发现新模块未加入显式资源清单，已补 `resources.json` 并沿原生成器更新 embed，之后实际页面及资源引用检查通过。原 ID 重试夹具补齐与首个 CLI 请求相同的 enabled 输入；短开关夹具改用真实 CLI，避免发送被明确禁止的零版本字段。

较宽的旧 Room race 回归未整体通过：旧飞书私聊变更核验的 account／subscription 分支在并发负载下触及其 5 秒结清等待，随后宽组达到 240 秒总限；不计为整包联合通过。首次串行复验与宽组同时运行仍超时；宽组退出后，同一未修改的 race 二进制串行完整复验三分支通过（`lark-private-final.log`，各分支约 1.4–2.3 秒）。保留全部失败／超时日志，不据此修改旧测试超时或宣称全量稳定性结案。

## 停止点

**P6b 已完成**，达到“通知配置到持久 Inbox 接入”的独立停止点。P6c、真实 Gmail、独立外部作者、裁剪资源／归档和正式发布仍另行实施；当前同仓候选不改变默认平台集合及旧交付身份。没有部署、迁移日常数据或调用真实平台／模型。
