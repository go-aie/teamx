# 平台能力摘要与接入选择

日期：2026-11-30。对应 [P2r.1b](../../GORDIS-PLUGIN-AND-SELECTIVE-BUILD-PLAN.zh.md#911-推荐实施单元依赖与出口)。在现有 P2r.1a 工作树上实施，保留其他改动；本单元的停止点为 Agent 与接入选择，消息原生展示由 P2r.1c 接续。

## 调用、数据与责任

| 完整行为与入口 | 旧 → 新调用及值 | owner、锁与不变量 |
| --- | --- | --- |
| 平台短摘要与接入声明 | `guidance.Platform` 增加 Label／Summary／Onboarding；公开通知声明、内置工厂 → Compose → 原 Catalog → `GuidanceViews(disabled)` | 声明不读账号、不连远端；Catalog 克隆 map、Onboarding 指针和返回切片；接入声明必须有实际 Connection，无实现的通知来源只能贡献描述 |
| 当前部署能力 | manager 的 `platformGuidanceSnapshot`，或单 Room 装配中的 Catalog／application-source 投影 | manager 门内只查本地原 owner，不等 Actor 或网络；已持锁的入口直接用 `platformGuidanceLocked`，不重入锁；没有新增持久表或权限缓存 |
| Agent turn 短事实 | `serviceConfig → service.memberBackend → dshBackend → PrepareTurn` | 复用原成功供给记忆与失败重供规则；完整替换包含空列表；摘要不证明账号、工具绑定或实时权限，不授予业务写入权 |
| 身份映射显示名 | 同一 turn 的能力快照提供名称；已验证账号快照保持独立 | 未选／历史 Provider 回退原 Provider 名；停用工具不会删除已验证身份；账号、租户、原生 ID 与实例不变 |
| Agent 设置与 usage | `/v1/platforms/list.providers`、`skill usage` 读取同一投影 | 无账号也能发现并读取部署支持的接入；禁用项保留原因，省略 onboarding；原成员核验与兼容字段保留 |
| UI 与已有平台观察 | 受管／单 Room `/v1/ui.platform_guidance`；已有 `/v1/platforms` 读取也附带同一摘要 | 当前作用域和观察栅栏通过后才采用；复用原 shared read、SSE 和刷新调度，没有额外 `/v1/ui` 请求或观察通道 |
| 首页接入 | `conversation.mjs` 按所选 allowed＋Onboarding 生成按钮、名称和摘要 | 点击发送声明中的普通人类请求，走原草稿、幂等发送与回执链；保留非空草稿／附件／回复目标保护；不从已有账号反推接入能力 |
| 交互卡片 | `platform-contributions.mjs` 显式装配候选模块；原协调器按有效摘要构造、注册和释放工厂 | 未知摘要不装配全集；仍用原 `(provider, operationType, kind)` Map；变更使旧授权 generation 失效，原卡片 dispose；未知值不转交别的平台 |
| 部署禁用后的历史操作 | 显示原操作状态、定位信息与禁用原因；只保留原取消协议 | 不生成授权／提交控件，不自动取消，不改业务状态或冻结 Room 事件；原人类取消仍经服务端版本与身份核验；未编入 Provider 只读提示 |

内置 GitLab、飞书、Scion 均声明摘要和已有接入路径。`allowed` 只反映部署是否允许；当前另有禁用原因的原策略为 GitLab application source 的 Disabled 状态。未连接、未绑定、凭据失效与真实动作许可仍由原运行服务判断。独立无账号工具沿原 tools 发现，不伪造平台接入声明。

固定 Agent guide、默认助理和公共 usage 不再枚举固定品牌或强制介绍未选集成；原生发送主题、URL／CLI 限制由对应入口已有 Workflow／Skill 提供。身份、授权、正式输入消费、目标确认、稳定 ID、unknown 核实和恢复规则仍常驻。

## 保存 Session 与兼容

新默认角色采用通用助理正文；保存的自定义角色、冻结模型／执行身份和历史文字不重写。固定共享指南仍作为 Session Instructions 进入现有 DSH 指纹与恢复检查；旧指纹不匹配仍拒绝原 Session 的无条件恢复，按原受控恢复／轮换采用新指南。本次没有增加旧身份映射、迁移或兼容豁免。

动态能力事实不加入固定指纹。只有成功 turn 才记忆供给摘要，失败后重供；新建、恢复和轮换的 Session 都重新供给。能力变更和空选择只替换这份事实，不抹掉独立的已验证账号映射，也不静默修改角色或模型快照。

## 2026-12-01 阅读负担收敛

Agent 动态段改为平台名称／Provider、能力摘要和接入可用性／禁用原因的短列表。UI 的 tasks、按钮标签和建议请求仍由原完整视图提供，不进入模型上下文，其变化也不使成功供给摘要失效。部署支持与账号、绑定、实时权限及写入授权的区别由固定共享指南说明；usage 仅附同源事实列表，不再复述 turn 指令。空选择明确替换旧事实并保留一般能力说明，失败／恢复／轮换仍沿原规则重供。

相对 `e7953bc`，默认三平台动态段从 1,096 降为 268 字符，usage 从 9,137 降为 8,227 字符；固定指南／默认角色与首次能力段合计从 21,165 降为 20,083 字符。按 Unicode 字符数衡量，不等同于模型 token 或真实任务效率；UI／API 结构保持原样。

本轮平台目录／共享资源／GitLab、公开扩展与内置装配、架构检查通过；Room 的 Skill／help／发现／能力／身份定向 integration 回归通过，能力供给、同源 usage／UI、受限 Skill 与精确账号主题的 race 子集通过。覆盖 UI 文案变化不重供、真实能力变化重供、失败后重供、空选择、新建／恢复／轮换及图文授权／回执规则。真实模型对照单独记在下节；未执行真实平台或日常部署验收。

### 受控真实模型对照

2026-12-01 使用实际 DSH 和当前默认模型 `deepseek-v4.1-flash-1017`，以 `e7953bc` 的指引为旧版、当前工作树为新版，比较能力介绍、部署限制、已读完整 GitLab Skill 的图文请求规划及直读发送主题四种场景；每版各重复两次，按 AB／BA 顺序使用全新 Session，共 16 个样本。只开放本地只读指引／帮助，不执行平台动作；使用合成 target_ref／policy_token，检查生产 JSON 字段及授权解析，不代表真实账号、持久目标、权限或发送成功。

初次探索显示，单纯压缩后两版仍会混淆图文请求结构和授权来源。随后在共用发送正文中加入一份简短完整请求示例，明确 operation／input／authority 为顶层字段，authority.room_seq 来自发送指令而非图片来源；最终对照使用与示例不同的消息序号、turn 和 token，以核对值的替换。

| 观察项 | 旧版 | 新版 |
| --- | --- | --- |
| 正确样本 | 4／8 | 8／8 |
| 其中图文请求规划 | 0／4 | 4／4 |
| 网关实际累计输入 token | 122,215 | 120,225（减少 1.6%） |
| 模型请求数 | 10 | 10 |
| 只读指引调用数 | 2 | 3 |

能力介绍与部署限制两版均正确；旧版错误集中于虚构 tool／action_id／authorization 等请求字段或混淆授权来源。新版一次在发送主题前额外读取 usage，因此未证明工具步骤下降；耗时样本有波动，不宣称稳定提速。实际模型请求还含 DSH 工具说明等共有内容，动态段字符减少 76% 不能等同于整体 token／认知负担减少 76%。这组小样本支持请求规划更准确、整体输入略有减少，不能外推为复杂真实业务的全面验收。

本地证据为 `.local/guidance-cognition-20261201-104108/{summary.json,report.json,run.log,probe_test.go}`；`source-baseline.json` 指向保留的早期探索记录。模型答案不保存内部思考。原始对照命令因旧版 4 个失败样本整体返回非零，新版 8 个均通过；受影响的本地 Skill／受限读取回归通过。测试探针与状态只留在忽略的证据目录，没有加入长期运行代码。

## 2026-11-30 验证与边界

使用临时数据、loopback 服务、离线 ACP fixture 和真实 Chromium。没有真实模型调用、真实平台授权／业务写入，也未切换日常服务。

- Catalog／公开装配：选择、深拷贝、非法／缺实现的接入声明、未选资源边界。
- 组件与 integration：默认、未选飞书、部署禁用、空选择；UI、已有平台观察、Agent list、usage 同源；无账号可接入；单 Room／受管服务到 backend 的传递。
- Adapter turn：变更／空替换、失败重供、新建／恢复／轮换；保存角色和固定指令不混入动态摘要；复用 DSH 恢复拒绝及运行兼容测试。
- 前端全套 1,017 项通过：声明请求直送、草稿保护、未知／空摘要无入口、工厂延迟装配、禁用后释放编辑器及只读取消、原作用域和迟到授权隔离；既有连接／选择结果与稳定时间线回归。
- Chromium：首页四种选择组合通过；既有同页连接卡片也通过 HTTP／CLI、模拟授权、QR、焦点、刷新、切换会话、设置关闭、保存结果和手机宽度验收。实际 TeamX HTTP 与发送回执，默认／未选飞书／禁用／空选择四种组合，桌面和手机宽度、非空草稿保护。

扩展回归修正了两个沿用旧平台示例的 help 断言，并将单 Room 的 GitLab 禁用投影留在平台指引适配中，通用 service 不导入原生 Provider。全量 Room 测试触及 300 秒总时限，当时运行 `TestSessionRecoveryOutageBackoffAndEventualSuccess`；该测试单独复跑通过（3.624 秒），上述修正后的定向回归通过。不将定向通过表述为 Room 全量通过。

主要命令：

```sh
go test -tags=integration ./internal/room ./internal/app/platforms \
  -run 'TestPlatformCapabilit|TestPlatformGuidance|TestPlatformIdentity|TestSharedGuidance|TestDefaultAssistantSkill' \
  -count=1 -timeout=120s

go test -race -tags=integration ./internal/room \
  -run 'TestPlatformCapabilit|TestSingleRoomCapability|TestPlatformIdentity|TestPlatformCapabilitiesShared|TestSharedGuidance|TestDirectConversationCreationIsolationAndFrozenRecovery' \
  -count=1 -timeout=180s

go test ./internal/agent/dsh ./agent \
  -run 'TestResumeFailsClosedWithoutReplacement|TestNormalResumeKeepsMemoryAndRefreshesEnvironment|TestResumeConfigPreflightDoesNotConsumeEvidenceOrRequireSecrets|TestChangedRuntimeRejectedBeforeSessionResume|Test.*Compatibility' \
  -count=1 -timeout=120s

node --test --test-concurrency=4 internal/web/tests/*_test.mjs

TEAMX_CONNECT_BROWSER=1 go test -tags=e2e ./internal/room \
  -run '^TestSelectedPlatformGuidanceBrowser$' -count=1 -timeout=240s -v
```

P2r.1c 的通知标题、Markdown 原生图片／mention、头像尚未迁移；既有设置组件和 Provider 运行依赖仍保留。JS 静态 import、embed 资源字节和 Go 依赖裁剪属于 P5；没有引入另一份注册表、Gordis Host 或产品配方。
