# GitLab OAuth G5 真实个人账号验收

> 脱敏说明：本文历史验收中的身份、实例、目标和本机标识已通用化；示例值不表示该示例环境曾通过验收。原始目标及回执保留在本地私有材料，原结果与未验边界不变。

日期：2026-11-07。对应 [GitLab 说明](gitlab.zh.md) 的 G5。**验收器已实施；真实验收部分通过，尚未达到 G5 全部完成条件。**

2026-11-10 整理时依据已保留的 `boundary-report.json` 补记自然到期与后端退出结果；本次没有重新登录、刷新令牌或请求真实平台。

## 当前实测结果

| 项目 | 结果与证据边界 |
| --- | --- |
| 隔离环境 | 使用 `.local/gitlab-oauth-g5/data/`，回调服务 `http://127.0.0.1:18089`；没有转换日常服务 `8088` 的 PAT 连接或修改其 Room |
| 个人应用 | 真实 `POST /api/v4/user/applications` 返回 `201`，应用整数 ID **301**，名称 `TeamX 420b6c6f18ca5125cfe397de01205579`；所有者原生用户 ID **101**，账号 **demo-user** |
| 客户端配置 | confidential 应用，权限 `api`，回调 `http://127.0.0.1:18089/v1/platform/connections/gitlab/callback`；Secret 已保存于隔离安装的 `0600` 私有快照，关闭／重开 Store 后只读核对复用同一应用，没有再次 POST |
| 真实浏览器登录 | 用户在真实 GitLab 授权页操作；后端会话 `succeeded`，连接实际变为 `oauth`。授权码交换、token/info 和 `/user` 均成功，核对仍为用户 101；常规表单未要求手填 Token／应用 ID |
| 重启及并发读取 | 后续验收进程重开同一私有 Store，两个隔离 Room 同时通过 OAuth 读取 `/user`；稳定授权证据保持不变。没有启动 DSH／模型 |
| Events／Todos API | 项目 `demo/teamx-demo`（ID 101）、项目 Events、个人 Todos 均返回 `200`；后两者各取得 10 条。本项是有界 API 读取，尚非真实新通知的自动轮询投递验收 |
| 真实引用 | 使用已有保存通知定位 `demo/teamx-demo` 的 MR !9／note 221092；通过选定成员工具绑定，真实对象与 discussions 读取返回 `200`，解析结果 `resolved`、`complete=true` |
| 真实图片 | 同一已保存通知在隔离安装内建立订阅并幂等投递到 Room／Inbox；两条生产附件准入路径分别通过 OAuth 下载真实 PNG，均为 **9127 字节**。没有伪造远端通知、上传图片或发评论；尚未验收真实浏览器图片视觉效果或真实模型读图 |
| 外部工具 | 重建当前 `teamx-gitlab` 后，真实固定版本 **glab 1.127.0** 在私有临时配置及短期许可下读取 `/user` 成功；不使用全局 glab 账号或子进程续期 |
| 真实显式刷新 | 两次已确认的显式刷新完成，token revision 从 1 到 2、再到 3。真实 refresh POST、token/info 和新令牌 `/user` 均为 `200`，旧 access token 为 `401`。它证明协议、保存及重启可用，不能替代自然有效期边界 |
| 真实到期边界 | **通过**。已保留的边界报告记录自然到期后两个 Room 并发读取，恰好一个刷新 POST，token revision 从 3 到 4；授权证据、通知／Inbox／回执保留。任务完成于 **2026-11-07 13:44:52.990259 +08:00**，没有修改时钟或到期字段 |
| 退出与恢复 | **后端退出通过，重新登录待验**。边界报告记录 `logged_out`、旧 access token 为 `401`、应用保留，通知／Inbox／回执未丢失；此次仅涉及一个共享连接。重新登录、显式同步及无额外历史回放仍需验收 |

初次浏览器操作曾进入日常服务页面；随后验收进程在回调落盘前被过早重启，造成页面会话过期。最终保持进程运行后，已确认真实 OAuth 凭据落盘；未将先前的口头登录反馈或单独的“已验证”PAT 标签计为 OAuth 成功。

初次只读运行因验收器缺少隔离 Room 的 opening message 而失败；外部工具首次运行使用了旧本地二进制。修正验收配置、重建工具后复验通过。首轮显式刷新后的负向探针误从错误响应的空 `APIResponse` 读取状态；审计已记录真实 `401`，修正为有界 HTTP 状态检查后，第二次已确认刷新完整通过。这些问题未被计为产品协议失败，也未对未知远端写入进行重放。

## 验收器与复跑

