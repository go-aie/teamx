# OpenCSG 登录

选择 OpenCSG 的多用户部署使用 IAM 的 OAuth／OIDC 授权码登录，选择 `teamx/auth/opencsg`（旧格式为 `provider = "opencsg"`），登录按钮显示「使用 OpenCSG 登录」。TeamX 使用独立应用直接接入 IAM。个人版继续使用原登录方式。无需 IAM 的新部署可选择[内置账号与本机管理](linux-deployment.zh.md#内置账号与本机管理)。

## 应用与部署配置

在 OpenCSG IAM 应用中启用 Authorization Code，登记准确的回调 URL。多用户长期登录还需为应用启用 Refresh Token／offline access，按 IAM 应用要求完成 consent。TeamX 请求 `openid profile offline_access`，使用每次登录独立的 `state`、nonce 和 S256 PKCE。应用有 Client secret 时同时使用 `client_secret_post`；只有确实配置为公共客户端时才省略 secret 文件。

以下为使用生产 IAM 的示例模板，替换公开入口、Secret 路径和 Client ID 后写入私有配置，服务配置文件应为 `0600`：

```toml
[server]
listen = "127.0.0.1:8088"
access_mode = "proxy"
public_base_url = "https://assistant.example.com"
trusted_proxies = ["127.0.0.1"]

[profile]
version = 1
bundles = ["managed"]

[[profile.instances]]
id = "login"
plugin = "teamx/auth/opencsg"
[profile.instances.config]
issuer = "https://iam.opencsg.com"
client_id = "REPLACE_WITH_TEAMX_CLIENT_ID"
client_secret_file = "/srv/teamx-example/home/home/auth/opencsg-client-secret"
allow_all_authenticated = true
session_max_age = "168h"
```

`client_secret_file` 是运行 TeamX 的机器上的绝对路径。文件只保存 secret 本身，必须是 `0600` 的普通文件，不能是符号链接；由运行服务的账号读取。示例服务账号为 `teamx`。不要把 secret 写入仓库、授权 URL、命令参数、模型环境变量或 Space 设置。源码不会自动读取仓库根目录的 `.env`。

`allow_all_authenticated = true` 允许通过该应用身份验证的账号准入；若只允许指定账号，删除此项并设置 `allowed_subjects = ["已验证的 OIDC sub"]`。`sub` 来自已验证的 ID token，不是邮箱或昵称。

OpenCSG IAM 中登记的回调为：

```text
https://assistant.example.com/v1/access/sso/callback
```

`state` 单独传递且必须原样返回，不加入固定回调白名单，不设为固定字符串。TeamX 验证 ID token 的签名、issuer、audience、有效期和 nonce；浏览器 Cookie 与一次性 state 仍由现有宿主登录事务管理。secret、授权码和原始 ID token 不进入用户目录或业务会话。宿主将可续期 Grant 私有保存在部署 Home 的 `auth/browser-sessions.json`，不向 Space、模型或浏览器下发 IAM token。

## 现有身份和模型

持久化认证来源仍为 `opencsg`，实例名不参与身份或会话绑定。旧格式沿用 `[deployment.authentication]` 和 `[deployment.model]`，请勿混入 Profile。参见[新旧字段对照](installation.zh.md#应用配置与旧格式对照)。既有部署继续沿用原 Home，日常发布使用 `service upgrade` 并保留一致备份；配置、UserID、OIDC sub、SpaceID、停用状态、模型凭据和平台授权继续使用原目录。Secret 文件按配置中的实际路径读取，无需因示例文件名不同而移动。

启动要求身份目录中的 provider／authority 与配置的 `opencsg`／IAM issuer 一致；不再自动改写旧 provider 名称或身份快照，不按邮箱或昵称合并账号。未完成改名的旧配置或身份目录应先使用包含迁移能力的版本完成升级；恢复旧备份时使用对应版本。

OpenCSG broker 登录已移除，不接受 `login_origin` 或 `jwt_token`／`jwt` 回调。

### 首次配置模型

登录只需完成 IAM 认证并通过本地准入检查。首次准入会预留默认空间 ID。从首页登录后，页面会继续进入个人空间。仅登录、续期或重启不会创建空间或验证模型。登录方式不决定预填的网关和模型。要沿用原 OpenCSG 预设，请在部署配置中显式添加以下内容，其他网关见[多用户模型预填](linux-deployment.zh.md#多用户模型预填)。

```toml
[profile.model]
base_url = "https://ai.space.opencsg.com/v1"
model_id = "deepseek-v4.1-flash-1017"
api_key_url = "https://opencsg.com/settings/api-keys"
```

已配置模型的空间保持不变。使用上述配置时，空空间首次设置会用已保存的本人 AI Gateway Key 自动验证默认模型。没有密钥时，点击「[获取 API Key](https://opencsg.com/settings/api-keys)」，在新标签页查看或创建本人的 Key，回到 TeamX 粘贴并点击「验证并开始使用」。验证和聊天消耗本人额度。手动填写的 Key 保存在当前空间的模型凭据库中。更换网关时需自行提供该网关的密钥。

### 选择 OpenCSG Auto

安装版本包含 Auto 插件时，首次设置模型或从「设置 → 模型 → ＋」添加模型时，点击「模型 ID」旁的「使用 OpenCSG Auto」。TeamX 会填好接口地址、协议和模型 ID（`auto`），并预选「均衡」。也可以改选「经济」或「高质量」。首次设置可沿用同一接口地址和协议下的预填密钥，新增模型需要填写 API Key。验证和使用会消耗本人额度。

添加后，在 Agent 的模型选择器中选用，或将它设为默认模型。已有模型不会自动切换。手动输入 `auto` 时，只有接口地址和协议也匹配才会显示自动路由，默认「不指定」会保留原请求方式。改填其他模型 ID 时，表单会清除路由档位。

### 可选的 Hub 自动获取

仅在确认 Hub 接受该 IAM 应用的 access token 后，才追加以下实例。旧格式只在 `[deployment.authentication]` 中增加同名的 `hub_origin`。如果只要公开预填，省略整个网关实例。

```toml
[[profile.instances]]
id = "gateway"
plugin = "teamx/model-gateway/opencsg"
[profile.instances.config]
hub_origin = "https://hub.opencsg.com"
```

登录时 TeamX 核对 IAM userinfo 与已验证 ID token 的 `sub`、本地准入和停用状态。Hub 无法访问或缺少模型 Key 均不影响登录。

启用后，仅当部署预填上述网关、用户进入本人空间的首次设置、没有可用的本人 Key 且没有既有验证操作时，页面才发起 `POST /v1/setup/gateway`。宿主使用当前登录会话的有效授权，获取本人 namespace 下启用的 `aigateway` 内置 Key。并发请求共用一次获取，不重复交换授权码。获取或保存失败时可手动填写 Key，或重新登录后再进入设置。验证失败后按页面提示重试，刷新页面不会重复提交验证。

重新登录不会检查已保存 Key 的远端状态或同步 Hub 轮换后的 Key。若 Key 已失效，请在模型设置中更新。会话续期不读取模型 Key，也不验证或修改模型。Room、模型调用和平台授权不使用 IAM token。

发行版的 Linux／SRT、多用户组合及生产发布门槛保持原有约束，配置样例不代表已经部署或通过完整验收。

## 从分享链接登录

从[只读分享会话](conversations.zh.md#只读分享会话)进入时，使用同一套 OpenCSG 准入规则。请在原标签页内完成登录。TeamX 只向身份服务提供常规登录参数，分享凭据不会进入回调地址。登录后回到原分享并重新核对访问权。若登录超过 5 分钟或登录后未回到原分享，请在已登录的浏览器中重新打开原链接。若提示「此分享已不可用」，请联系分享者核对链接状态。

在分享页阅读消息、查看任务、预览或下载交付文件时，TeamX 不会创建个人空间、获取 AI Gateway Key 或验证模型。会话续期也不会触发这些操作。从分享页点击「进入我的空间」后，首次设置才会按[网关配置](#可选的-hub-自动获取)准备密钥和验证模型。已有空间沿用原设置。

## 独立登录验证

认证探针复用正式登录事务和 Provider，只保存不含凭据的身份收据，不登记业务用户或发放业务会话：

```sh
TEAMX_OPENCSG_ACCEPTANCE_CONFIG=/absolute/private/config.toml \
TEAMX_SSO_ACCEPTANCE_HOME=/absolute/fresh/private/receipt-directory \
TEAMX_SSO_ACCEPTANCE_LISTEN=127.0.0.1:18090 \
TEAMX_SSO_ACCEPTANCE_ORIGIN=https://assistant.example.com \
go test -tags=e2e ./internal/room -run '^TestOpenCSGSSOLoopback$' -v -count=1 -timeout=35m
```

配置须为 `0600` 的普通文件，`TEAMX_SSO_ACCEPTANCE_HOME` 须尚不存在。使用公开 origin 时，需要将该 origin 的探针入口和回调路由到此监听端口，并保留 Host／可信代理合同；仅运行命令不会改变现有服务或代理。不设置公开 origin 时，使用监听地址作为回调，必须另在 OpenCSG IAM 登记对应的字面 loopback 回调 URL。

探针最多等待 30 分钟，只有浏览器完成授权、TeamX 验证身份并保存收据，才计为真实登录通过。仅核对应用凭据、看到 OpenCSG 登录页面或完成本地替代服务测试都不等于完整登录验收。

## 会话期限、续期与升级

多用户 OpenCSG 的 `session_max_age` 默认 `168h`，必须为正 duration，最长 `720h`。这是从登录开始计算的绝对期限，刷新、请求和重启均不延长；缩短配置会在重启时缩短现有会话，调大配置只对重新登录生效。不设置闲置超时，不收集点击、输入或滚动活动。

宿主每次远端复核最多授予 1 小时检查窗口，且不晚于当前 access token 到期；由可见页面最长提前 10 分钟复核，短 TTL 使用窗口的四分之一作为提前量，需要时才刷新令牌。关闭／隐藏页面不持续轮换，下次访问按需恢复。同会话的多标签页请求合并为一次续期。页面不直接持有 IAM access／refresh token。

`GET /v1/access/session` 和同源 `POST /v1/access/session/renew` 返回 `absolute_expires_at`、`verified_until`、`usable_until`、`renew_after`、`renewal_supported` 等无凭据元数据。网络超时、429、IAM 5xx 等临时故障在原复核期限后允许固定 5 分钟宽限，且不超过当前 access token 和登录绝对期限；按带抖动的 1s、5s、15s、30s 退避自动重试。宽限截止时间由已保存的 `verified_until` 计算，重试和重启均不延长；重启后须再次检查，只有确认临时失败才重新允许原固定宽限内的访问。客户端配置错误、存储失败、明确撤销、身份不一致和本地停用不适用宽限。

前端在服务端已授予的 `usable_until` 内静默重试后台复核，保持正常操作。超过宽限仍失败才返回 503、提示并暂停新业务操作，保留页面和草稿；后台继续重试，恢复后自动解除限制。首页和 Space 导航失败返回无用户数据的恢复页面，自动检查会话，恢复后重新加载原位置，不直接显示 JSON。SSE 使用同一 `usable_until` 截止时间建立固定 lease，到期重连并重新读取业务状态；既有 lease 不延期。401 才要求重新登录。业务 POST 不自动重放。

`auth/browser-sessions.json` 的多用户格式升级为 v3，文件包含可用 IAM 凭据，必须为运行服务账号持有的 `0600` 普通文件，目录私有；查看、复制及备份应按凭据处理。升级会原子清除合法 v2 多用户登录，用户需要重新登录一次；保留 User、Space、模型 Key 和平台连接。个人版保持原格式和登录语义。每用户最多 4 个浏览器会话，超出时淘汰该用户最早创建的会话；全部署最多 256 个且文件不超过 16 MiB，超限明确拒绝新登录。

普通退出只撤销当前浏览器会话和对应流，不停用用户、不停止后台 Agent，不执行 IAM 全局登出。管理员本地停用仍增加 AuthVersion 并撤销所属运行时。IAM 明确 `invalid_grant`、userinfo 拒绝或身份不一致时撤销相关浏览器会话；账号冻结及全局登出的远端传播尚需实测，不承诺 discovery 未证明的传播时限。

轮换后先保存最新凭据，再复核 userinfo 并发布新检查期限。轮换后保存失败会隔离该会话；快照提交结果不确定时暂停本进程浏览器认证，需受控重启并重新读盘恢复，不能在线替换 writer 或重置业务目录。回退到旧二进制前应停服并使浏览器登录快照失效，然后重新登录；不要恢复旧 refresh token 来尝试恢复登录。

真实 IAM 刷新与 Linux 安装组合须单独验收。既有登录成功和模拟续期不能证明自然到期后的会话仍可使用。
