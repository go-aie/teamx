# C7a-1：本地电脑目标与能力冻结

2026-12-12。已实现目标选择、兼容、Session 冻结和轮换，以及假设备经 TeamX MCP 的受控验证。生产装配不安装本地执行端，默认无法选择或调用本地电脑。真 Mac 程序执行、本机确认、跨进程独占、持久动作回执及停止恢复仍属于 C7a-2；设置 UI 和交付属于 C7b。

## 数据与兼容

`POST /v1/members/computer` 在原身份、caller、service_epoch、expected_version、operation_id 之外接受 `target: off | aio | local` 和 `device_id`。Local 必须绑定服务端按完整成员身份解析出的设备和授权版本，仅私聊允许。客户端不能通过设备名自行取得资格；未装配本地执行端时拒绝选择 Local。

旧请求缺少 target 时按 enabled 映射为 aio/off。当前偏好是 Local 时，旧请求返回冲突并提示刷新；显式 target 与同时提交的 enabled 矛盾时拒绝。兼容布尔位只表示 AIO：Local 保存为 false，防止旧程序误启 AIO。新客户端应使用 target 判断环境。off/aio 不接受 device_id，Local 必须提供与授权匹配的 device_id。

受管成员和独立成员偏好均保存 `computer_target`、`computer_device_id`，沿用 `computer_settings_version`。设置操作持久保存目标、设备、旧目标、原摘要和轮换 ID，重启继续原阶段，同 ID 不同目标拒绝。保留旧目标是为了在切换 Local 时仍能核验丢失创建响应的 AIO 进程，不能因宿主没有 Screen handle 就跳过原执行结清。

旧 AIO 能力 JSON 和摘要保持一致，包括显式选择 aio 的新数据。新字段只进入 Local 能力：target、device_id、authorization_version 和原生契约摘要。在线状态不进入冻结快照；设备离线仍可保留原 Session，拒绝当次操作，不排队补做或切换目标。授权或契约变化后，旧 Session 无法恢复为新能力，也无法继续发现、调用原生工具。

## 执行与 Agent

Room 内的 `localComputer` 接口提供授权查询、回合准备、调用和结清。此批只有测试假设备实现，没有启动 DSH、helper 或桌面程序。接口显式携带服务所有者、完整成员、Session/turn、冻结能力及唯一操作 ID；真实执行端必须在 C7a-2 落实确认、互斥、作用域校验和持久去重。

目标先于 AIO 全局开关解析。Local 的 prepare/beginTurn/call 不创建 Screen；AIO 全局变更只收集 AIO 成员。Local 切换沿用现有结清和 Session 轮换，保留原 AIO Screen/profile。Local 不进入 AIO 观看列表，观看、输入和接管相关路径拒绝此目标。切换后不再注入 AIO 屏幕重建提示，但保留原 AIO 动作结果未知的警告，不能因换到 Mac 而重放。

本地契约只接受 `cua_get_api_reference`、`cua_run_code`、`cua_reset`，保留原生名称、参数定义、结果和扩展字段。run_code/reset 按有副作用处理。不支持图片的模型完全不发布 CUA 工具；未授权或冻结能力失效时也不发布。真实模型的图片质量验证留给 C7a-2 真机链路，不能以模型声明支持图片替代该验收。

DSH 指引按目标选择：Local 明确说明真实用户桌面、本机确认、程序权限和内容回传，宿主 Bash/Workspace 的位置不变，不承诺独立持久屏幕或右侧接管。computer_status 对 Local 返回目标、动态可用状态、原因和 pending/outcome_unknown 字段；未知动作结果的真实回执仍由 C7a-2 实现。输入桥的自动重试白名单保持原样。

## 验证

新增 `computer_local_test.go` 使用生产成员设置、冻结快照、轮换和 HTTP MCP facade，覆盖：

- AIO 关闭或处于变更中，Local 工具仍可发现和调用；真实 AIO 全局启停不轮换 Local Session。
- Local 离线不改变能力；旧授权、旧契约、无执行端及文本模型不暴露 CUA。
- 旧客户端覆盖、矛盾字段、其他设备和多人 Room 均被拒绝；两种偏好存储与操作重启恢复保留目标。
- Local 切换真实成员 Session；往返 AIO 保留原能力和 profile；丢失 AIO 创建响应时仍关闭原准入、核验停止，覆盖切换中删除 Room。
- 旧 AIO JSON、摘要及冻结能力恢复保持兼容；已结清 Local 回合不再派发假设备调用。

已通过定向 `go test ./internal/room -run 'TestComputerLocal|TestComputerAIOCapability' -count=1`、`go test -race ./internal/computer/... ./internal/room -run 'Computer|HostTool'`、输入桥 `node --test internal/agent/dsh/input_bridge_test.mjs`（14 项），以及 `go test -tags=e2e -run '^$' ./internal/room` 编译检查。`internal/computer/...` 全部包测试通过。Room 回归因串行部分较长而分批执行：首批完成 295 个顶层用例后主动停止，再以 `-skip` 排除原已完成集合、`-timeout=25m` 跑剩余用例。两批共记录 1,754 个顶层用例结果：1,728 通过、24 按条件跳过、2 失败，不能宣称全量通过。

全量中的两项失败分别为：

- `TestCollaborationProgressViewAndLeadOverviewAgree`：两次读取的协作阶段分别为 awaiting_acceptance / unknown；单独连续复跑 3 次通过，保留首次失败记录。
- `TestWorkContinuationSchedulerPauseAndStops/idle`：返回 `room commit or unread page already pending`；单独复跑 3 次均复现。使用临时 Go overlay 将本次 7 个既有 Go 文件恢复至 HEAD、移除 2 个新增本地电脑 Go 文件，未修改工作树；不含 C7a-1 的对照 10 次中 2 次出现相同失败。最新源码另连续复跑 3 次通过，判定为已有不稳定用例，未改动续跑业务逻辑或该测试。

期间工作树新增的 `TestCollaborationLeadDisablesSubagents` 已另行补跑通过。最后的删除准入与提示读取顺序微调已重新通过完整 Computer/HostTool race 和 e2e 编译检查。

这些仅为组件、受控 MCP 和编译检查，不作为真实 DSH、模型、桌面或浏览器验收。

Mac 和 Linux 日常服务均未构建、安装或重启，本批没有接入真实设备。
