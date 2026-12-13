# Agent 的电脑与统一 MCP

TeamX 通过同一个 `/mcp` 向 Agent 提供输入、历史和已启用的 Computer 工具。Computer 连接在全局「设置 → 电脑」管理；成员在「档案」选择使用哪台电脑。全局和成员开关默认关闭，普通聊天不需要 Docker、AIO 或 `teamx-computer`。

## 我的 Mac

[启用、确认、紧急停止和恢复](conversations.zh.md#我的电脑)适用于个人版 Mac 私聊。Local 与 AIO 分别启用，同一成员一次只能选择一个目标。只有本机授权、完整成员身份和图片模型同时满足要求，才会发现 `computer_status`、`cua_get_api_reference`、`cua_run_code` 和 `cua_reset`。不要自行连接原生 MCP 或从宿主命令行绕过确认。状态中的 `pending` 表示申请或执行尚未结束，`outcome_unknown` 要求先人工核对。桌面不可用时不自动换目标、排队或重发。

以下容器与接管说明只适用于 Agent 的电脑。

## 接入与使用

在「设置 → 电脑」中点击「Agent 的电脑」，选择运行方式并保存应用，再到成员「档案 → 电脑」选择「Agent 的电脑」并点击「确认切换」。保存、更新或停用无需重启 TeamX。

- **本机 Docker 托管**：在 TeamX 服务所在的 macOS／Linux 宿主安装并启动 Docker，开启全局电脑后，TeamX 自动准备固定镜像、创建并启动容器，无需填写地址或密钥。首次准备可能需要下载镜像；可显式「检查环境」，此检查不会创建资源。关闭时先等待操作结清，再停止容器；再次开启复用登录状态和数据。
- **手动连接**：部署方按 [AIO 打包与部署说明](../packaging/computer/aio/README.zh.md) 启动受管 Runtime，填写管理地址、密钥和容量，测试连接并保存应用。TeamX 只管理自有 screen，不启停部署方容器；已有连接升级后继续使用此方式。

托管模式只管理本机 Docker，不启动 Docker Desktop、不收编旧容器、不自动升级镜像或删除数据。当前镜像为 Linux amd64，Apple Silicon 使用架构模拟，实际支持条件见[托管实施与验收记录](implementation/computer/docker-lifecycle.zh.md)。客户端浏览器无需 Docker。服务端管理密钥不会回显给浏览器或模型。

同一所有者共享一个 Computer，每个 Room 成员拥有独立 screen、Chromium profile 和登录态；不同 Room 中同名 Agent 不共享 screen。首次使用需分别登录。正常重启、Session 轮换及关闭后再启用保留本成员 profile。独立 screen 用于并行工作，同一容器仍是共同信任范围。

首版支持网页／桌面操作、截图图片结果、状态查询、观看和人工接管。文件列表、宿主与 Computer 之间的文件导入／导出，以及 MCP search／按需加载尚未提供。不要把容器下载路径当作宿主 Workspace 链接。DSH、Bash、文件工具及 TeamX CLI 仍在宿主执行；网页浏览器和桌面运行在 Computer 容器。

Agent 只连接 TeamX，不持有上游 MCP 地址、密钥或可自行选择的 screen 身份。原生工具保留 Provider Schema 和结果语义；文本模型只获得适用工具，图像模型可使用桌面截图。工具只挂载到有效启用的成员，关闭完成后会从实际模型请求卸载。启用、关闭或工具合同变化会在执行结清后轮换相关 Session；Room 历史和登录态保留。

## 观看与人工接管

会话工具栏／菜单「电脑」打开右侧面板，与文件、日历共用侧栏；多人 Room 可以选择已启用成员。普通观看在服务端限制键盘、鼠标和粘贴输入，关闭观看不暂停 Agent。

「接管操作」暂停对应成员并等待当前执行结清，再向当前页面开放输入。可在画面中完成登录，无需把密码发到聊天。手机可打开画面内「键盘」。其他成员继续工作，其他页面保持只读。完成后点击「完成接管」，Agent 重新观察当前页面；原本暂停或后来被手动暂停的成员继续暂停。

断线、关闭面板、租约失效或服务重启会收回输入并保留暂停。结果未知的动作必须先取得停止证明，才允许人工检查；交还后仍暂停，不自动补发动作。网页写入仍受原任务授权约束，接管和登录不会扩大授权。用户操作见[会话帮助](conversations.zh.md#电脑)。

## 从旧试验接入升级

`server.agent_mcp_file`、成员外部 HTTP MCP 列表和裸 environment 网关已退出正式路径。旧字段即使为空也会阻止启动并给出迁移错误；不会继续加载旧文件，也不会静默忽略。

1. 列出当前所有 Session 的完整成员身份、运行与结清状态。输入桥和 MCP 声明参与恢复指纹，升级可能影响未启用 Computer 的既有 Session。
2. 通过现有暂停／取消和结清入口停止当前执行，核实旧容器中任务已结束。保留旧二进制、私有配置、Room 数据及 Session 目录备份。
3. 移除 `server.agent_mcp_file`，部署当前 TeamX 和配套受管 Runtime，正常启动。已有 Session 使用已验证的兼容／轮换路径，不修改指纹、不删除 Room 历史；阻断状态先核实再通过成员 Session 重置处理。
4. 在全局设置保存新连接，按完整 `room_id`、`room_instance`、`agent_id`、`membership_id` 为目标成员显式启用。首次创建新 profile，不自动复制旧 Cookie、私有配置或宿主工作区。
5. 核验网页／桌面工具、观看、接管及交还，确认其他成员可继续普通聊天。旧容器保留至新路线验收结束，由部署方处理；不要同时恢复旧 MCP 旁路。

停用会保留成员偏好与 profile。有未结清执行时显示待处理，不以全局开关掩盖远端任务，也不强停共享容器伪造结清。正常停用后即使没有 Docker 或容器停止，TeamX 仍能启动和普通聊天。成员关闭或 Room 关闭只处理对应 screen；共享容器由全局开关控制。TeamX 服务退出不改全局启用意图，重启后异步恢复原托管容器。旧版本验收仅作历史证据，见[首版记录](implementation/computer/release-adoption.zh.md)。
