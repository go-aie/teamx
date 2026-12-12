# C7a-2 · Mac 同机执行与恢复

2026-12-12。按[本地电脑接入方案](../../LOCAL-COMPUTER-INTEGRATION-PLAN.zh.md)接入个人版 Mac 私聊。功能默认关闭。C7b 才提供设置页、打包和首次授权引导。日常 Mac 和 Linux 服务均未部署本次改动。

**C7a-2 的三项核心验收已通过。** 两个独立进程中的不同 Space 成员无法同时占用桌面，持有者异常退出后原操作不会重发。真实 TeamX 隔离私聊经 MCP 在临时 Mac 应用完成一次修改并复核。真机验收使用固定程序，未开放模型任意代码。

## 在隔离实例试用

仅限本人在场、信任所用模型和任务的 Mac。CUA 可在询问应用权限之前读工作区外文件、运行进程和访问网络。系统辅助功能与录屏权限范围大于单个窗口。程序返回的内容和截图可能进入 TeamX 或 DSH 会话记录，并发给配置的模型服务。回合结束清理执行端临时 Home、工作区和截图，保留操作摘要。删除临时测试实例不会删除模型服务侧记录。原有宿主 Bash 和文件能力仍独立存在。

1. 使用配置好随包 DSH 的 Mac 隔离实例。需要 Swift 命令行工具和可用的系统身份验证。按 [C6 记录](local-c6.zh.md)核对 helper 身份与权限。仅给该 TeamX 进程设置 `TEAMX_LOCAL_COMPUTER=1`。首版只为声明支持图片且经过 C6 视觉验收的 `deepseek-v4.1-flash-1017` 发布本地工具。
2. 从当前服务和私聊成员读取真实标识。在对应 Space 的配置文件旁创建仅本人可读写的 `local-computer.json`（0600）。以下为占位示例。成员重建、归档后重开或服务代际变化均须重新核对。修改授权时递增版本并重新应用成员设置，轮换 Session。直接删除授权文件可撤权。

   ```json
   {
     "service_epoch": "<当前服务代际>",
     "version": 1,
     "members": [
       {"room_id":"<私聊>","room_instance":"<实例>","agent_id":"<成员>","membership_id":"<成员代次>"}
     ]
   }
   ```

3. 通过现有 `/v1/members/computer` 提交完整成员身份、caller、服务代际、期望版本、操作 ID 和 `"target":"local","device_id":"mac"`。等待设置操作完成。停止试用时先将目标显式改回 `off`，等待结清并删除授权文件。选择本机不会影响 AIO 的开关或保留的登录态。
4. 发送私聊任务。查看 API 参考不占桌面。首次运行程序或重置时，核对系统验证显示的私聊、成员和回合。原生应用或指针询问需要再次通过 Mac 身份验证，仅允许当前连接。拒绝或超时后本回合不再申请。应用权限不代表用户批准了具体业务写入。

## 停止与恢复

本机状态目录为登录账号的 `~/Library/Application Support/TeamX/LocalComputer`，跨 Space、实例和进程共用。不要删除锁、回执或活动记录来解除占用。

- 紧急停止可在该目录创建空文件 `STOP`。执行端每 250 ms 检查一次，并在派发前复查。确认任务已停止后由本人移除该文件。旧回合不能恢复执行。
- `active.json` 记录独占代次、受管进程组、身份与请求摘要。派发前写入 `receipts/`，完成后先写终态再返回原生结果。同 ID 只读旧回执，摘要冲突拒绝。进程退出、返回超限、原生程序报错或终态持久化失败可能已经产生副作用，均须先核对。
- 当 `computer_status` 返回 `recovery_required`，在本机检查原进程组和 helper 已退出、按键和鼠标已释放，独立核对实际应用结果。确认后按当前 `active.json` 的 `Lease` 值创建空文件 `reviewed-<Lease>`。下次检查在独占锁下再次验证进程组已消失，清理临时目录并写入 `reviews/`。不重发程序，也不把业务结果改成成功。记录损坏或仍有进程时保持冻结。无法自动确认任意后台进程的副作用或所有系统输入的释放。
- 每回合独占最多 5 分钟，每次调用最多 90 秒，单次本机确认最多 60 秒。请求上限 128 KiB，响应上限 8 MiB（预留封装开销）。每次只执行一个程序，不排队。取消时尝试协议取消，关闭管道，必要时结束进程组。

