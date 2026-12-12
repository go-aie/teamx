# C7b · 个人版 Mac 本机访问

2026-12-12，见[方案](../../LOCAL-COMPUTER-INTEGRATION-PLAN.zh.md)和[用户操作说明](../../conversations.zh.md#我的电脑)。本阶段限定 Apple Silicon Mac 个人版和本人在场的私聊，全局访问和新成员选择默认关闭。没有升级日常服务。

## 启用与撤销

设置页与成员档案共享状态说明。服务读取随包 DSH 的 current.json 定位应用，使用 codesign 校验 Apple 签名链、标识 com.deepseek.harness.computer-use 和 Team ID NAN929V4UM。设置中可以在目标 Mac 的访达中显示这份应用。系统辅助功能和屏幕录制权限在本机批准后、实际派发前由既有 CUA 能力检查核实。页面显示可申请使用时，仍需本回合确认与权限检查。

本阶段替代 C7a-2 手工设置环境变量与授权文件的步骤。全局开关独立于 AIO。Space 私有的 mac-access.json 绑定安装、所有者和 Space，正常重启保留设置。成员选择沿用原操作日志，绑定完整成员身份、偏好版本和本机访问版本。撤销先持久关闭准入，运行中的授权检查会使旧调用停止。控制器继续按原成员操作流程结清、关闭目标并轮换会话。重新启用不恢复旧授权。Space 重置移除两版授权文件，新开关以随机初始版本避免复用保留下来的旧操作。

紧急停止影响同一登录桌面的所有 TeamX 进程。Mac 常驻窗口可直接写入 STOP，关闭监控进程也会取消本回合。恢复时持有桌面锁，必须通过 Mac 系统验证，并对旧进程组和回执再次核实。人工确认只记入核对记录，不把未知业务结果改为成功。旧进程、损坏的回执或用户未确认时保留阻断。不要通过删除记录解锁。

## 验收范围

- 组件覆盖授权版本、调用者身份、重启后的撤销、拒绝恢复、监控不可用和故障回执。设置与成员页面的 Chromium 用例使用受控 HTTP，检查桌面与 390 像素宽手机、切换、冲突、回执丢失、停止及恢复。
- 隔离开发归档以 9bddd39 加 C7 源码构建，排除同时进行的协作流程改动。darwin-arm64 core，DSH 0.2.3-alpha.4，SHA-256 为 `b3615440d7b14cf3eaf524971cc4eeb88f3a37595182c75fef398549dfcbffd2`。离线构建及 quick 检查通过，解包后再次验证原厂签名和桌面状态。未做 Developer ID 正式发行或公证。
- [真机用例](../../../internal/room/computer_local_real_test.go)的 `TEAMX_C7_MAC_REAL=tools` 模式禁止桌面写入，核对真实模型请求。启用时有 computer_status 和三项 cua 工具，撤销后只保留验收网关允许的 Inbox 和 History 工具。模式 `1` 使用临时 C6Fixture 窗口和固定程序，必须由本人在 Mac 上验证。两者均不依赖 Docker。

```sh
TEAMX_C7_MAC_REAL=tools TEAMX_INPUT_COMPARISON_CONFIG=/absolute/path/config.toml \
  TEAMX_COMPUTER_CLI=/absolute/path/bin/teamx \
  go test -tags=e2e ./internal/room -run '^TestComputerLocalRealPrivateChat$' -count=1 -v
```

配置应指向完整开发包的 `bin/dsh`。真机用例默认使用 `TEAMX_COMPUTER_CLI` 同目录的 `teamx-mac-control`，可用测试专用 `TEAMX_C7_CONTROL` 指定其他控件路径。服务只使用实际运行的 `teamx` 同目录的控件。

## 本轮实测

- `go test ./internal/computer/... ./internal/room -timeout=30m` 通过。该轮启动早于最后的授权版本随机化、重置清理与页面刷新调整。随后电脑与宿主工具定向 race、Space 重置与设置测试、Web 包测试及 Node 的模型、设置和输入桥 69 项通过。带 e2e 标签的 Room 编译通过。
- 真实 Chromium 与开发包服务使用临时 Home 和离线模型目录，验证默认私聊从设置启用、成员选择、服务重启保留、撤销后回到关闭。此轮归档早于已打开档案的刷新修正。最终归档在已锁屏的同一账户上实测，系统会话锁定标记为真，控件退出码 2，设置隐藏本机入口，成员保留 AIO 选项。已打开档案的即时刷新由新增 Web 测试覆盖。
- 真实模型请求复测发现测试等待条件会把上一回合误判为已完成。改为先读取当前回合号，再等新回合结束，复测通过。工具变化用例拒绝模型的桌面执行请求。
- 独立的临时窗口试验使用开发包控件、源码测试服务与已配置的同版 DSH。首个程序请求未取得成功结果，截图和保存均为 0，未重试授权。C7a-2 的成功记录不能代替本轮真机允许验收。

## 发布前仍需验证

全新 macOS 账户首次授予两项系统权限、本机允许后的窗口操作、执行中锁屏中断及升级前后权限保留仍需单独验收。已有账户的隔离 Home 不等同于全新系统账户。回退前应先撤销访问，等所有成员目标关闭、会话轮换并核对未决结果，再停服务和备份。勿直接用旧版本读取新偏好。
