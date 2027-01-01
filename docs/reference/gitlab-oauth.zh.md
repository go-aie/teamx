# GitLab OAuth 管理与验证

个人版和普通用户从[连接 GitLab](../gitlab.zh.md)开始。多用户部署由管理员登记共享应用，每个用户在自己的 Space 中授权。应用所有者与授权用户可以不同。配置应用不会授予任何成员工具权限。

## 登记托管应用

1. 在包含 GitLab 的多用户部署中，按[配置示例](../../.teamx/config.example.toml)设置 `[profile.gitlab]`（旧格式为 `[deployment.gitlab]`）下的 `enabled = true`，正常重启服务。个人版使用空间自己的应用。
2. 在目标 GitLab 登记 confidential OAuth 应用，允许 `api`，回调设为 TeamX 公开 HTTPS 地址加 `/v1/platforms/gitlab/callback`。回调不带 Space 前缀。授权开始时服务绑定用户、空间、应用版本和浏览器会话，重启后未完成的授权须重新发起。
3. 以部署服务账号在仓库外准备私有目录（`0700`）和输入文件（`0600`）。用 GitLab 应用所有者的原生用户 ID、Application ID 和 Secret 替换下列示例值。凭据不得出现在命令行、公开配置或验收报告中。

```json
{
  "version": 0,
  "application": {
    "name": "公司 GitLab",
    "origin": "https://gitlab.example.com",
    "owner_id": 123,
    "client_id": "GITLAB_APPLICATION_ID",
    "secret": "GITLAB_APPLICATION_SECRET"
  }
}
```

在服务所在机器以同一账号运行[管理命令](../../internal/app/builtinplatforms/gitlab/application_control.go)，核对应用状态为 `active`、回调地址匹配、权限范围符合预期。安装版自动使用当前命令所属实例的配置。使用独立二进制或需指定配置时，追加 `--config /absolute/config.toml`。

```sh
teamx access gitlab-applications configure --input /private/path/gitlab-application.json
teamx access gitlab-applications list
```

首次登记由服务生成本地应用 ID。部署 Home 的 `gitlab-applications.json` 保存明文应用凭据，应保护文件及整份备份。用户令牌仍由各自空间保管。升级后检查应用身份、版本和原授权的可用性。

## 轮换、停用与异常恢复

- 先用 `list` 查看受影响的空间授权和在途操作。将原应用公开元数据放回 `application`，外层 `version` 填本次读取的 `application_version`。更新密钥时填写新 `secret`。停用时将 `status` 设为 `disabled`，可省略 `secret` 保留原值，重新启用设为 `active`。使用原 `configure` 命令提交。
- 更换实例、Client ID、所有者、回调或最大权限范围须登记新应用。旧授权不自动转移。本地状态更新和 GitLab 远端撤销分别核验。
- 更新超时先查 `list`。若新版本已保存但旧操作尚未退出，使用 `teamx access gitlab-applications settle --application APPLICATION_ID` 等待原应用结清。保存结果未知时保留文件，重启后重新核实。刷新或撤销请求已经发出但结果不明时禁止直接重发。

## 个人账号隔离验收

[验收器](../../internal/room/platform_gitlab_oauth_real_test.go)使用独立安装和 `127.0.0.1:18089`。先准备授权的测试账号、目标项目、工具和全新的私有安装目录路径。下面用[包装脚本](../../internal/room/testdata/gitlab_oauth_g5.py)运行，替换示例实例和项目。首次由 `browser` 创建目录及标记，后续各步复用同一目录，每次只启动一个进程。

```sh
python3 internal/room/testdata/gitlab_oauth_g5.py browser \
  --origin https://gitlab.example.com --project demo/teamx --root .local/gitlab-oauth-g5
```

在隔离页面配置应用并登录。确认回调落盘后在该目录创建 `stop-browser` 文件，等待进程正常退出。若需验证来源，准备从已授权 InboxEntry 选取的私有 `{source,text}` JSON，保留原生 ID、IID 和正文。

```sh
python3 internal/room/testdata/gitlab_oauth_g5.py read \
  --origin https://gitlab.example.com --project demo/teamx --root .local/gitlab-oauth-g5 \
  --source .local/gitlab-oauth-g5/source-fixture.json
```

- `read` 检查重开后的读取和来源解析。已有材料的再次投递不能证明新通知会自动到达。
- 仅在授权真实令牌操作后，将 `read` 换成 `refresh` 或 `boundary`。前者显式轮换，后者等待自然到期，检查两个 Room 并发读取只触发一次刷新。`observing_real_expiry` 表示仍在观察。只有需要真实退出时才为 `boundary` 追加 `--logout-after-boundary`。
- 检查各阶段的 `<phase>-report.json`。既有单连接样本覆盖自然到期和后端退出。重新登录后的显式同步、无重复回放、共享应用多账号的撤销影响、真实新通知和 Git 仓库权限仍须独立验证。个人账号结果不能替代托管部署验收。