## 验收

[独立真机用例](../../../internal/room/computer_local_real_test.go)使用临时私聊、真实 DSH、模型和 TeamX MCP，无 Docker 依赖。需要 Python 3、Swift、当前构建的 CLI 和用户在场。模型网关只转发 TeamX 输入、状态与 CUA 工具，验收端仅允许读取临时 C6Fixture 窗口、输入一次八位标题和复核。该限制只用于验收。

```sh
TEAMX_C7_MAC_REAL=1 TEAMX_INPUT_COMPARISON_CONFIG=/absolute/path/config.toml \
  TEAMX_COMPUTER_CLI=/absolute/path/teamx \
  go test -tags=e2e ./internal/room -run '^TestComputerLocalRealPrivateChat$' -count=1 -v
```

首次实测经过 TeamX MCP 的 inbox_read、computer_status、cua_get_api_reference 和首次 cua_run_code。模型已收到三项 CUA 工具。首次系统验证未在 60 秒内获得确认，程序未下发，模型收到 0 张图片，应用保存 0 次。未将这次运行计为真实修改通过。

第二次实测通过了两次 macOS 身份验证，TeamX MCP 成功取得测试窗口截图，模型请求中出现 1 个图片块。后续调用未通过测试端对输入程序的精确模板检查，应用保存 0 次。执行端留下一条 completed 回执，回合结束已移除受管 Home 和 active.json。

为避免把模型生成的代码直接交给测试桌面，后续验收由模型选择观察、提交八位标题和复核三个操作。测试适配器独立对照窗口随机标记，只有匹配且尚未保存时才放行固定的定向输入程序。适配器位于测试 HTTP 入口，生产路径仍原样转发原生参数。

第三次实测通过。使用 macOS 15.7.4 arm64、Mac core 开发包 `dev-a5c4a7449dc9-dirty` 的 DSH `0.2.3-alpha.4` 和 `deepseek-v4.1-flash-1017`。已核对随包 helper 签名和两项系统权限，未变更系统设置。TeamX 使用本次源码构建的测试进程和隔离 CLI，测试 HTTP 端使用 15 秒默认写入时限，Local 调用单独延长。

| 证据 | 观察 |
| --- | --- |
| 模型实际工具 | `mcp__teamx__` 前缀下的 computer_status、cua_get_api_reference、cua_reset、cua_run_code、inbox_list、inbox_read、history_list、history_read |
| MCP 调用顺序 | inbox_read → computer_status → cua_get_api_reference → 三次 cua_run_code（观察、输入、复核） |
| 图片 | 模型请求中的图片块数量依次为 0、0、0、1、1、2 |
| 窗口独立回执 | 最终标题等于八位随机标记，保存次数为 1。整项测试耗时 26.59 秒 |
| 清理 | 三次程序调用均有 completed 回执，运行目录和 active.json 已移除，临时窗口已退出 |

### 组件与回归

- `go test -race ./internal/computer/... ./internal/room -run 'Computer|HostTool'` 通过。补充迟到授权、撤销和 pending 写入失败后，单独重跑 `go test -race ./internal/computer/local` 通过。独立进程持锁时另一 Space 的成员收到 busy，持锁进程跳过清理直接退出后，旧调用没有重放，累计执行一次。
- 双向 stdio 测试覆盖原生询问、拒绝、响应 ID 错误、超限、阻塞中停止、异常退出和终态落盘失败。单独验证本机核对后的去重、同 ID 异参拒绝和临时目录清理。
- `node --test internal/agent/dsh/input_bridge_test.mjs` 通过 14 项。`go test -tags=e2e -c ./internal/room` 编译通过。未运行浏览器或锁屏验收。
- 开发期间启动的 `go test ./internal/computer/... ./internal/room -timeout=30m` 全量回归通过。Room 顶层 1,761 项，1,737 通过，24 跳过，0 失败。该轮编译早于最后的模型准入和 HTTP 写入时限调整，后续改动由定向 race、e2e 编译和第三次真机用例覆盖。