入口为 `internal/room/platform_gitlab_oauth_real_test.go`，受 `e2e` 构建标签及 `TEAMX_G5_PHASE` 双重控制；普通测试不访问真实账号。当前阶段为 `browser`、`read`、`refresh`、`boundary`、`revoked`；旧初始化阶段的结果仅作为历史记录保留。应用配置和登录通过真实 UI 完成。

每次显式提供 `TEAMX_G5_GITLAB_ORIGIN`（HTTPS origin，无凭据、路径、查询或片段），或通过包装脚本的 `--origin` 传入；缺失或格式错误在读取私有安装目录前失败，没有真实实例默认值。`--project` 为本轮 canonical project，不能从示例推断实际授权。专用绝对 `TEAMX_G5_ROOT` 及安装标记检查保持不变。

生产 API 请求只允许已绑定实例的 GET；受控 POST 仅为 OAuth 交换／刷新／撤销。当前验收器没有应用初始化或业务写入入口，不执行 Git push 或 MR 评论。`refresh` 是独占 Store 且没有活跃许可时的显式协议检查；`boundary` 才走并发许可及共享刷新协调。

```sh
# 以下 origin 和 project 均为示例，执行前替换为本轮授权目标。
python3 internal/room/testdata/gitlab_oauth_g5.py browser \
  --origin https://gitlab.example.com --project demo/teamx \
  --root .local/gitlab-oauth-g5

# 登录完成后写 stop-browser 并等待正常退出。同一 Store 不能并行持有。
python3 internal/room/testdata/gitlab_oauth_g5.py read \
  --origin https://gitlab.example.com --project demo/teamx \
  --root .local/gitlab-oauth-g5 \
  --source .local/gitlab-oauth-g5/source-fixture.json

# refresh 会真实轮换令牌；boundary 才观察自然到期。
python3 internal/room/testdata/gitlab_oauth_g5.py boundary \
  --origin https://gitlab.example.com --project demo/teamx \
  --root .local/gitlab-oauth-g5 \
  --source .local/gitlab-oauth-g5/source-fixture.json \
  --logout-after-boundary
```

`--source` 是从既有 InboxEntry 明确选取的 `{source,text}` 私有夹具，保留原生 ID／IID 和实际正文。本次取自日常服务已保存通知，只读原文件；在隔离目录重建订阅和投递身份。它不制造真实新通知。`read` 的通过状态仍明确包含 `remaining_gates_pending`。

该次后台任务已经结束，最终 `boundary-report.json` 状态为 `boundary_and_backend_logout_passed_relogin_pending`，记录一次刷新、revision 4 和后端退出通过。安全报告位于 `.local/gitlab-oauth-g5/<phase>-report.json`，日志为 `.local/gitlab-oauth-g5/boundary.log`；`boundary-process.json` 仅保留历史进程信息。后续复跑时，`observing_real_expiry` 仍只代表观察中，不能计为通过；不重试不确定的刷新／撤销 POST。

报告仅记录必要身份、HTTP 路径／状态、版本、字节数与布尔结论；不记录 OAuth Token、client Secret、授权码、PKCE 材料、Cookie 或完整授权链接。私有运行目录位于忽略列表，不应提交或复制到报告中。

## 本地回归

- `go test ./... -timeout=12m` 通过，Room 包 464.593 秒。
- 相关 OAuth、存储、连接、工具 `-race` 通过；Room 包 39.298 秒。
- `go vet ./...`、`go vet -tags=e2e ./internal/room` 通过。
- 前端 170 项通过；G3 Chromium 桌面／手机夹具登录、Cookie 回调、去除授权码和退出复验通过，页面错误 0。该浏览器夹具不算真实 GitLab 退出证据。
- G5 opt-in／竞态编译与默认跳过检查、Python 包装脚本语法检查通过；当前真实账号读取在进程重启后复验通过。

协议参考：[个人应用 API](https://docs.gitlab.com/api/user_applications/)、[OAuth、PKCE、刷新与撤销](https://docs.gitlab.com/api/oauth2/)。

## 尚未关闭的门槛

自然有效期边界和单连接后端退出已有通过记录；多连接共享授权的真实退出影响范围、重新登录后显式同步及无历史回放、真实新通知自动投递仍待补证。当前应用只有 `api`，没有申请 `write_repository`，因此没有验收 Git-over-HTTPS。图片已验证生产下载路径，浏览器视觉与模型链路尚未实测。

在这些门槛关闭前，不能宣称 OAuth 已全面替代日常 Token 配置；日常服务及其原有 PAT、飞书和房间保持原状。本次没有提交或推送。
