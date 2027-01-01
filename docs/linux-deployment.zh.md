# Linux 打包、部署与升级

本文供维护者准备 Linux 服务器和执行后续运维。通用安装参数见[安装与运行](installation.zh.md)，发布流程见[正式发行指南](../packaging/releasing.zh.md)。

**当前交付的是开发验收环境。** `linux-amd64 standard` 的原生打包、systemd、HTTPS、OpenCSG 登录、首次模型验证与同模式升级已有实机证据；S5a 正式出口、最终生产候选及所选前置验收尚未关闭。正式 `release` 构建仍拒绝多用户启动。下面给出服务器操作路径；多用户部分当前用于明确选择的 `dev`／`dev-*` 验收包，不能通过改版本名或配置绕过生产门槛。

## 1. 构建输入与目标机

Linux amd64 的 `standard` 和 `opencsg` 开发包都可以选择 SRT。默认的 standard 提供 GitLab 和飞书。需要 Scion 或 OpenCSG Auto 档位时，将下面构建和归档示例中的 `standard` 换成 `opencsg`。OpenCSG 登录和个人 Gateway Key 两种包都支持。

发行矩阵默认 Linux 基线仍为 Ubuntu 24.04／glibc 2.39；SRT 合同另包含 Ubuntu 22.04／glibc 2.35，已在本轮 Ubuntu 22.04.5 原生 amd64 主机验证。不要将这一结果推广为其他发行版、Alpine/musl 或 Linux ARM64 的多用户验收通过。

区分两台机器的要求：

| 机器 | 要求 |
| --- | --- |
| 构建机 | 匹配的原生 Linux amd64 环境；Go 1.27.1、Node（打包锁为 26.13.1）、Git、curl、tar、xz；足够的模块／npm 缓存和磁盘空间 |
| 运行机 | 所选 Ubuntu／glibc 基线、systemd；安装管理使用 sudo，核心以专用普通账号执行；运行完整归档无需预装 Go 或 Node |
| 选择 SRT 的运行机 | 固定宿主工具和动态库、服务账号可用的 user／mount／PID／IPC／network namespace、seccomp、procfs；实际检查失败拒绝启动，不降级原生 |

构建和运行可以使用不同主机，运行机仍须满足产物及执行合同。构建过程不从构建机复制系统库来补齐任意目标系统。不要在 macOS 上仅设置 `GOOS` 或 `--target` 就把交叉编译的单个二进制当作完整 Linux 分发包。

先将本阶段要交付的**公开实现及固定依赖文件**完整纳入源码提交，再从该提交构建。当前工作区含未提交／未跟踪实现，不能认为主仓 HEAD 已包含当前 alpha 的全部代码。alpha 的包来自独立验收快照仓库，不是正式 tag。构建树不复制 `.teamx/`、`.env`、运行数据、模型 Key 或平台登录资料。

## 2. 原生打包与校验

以下命令在 Linux amd64 的完整源码目录执行，普通构建账号须能写入示例目录。替换输出路径，使用新的输出目录，构建期间不改源码：

```sh
TEAMX_BUILD_ROOT=/srv/teamx-build
TEAMX_BUILD_OUTPUT="$TEAMX_BUILD_ROOT/dist/$(date -u +%Y%m%dT%H%M%SZ)"
mkdir -p "$TEAMX_BUILD_ROOT/cache" "$TEAMX_BUILD_ROOT/dist"

./scripts/package.sh --channel dev --target linux-amd64 --profile standard \
  --cache-dir "$TEAMX_BUILD_ROOT/cache" --output-dir "$TEAMX_BUILD_OUTPUT"
```

成功产物包括 `.tar.gz`、同名 `.sha256` 和 `-report.json`。开发版本会标记源码 commit／dirty 状态。完整归档包含 TeamX、包内 Node／DSH、团队模板、glab、lark-cli 及这个目标的 SRT 资源；不包含 Git 完整运行时或私有账号。

缓存齐全后可追加 `--offline`。首次准备缓存使用正常联网构建；离线模式缺少固定归档、目标 npm 缓存或 Go 模块时明确失败，不会自行换成其他版本。Go 缓存可通过标准 `GOMODCACHE`／`GOCACHE` 配置到容量足够的磁盘。

将同批次归档、同名摘要和报告传到运行机，例如 `/srv/teamx-delivery`，保留原文件名；不要混用不同构建的文件。将下列文件名替换为实际产物，校验时位于归档目录：

```sh
cd /srv/teamx-delivery
sha256sum -c teamx-dev-COMMIT-linux-amd64-standard.tar.gz.sha256
```

同时核对可信构建记录中的摘要、源码版本、目标／包型和报告 `status`。同一目录里的归档与摘要都被替换时，二者相符不能证明来源可信。需要独立重跑归档检查时，在源码目录执行：

```sh
./scripts/package-smoke.sh /srv/teamx-delivery/teamx-dev-COMMIT-linux-amd64-standard.tar.gz \
  --report /srv/teamx-delivery/recheck.json
```

归档 smoke 覆盖 inventory／权限／依赖、初始化和受控 ACP fixture；不代表真实模型、浏览器、SSO、平台账号或完整备份恢复已通过。

正式版本仅在所选发布门槛关闭、源码已纳入提交、工作区干净、`vX.Y.Z` tag 精确指向 HEAD 后构建：

```sh
./scripts/package.sh --channel release --version vX.Y.Z \
  --target linux-amd64 --profile standard \
  --cache-dir /srv/teamx-build/cache --output-dir /srv/teamx-build/dist/vX.Y.Z
```

此命令不创建 GitHub Release。推送 tag 会触发公开发布，按[正式发行指南](../packaging/releasing.zh.md)单独操作；本文不要求为验收推送 tag。当前多用户生产门槛仍关闭，成功组包也不能使正式版本支持多用户。

## 3. 新运行机准备

下面使用 `/opt/teamx` 存放程序、`/var/lib/teamx` 存放私有配置与数据、`/usr/local/bin/teamx` 作为稳定命令。三者用途不同，安装根与 home 不得互相包含。既有安装沿用登记路径；不要直接套用新装命令转换个人数据或抢占另一实例的 `teamx.service`。

选择 SRT 时，按宿主安装**同一组**固定依赖：

```sh
# Ubuntu 22.04 amd64
sudo apt-get install bubblewrap=0.6.1-1ubuntu0.3 socat=1.7.4.1-3ubuntu4 ripgrep=13.0.0-2ubuntu0.1 \
  libstdc++6 libgcc-s1 libatomic1 libcap2 libselinux1 libpcre2-8-0 libssl3 libwrap0 ca-certificates

# Ubuntu 24.04 amd64：仅在这一宿主使用此组
sudo apt-get install bubblewrap=0.9.0-1build1 socat=1.8.0.0-4build3 ripgrep=14.1.0-1 \
  libstdc++6 libgcc-s1 libatomic1 libcap2 libselinux1 libpcre2-8-0 libssl3t64 libwrap0 ca-certificates
```

对应合同为 [runtime.lock.json](../packaging/srt/runtime.lock.json)，归档中是 `share/teamx/srt-runtime.json`。它包含固定 `.deb` 来源／摘要、程序摘要、库和内核要求。软件源找不到固定版本时，使用合同中的可信包和摘要准备依赖，不改装 `latest` 或跳过检查。不要同时执行两组安装命令。

系统库更新可能使既有执行描述的摘要失效；升级宿主库前也要安排停服、备份和恢复验证。不要通过降低 namespace、capabilities 或路径检查使启动通过。

规划域名、DNS 与 HTTPS 代理。TeamX 保持 loopback 监听，公开 80／443 与证书由代理管理员配置；安装器不修改 DNS、Caddy 或防火墙。

## 4. 首次配置与安装

在目标机创建仅管理员可读的 `/srv/teamx-secrets/initial.toml`，目录 `0700`、文件 `0600`。以下是 OpenCSG 多用户开发验收配置。已有 `[deployment]` 可直接升级，请按[新旧字段对照](installation.zh.md#应用配置与旧格式对照)沿用同一套写法。新格式无需 `[deployment]`，两节不能同时出现。选择[内置账号](#内置账号与本机管理)时保留相同的 HTTPS 和多用户设置，将整个认证节换成下文的本地配置。

```sh
sudo install -d -m 700 /srv/teamx-secrets
sudoedit /srv/teamx-secrets/initial.toml
sudo chmod 600 /srv/teamx-secrets/initial.toml
```

```toml
[server]
listen = "127.0.0.1:8088"
access_mode = "proxy"
public_base_url = "https://assistant.example.com"
trusted_proxies = ["127.0.0.1"]

[profile]
version = 1
bundles = ["managed"]
# 新装默认允许登录分享。如需禁止，取消下一行的注释。
# conversation_sharing = "off"

[[profile.instances]]
id = "login"
plugin = "teamx/auth/opencsg"
[profile.instances.config]
issuer = "https://iam.opencsg.com"
client_id = "REPLACE_WITH_TEAMX_CLIENT_ID"
client_secret_file = "/srv/teamx-opencsg/client-secret"
allowed_subjects = ["REPLACE_WITH_VERIFIED_SUBJECT_UUID"]
# 明确向所有通过所选认证源验证的账号开放时启用：
# allow_all_authenticated = true
```

域名、端口、OpenCSG IAM 应用和稳定 subject 必须换成实际值，具体要求见 [OpenCSG 登录](opencsg-login.zh.md)。安装前准备服务账号可读的私有 Secret 文件及目录，文件权限为 `0600`；示例放在新 Home 之外以便首次安装读取，此外部凭据需单独备份。subject 来自受保护身份验证，不是昵称。默认仅名单准入；显式开启 `allow_all_authenticated` 后，其他已认证账号也可注册，每人先预留独立的默认空间 ID。

两种账号从首页登录都会自动进入本人空间。仅登录、查询会话或续期不会创建空间、获取模型 Key 或验证模型。已有登录但尚无空间时，点击「进入我的空间」才创建默认空间。空间限额在创建时检查，达到限额仍能登录。账号与登录会话的限制照常生效。

重启、恢复账号和升级不会为仅登记的用户补建空间，已发布空间继续按原状态恢复。**回退到旧版前**请核对空间容量和模型预设。旧版启动时可能为已登记的外部用户补建空间并触发默认模型验证。

### 多用户模型预填

OpenCSG 登录和内置账号都可以使用同一套部署预设。新装时写入 `initial.toml`，已有部署在部署根目录的 `config.toml` 中设置，重启后生效。以下为 Holdtecs 示例。

```toml
[profile.model]
base_url = "https://ai.holdtecs.com/v1"
model_id = "deepseek-flash"
api_key_url = "https://ai.holdtecs.com/keys"
```

三个字段均可省略。首次设置时，已填的接口地址和模型 ID 会显示在摘要中，用户可点击摘要修改。只填地址时还需填写模型 ID 和本人密钥。省略整节时由用户自行填写。更改预设不会覆盖空间已保存的模型。个人版请省略此节。

`api_key_url` 是用户查看和创建密钥的 HTTPS 页面，可以和模型接口使用不同域名。首次设置、添加模型或更换密钥时，只有当前接口地址与 `base_url` 匹配，才显示「获取 API Key」。未配置地址或链接时不显示。此节会展示给用户，请勿写入密钥或含凭据的链接。模型服务仍需单独登记 `--srt-endpoint`，例如 `https://ai.holdtecs.com`。

**升级原 OpenCSG 部署**时，如需保留原先的预填和获取密钥入口，请在升级前准备好下列配置，切换到支持此节的版本时加入。只选一组预设。

```toml
[profile.model]
base_url = "https://ai.space.opencsg.com/v1"
model_id = "deepseek-v4.1-flash-1017"
api_key_url = "https://opencsg.com/settings/api-keys"
```

使用 OpenCSG 登录并选择上述网关时，进入空空间的首次设置后，如有本人网关 Key 且预填了模型 ID，TeamX 会自动验证。其他网关须由用户填写密钥。验证和聊天消耗本人额度。

如需启用[可选的 Hub 自动获取](opencsg-login.zh.md#可选的-hub-自动获取)，请先确认 Hub 接受 IAM 应用的 access token。已启用的部署若要改用手动填写，请备份私有配置，移除整个网关实例（旧格式只移除 `hub_origin`）后重启服务，保留原有用户、空间和凭据目录。

上述 OpenCSG 网关与模型组合使用文本和图片输入、`reasoning_effort = "off"`，并以 system 兼容不支持 developer 的网关。它和手动配置的 `openai-completions` 模型共用[上下文窗口与输出上限](agent-runtime.zh.md)的默认值，分别为 `context_window = 1000000` 和 `max_tokens = 32768`。已有模型显式填写的值保持不变。若网关限制更低，请在模型设置中填写实际容量。

个人版与 Linux 多用户版统一开放空间切换器中的“新建空间”和“管理空间”，支持改名、归档和恢复；重置继续使用原设置入口。多用户只能查看、管理自己的空间，每用户空间数、运行空间数及 Session 容量沿用 `profile.resources` 限额。各空间独立保存模型配置和平台连接；Linux 多用户飞书使用空间私有凭据，页面不显示个人版“仅默认空间可用”的提示。无需迁移已有用户或空间，重新构建部署后生效。

多个空间同时验证时，会有界等待共享 DSH 验证槽位；仅重试尚未开始执行的 `admission/busy`，不自动重放已进入执行或清理失败的验证。

个人部署只保留 `[profile]`、`version = 1` 和 `bundles = ["personal"]`，按需保留 `[server]`；可省略下面的 SRT 参数以使用默认 native。个人与多用户必须使用各自的新业务根，修改模式不会迁移旧数据。

使用**已校验归档内的安装器**。以下命令中的归档名替换为实际值，且同名 `.sha256` 留在旁边：

```sh
TEAMX_ARCHIVE='/srv/teamx-delivery/teamx-dev-COMMIT-linux-amd64-standard.tar.gz'
TEAMX_ARCHIVE_NAME=$(basename "$TEAMX_ARCHIVE" .tar.gz)
tar -xOf "$TEAMX_ARCHIVE" "$TEAMX_ARCHIVE_NAME/install.sh" > /srv/teamx-delivery/install.sh

sudo bash /srv/teamx-delivery/install.sh --archive "$TEAMX_ARCHIVE" \
  --server-root /opt/teamx --home /var/lib/teamx --bin-dir /usr/local/bin \
  --user teamx --deployment-config /srv/teamx-secrets/initial.toml \
  --execution srt \
  --srt-endpoint http://127.0.0.1:8088 \
  --srt-endpoint https://ai.space.opencsg.com
```

多用户必须选择 SRT。安装器按登记和物理 release 生成 `execution/<release>.json`，使用 Profile 时无需在 TOML 中记录该路径。请勿添加 `[profile.execution]`。`--srt-endpoint` 是精确 origin，须包含固定内部回调和所有计划使用的模型上游和 Scion origin；模型 UI 中的 Base URL 可以包含 `/v1`，此参数不带路径、凭据或通配符。安装后不能靠重装／普通升级扩展执行方式与端点授权，需要另行规划受控变更。

安装器创建或复用专用普通账号，校验完整包、宿主依赖和真实 namespace，准备私有 home、安装登记、执行描述与 systemd，并启动认证检查。无需先运行 `start init`；不要以 root 长期运行 `serve`。同一稳定命令和固定服务名只管理一个登记实例。

### 多用户版成员联网

管理员在部署根目录的 `config.toml` 中统一设置所有空间的 SRT 成员联网范围。新装时也可写入 `initial.toml`。省略整节即保持原有限制。个人部署请省略此节。

只允许访问指定网站时，可以这样配置。

```toml
[profile.network]
policy = "allowlist"
allowed_domains = ["docs.example.com"]
```

| `policy` | 成员会话的额外访问范围 |
|---|---|
| `restricted`（默认） | 无。只使用本次执行获准的基础端点。 |
| `allowlist` | 仅允许 `allowed_domains` 中的精确域名，至少填写一个。子域名分别列出，填写 ASCII 域名，不带协议、端口、路径或通配符。 |
| `public` | 允许公网域名。所有成员及其运行的程序均可向外部网站发送数据，启用前请确认部署允许这一范围。 |

只有 `allowlist` 可以填写 `allowed_domains`。额外访问经 SRT 代理，限域名的 TCP 80、443 端口。直接 IP、回环、内网地址和宿主网卡地址不在额外授权内。客户端需要支持代理。策略不限制 HTTP 方法或路径，不能用来授予只读权限。

模型和 TeamX 回调仍需单独登记 `--srt-endpoint`。模型探测、平台命令和仓库命令不继承额外授权。

**修改策略前先安排会话切换。** 服务重启后读取新配置。有效授权发生变化时，旧会话无法按新策略直接恢复。需要保留私有上下文时请维持原配置，否则可在结清原任务后[显式轮换会话](agent-runtime.zh.md#正常恢复与显式轮换)。轮换不迁移私有上下文。无需修改安装登记或 SRT 描述文件。

### 模型网关搜索和网页抓取

个人版和多用户版都在验证模型时自动识别[搜索和网页抓取](conversations.zh.md#dsh-搜索和网页抓取)，无需单独配置。以 OpenAI 兼容的 `https://gateway.example/v1` 为例，TeamX 在 DSH 的验证环境中使用该模型的密钥，分别请求 `POST /v1/tools/search` 和 `POST /v1/tools/fetch`，只启用通过验证的接口。

SRT 仍需登记模型的 `--srt-endpoint`，上例为 `https://gateway.example`。无需为这两个工具开放公网。即使使用 `restricted`，网关也可以代为访问网页。SRT 域名策略只约束成员直接发起的连接，网关接受哪些搜索请求、允许抓取哪些网址由网关控制。

## 5. HTTPS 与用户登录

宿主原生 Caddy 示例（替换域名与端口，保留其他站点）：

```caddyfile
assistant.example.com {
    reverse_proxy 127.0.0.1:8088 {
        header_up -X-Forwarded-Host
        header_up -Forwarded
    }
}
```

```sh
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

保留公开 Host，代理传递 HTTPS 信息；TeamX 仅信任配置中的代理来源。若 Caddy 在容器里，`127.0.0.1` 指向容器自身，须另外设计容器到宿主 loopback 的受控上游。当前 alpha 的 bridge／socket 转发是该主机专用配置，不应照搬到另一台机器。

OpenCSG 多用户部署统一使用 OpenCSG IAM 独立应用，登记准确回调 `https://assistant.example.com/v1/access/sso/callback`，保留动态 `state` 参数。登录路径为 TeamX → OpenCSG IAM → TeamX；配置 `hub_origin` 后，在个人空间首次设置时按需取得本人模型 Key。个人版登录不受此项影响，其他用户管理方式继续通过认证 Provider 扩展。部署配置与身份目录统一使用 `opencsg`，启动时校验 provider／issuer 一致性，不自动改写身份。日常升级沿用原 Home、用户、空间和 Secret 路径。不要把聊天中的旧授权链接或回调 token 当作可复用登录入口。

安装后检查：

```sh
sudo /usr/local/bin/teamx service status --server-root /opt/teamx
sudo /usr/local/bin/teamx service logs --server-root /opt/teamx --lines 100
systemctl is-active teamx.service
systemctl is-enabled teamx.service
curl -fsS https://assistant.example.com/v1/access/method
```

`service status` 应认证到正确 installation ID；多用户控制面 `ready` 表示可以登录，不表示每个空间已配置模型。用浏览器完成所选方式的登录，在本人空间验证模型的文本和工具调用，再检查消息、空间与业务权限。多用户部署 token 仅用于本机管理，不能填入网页当作业务用户登录。

### 内置账号与本机管理

新建 Linux 多用户部署时可以选择内置账号。安装前将第 4 节示例中的整个认证节替换为以下内容。保留 `bundles = ["managed"]`、HTTPS 代理和 Linux SRT 配置，将安装命令中的模型端点换成实际使用的模型服务 origin。已初始化 Web 管理员或已登记用户的实例不能直接切换认证来源。

```toml
[[profile.instances]]
id = "login"
plugin = "teamx/auth/local"
# [profile.instances.config]
# session_max_age = "168h"
```

无需 IAM 应用、回调、Hub、外部准入名单或 Gateway Key。服务启动后，在部署机上以服务账号运行以下命令。也可以直接[初始化 Web 管理员](#web-用户管理)，在浏览器中创建用户。

`teamx access --help` 可查看各类命令。安装版通过当前 `teamx` 所属的安装登记定位 `config.toml`，支持自定义安装根和数据目录。以下示例使用默认命令路径和服务账号。

```sh
sudo -u teamx /usr/local/bin/teamx access users create --name alice
sudo -u teamx /usr/local/bin/teamx access users list
```

需要指定实例时，请在命令末尾加 `--config FILE`，例如 `teamx access users list --config /srv/teamx/config.toml`。显式路径优先。独立二进制或安装登记不一致时，命令会提示核对配置，不会从工作目录或其他安装中猜测目标。

账号名唯一，使用 1 至 64 个小写英文字母、数字、点、下划线或连字符，首字符为字母或数字。重复创建同名账号会被拒绝。创建命令只显示一次初始密码（输出字段 `token`）。请将账号名和初始密码私下交给对应用户，避免把命令输出写入日志。

用户在 HTTPS 登录页填写账号名和密码。原有令牌和管理员发放的初始密码也可直接粘贴到密码框，账号名可留空。从首页登录后按页面提示配置模型与平台连接。

打开「设置 → 安全」，核对登录账号并点击「修改密码」。可以复制自动生成的新密码，也可以手动填写。请妥善保存新密码，点击「保存更改」，再输入当前密码确认。「通用」里的显示名称仅在当前浏览器生效，不影响登录账号。新密码为 12–256 个字符，可使用英文字母、数字、空格和符号，首尾不能有空格。服务仅保存加盐的密码摘要。保存后原令牌或旧密码失效，所有设备须用**账号名和新密码**重新登录。改密会撤销旧会话、事件流和执行凭据，重启该用户原先运行的空间。若提交后连接中断，先尝试用新密码登录，必要时联系管理员核对。

浏览器会话默认有效 7 天，最长 30 天，修改有效期后原会话需要重新登录。每用户最多保留 4 个会话，超出时撤销本人最早的会话。退出仅结束当前会话。

后续操作使用 `list` 返回的稳定 `id`。按需单独运行对应命令。

```sh
user_id='替换为列表中的 owner_...'
sudo -u teamx /usr/local/bin/teamx access users reset --user "$user_id"
sudo -u teamx /usr/local/bin/teamx access users disable --user "$user_id"
sudo -u teamx /usr/local/bin/teamx access users enable --user "$user_id"
```

- `reset` 发放新的初始密码，覆盖原有密码或令牌。会话撤销和空间重启与本人改密相同。用户 ID、空间归属和停用状态保留。初始密码只显示一次。
- 如果创建或重置时连接中断、输出丢失，先用 `list` 核对账号名、ID、状态和 `auth_version`。若 `requires_restart` 为真，先重启服务再核对。已建账号的密码无法找回，确认后显式重置。若提示旧任务尚未结清，请先核对服务状态。
- `disable` 停用用户并归档其空间。结清尚未完成时 `enable` 会被拒绝，检查服务状态并重试停用。重新启用后，用户可登录并在“管理空间”中恢复所需空间。

**永久删除无法撤销。** 仅限已停用且任务已结束的内置账号。用 `list` 核对 ID 和账号名后，执行 `sudo -u teamx /usr/local/bin/teamx access users delete --user "$user_id" --name alice`。请将 `alice` 替换为目标账号名。

删除会清除该用户在本部署内的全部私有空间、消息、模型和平台凭据，并释放目录登记。外部工作目录、第三方平台上的数据和授权、已有备份及浏览器本地数据不在清理范围内。完成后可重新创建同名账号，新账号使用新的 ID 和默认空间。若删除中断，请刷新列表核对。状态为 `deleting` 时不能恢复登录或重置密码，修复服务或存储问题后，用原 ID 和账号名继续删除。若 `requires_restart` 为真，请先重启服务。

OpenCSG 部署也可使用 `list`、`disable` 和 `enable`。创建、密码管理和永久删除仅适用于内置账号。两种部署的浏览器均不使用本机部署管理令牌。

#### Web 用户管理

仅 `provider = "local"` 的多用户部署提供 `/admin`。只用本机 CLI 管理用户时可以跳过初始化。需要 Web 管理时，在服务启动后用服务账号运行一次以下命令。`access init` 用于停服时初始化或修复本机访问凭据，Web 管理员令牌由 `access web-admin init` 单独发放。

```sh
sudo -u teamx /usr/local/bin/teamx access web-admin init
```

命令只显示一次独立的管理员 `token`，服务仅保存摘要。重复执行 `init` 不会替换已有令牌。请妥善保存令牌，打开部署的 HTTPS 地址（例如 `https://assistant.example.com/admin`），输入管理员令牌登录。请勿输入本机部署管理令牌或普通用户密码。

可查看用户列表、创建用户、重置密码、停用和恢复用户。停用后点击「删除」，输入账号名，再点击「永久删除」确认。删除中断后可在原账号行点击「继续删除」。操作与 `access users` 共用同一份用户目录和撤权流程。创建和重置时，请在关闭对话框前保存初始密码。若发放中断，先刷新列表核对账号名、ID、状态和认证版本，确认初始密码遗失后再重置。管理会话不能访问业务空间、平台凭据或本机部署接口。**管理员可以重置并取得任意用户的新初始密码，请仅向可信管理者授予此权限。**

“退出管理”只撤销当前管理会话。管理会话最多保留 4 个，有效期为 1 小时或更短的 `session_max_age`，服务重启后需重新登录。遗失管理员令牌或需要撤销全部管理会话时，在部署机执行下列命令。普通用户的密码和会话不受影响。

```sh
sudo -u teamx /usr/local/bin/teamx access web-admin reset
```

若管理员令牌发放结果不确定，请先核对服务状态，按提示重启服务。首次初始化可以重试 `init`，若已初始化且未取得令牌，请显式执行 `reset` 更换令牌。

### 可选的私有远程 Worker

私有 Worker 复用 TeamX 主站的 HTTPS 地址、证书和反向代理。无需为设备开放额外端口或分发站点私钥。保留 Linux 服务端的 SRT 隔离，同机 Codex 和个人版设备白名单不适用于多用户部署。

确保站点代理将 `/v1/collaboration/workers/` 下的请求转发到 TeamX 主服务，保留路径、原始 `Host`、`Authorization` 和 `X-Worker-Session`。由受信代理设置 `X-Forwarded-Proto: https`，允许长轮询，禁止记录凭据和请求体。切换时移除旧 Worker 专用转发规则，同步构建并更新 Server 和 Worker。

用户在所属 Space [添加设备并选择远程执行](scion.zh.md#添加私有-worker)。用不同账号核对同仓库的设备清单各自独立。升级时保留各 Space 的授权、协作记录和 Worker 私有目录。原设备离线或授权失效时，先由发起人核对原绑定和未决操作。

### 只读会话分享

**新装 Linux 多用户版默认允许登录分享。** 会话仍默认私有。所有者主动生成[分享链接](conversations.zh.md#只读分享会话)后，任何拿到链接并登录本站的用户都能阅读。若 OpenCSG 允许所有认证账号注册，受众也包括这些账号。当前不支持匿名查看。个人版保持关闭。

- **首次安装**　在 `initial.toml` 的 `[profile]` 段（旧格式用 `[deployment]`）设置 `conversation_sharing = "off"` 可禁止分享。省略该项时，安装器会在新建的多用户 `config.toml` 中写入 `conversation_sharing = "authenticated"`。
- **已有部署**　升级保留原设置。已有 `config.toml` 缺少该项时仍关闭。要启用或关闭，在部署根目录 `config.toml` 的 `[profile]` 段（旧格式用 `[deployment]`）设置 `conversation_sharing = "authenticated"` 或 `conversation_sharing = "off"`，然后重启服务。
- **暂停与恢复**　关闭后暂停访问，不能新建或换链，所有者仍能查看状态和停止已有分享。重新启用后，仍有效的链接可能恢复访问，持续分享也会包含暂停期间的可分享发言。降级前应先停止有效分享。

普通房间和协作房间的所有者可选择持续分享后续发言，私信只能分享固定范围。新建协作房间分享默认包含任务与进展，所有者可取消。升级前仅分享消息的链接仍只能读消息。要让读者查看任务，所有者须重新生成链接，勾选「包含任务与进展」并核对预览。原链接随即失效。

所有者可以在登录分享中逐项附带工作区文件。既有链接不会自动获得文件权限。每条链接最多 10 项，单项 16 MiB、合计 32 MiB。每个空间的 `Data/conversation-share-files/` 最多使用 512 MiB，换链准备期间新旧副本都计入。停止和换链会撤销原访问权，启动、管理分享和运行期间每 15 分钟尝试回收过期或无授权引用的副本。归档或暂停分享期间保留有效副本。

分享记录可能包含已确认的任务文字，备份还可能包含交付文件全文，请按私有数据保护。代理应保留 `X-TeamX-Share` 请求头，禁止记录其值或缓存分享响应。

## 6. 升级、备份与恢复

### 旧 standard 的定向迁移与回退

仅适用于安装登记和物理 release 都能证明原组合为 GitLab、飞书、Scion 和 `legacy-full/v1` 资源的 standard。先按需求选择目标。还要使用 Scion 或恢复依赖它的历史输入时选 `opencsg`。确认各空间都不再依赖它时可选 `standard`。即使名称相同，也必须明确指定目标。普通在线升级、自定义包和两个新产品之间的互换不走此入口。缺少完整组合记录时，保留现有服务和程序，先核实来源。

1. 准备目标包、可信的 SHA-256 和**目标版本的安装器**。核对归档来源、摘要和完整冒烟报告。下面假设已将核验过的归档解到独立的 `$candidate`，`$archive` 指向原始归档且旁边有同名 `.sha256`。设置实际安装根和两个尚不存在的备份路径。备份父目录须已经存在且仅维护账号可访问。
2. 暂停外部写入和任务提交，核对进行中的平台操作、模型变更和会话。先用候选程序只读检查。确认 `checked_platforms`、执行身份、描述文件和原 release，检查下文三类不兼容项。无法读取、平台缺失或执行不兼容时，修复权限、改选能恢复原状态的产品或按下文在隔离副本处理。不要删除历史输入、改写摘要或放宽沙箱策略。

```sh
root=/opt/teamx
before=/var/backups/teamx/before-migration
delta=/var/backups/teamx/before-rollback
profile=opencsg
sudo "$candidate/bin/teamx" service inspect --server-root "$root" --execution-compatibility
sudo bash "$candidate/install.sh" --upgrade --server-root "$root" \
  --archive "$archive" --profile "$profile" --backup-dir "$before"
sudo "$root/current/bin/teamx" service status --server-root "$root"
```

3. 安装器自动复验目标和现有空间，包括暂停和归档空间。通过后才停服并回读备份，切换前在维护锁下再次检查。核对 `service.json` 与 `current/manifest.json` 的包型和完整组合 ID，确认实际进程、认证与就绪状态，再核对登录、原空间、凭据、平台连接、模型、旧会话和未决操作。升级不会自动选档、重放任务或替换历史执行身份。首次迁移的备份单独保留，安装根的 `profile-migration.json` 记录对应关系。两者都要保留，完成验收再开放业务。
4. 停服前拒绝时原服务继续运行。如果停服后复核被拒，先核对仍选用原版且登记一致，再用原版 `service start`。若已经切到目标程序，包含更新登记前中断、启动失败或重启验收失败，先保持业务隔离，使用**目标程序**执行下列回退。若已有写入，先停止接收新任务并保存增量，逐项核对未决操作和外部结果，确认可恢复到迁移前时点。命令会另存当前状态到 `$delta`，不会自动合并增量或撤销外部操作。

```sh
sudo "$candidate/bin/teamx" service restore --server-root "$root" \
  --rollback-migration --from "$before" --backup-dir "$delta"
sudo "$root/current/bin/teamx" service restart --server-root "$root"
sudo "$root/current/bin/teamx" service status --server-root "$root"
```

回退仅接受本次迁移记录中的目标 release 和原路径、原摘要的备份。回退后核对原版本、登记、服务应用、账号、权限、数据及未决操作。按普通恢复规则重新检查分享授权。完成后续版本升级或迁移记录与当前程序不一致时，不要强行切换链接，先在隔离副本核对恢复方案。迁移后的普通备份只附带仍被引用、来源经过核实的旧程序，当前程序始终须匹配登记的产品组合。

### 常规升级和备份

已安装的 Linux 多用户 SRT 服务升级后，Room 和私信中的 Agent 启动或恢复时，`TEAMX_CLI` 指向本次服务的实际可执行文件。保留历史 DSH 时，沙箱只额外授予当前已校验发行包的 `bin/teamx` 只读权限。当前 CLI 缺失或未通过校验时停止加载该空间。升级保留旧 Room、模型验证记录和 Session。固定到物理 release 的 Space 继续使用原 DSH，配置为 `current/bin/dsh` 的启动路径会随版本切换。恢复仍检查原成员、目录、端点和运行时兼容性。

飞书平台程序随接收调用的控制面绑定到物理 release，升级不再要求连接中记录的历史 executable 与新 release 相同。原连接和 Space 私有凭据保持原样；管理员覆盖使用服务启动环境的 `TEAMX_LARK_BIN` 绝对路径，修改后需重启。完整安装中的程序缺失不会选择 PATH 中的其他版本。旧 Space／Session 的 DSH、执行描述及 release 留存规则继续独立生效。

GitLab CLI 同样使用控制面绑定的 `teamx-gitlab` 与其同目录 `glab`；管理员覆盖分别为 `TEAMX_GITLAB_BIN`、`TEAMX_GLAB_BIN`，必须使用规范化绝对路径并重启服务。可用性检查与执行共享固定的原生路径，安装缺失或覆盖错误不回退到 PATH。CLI 故障只影响外部工具，HTTP 通知、账号核验与内置评论／回复继续使用原账号及权限。

Scion 与飞书、GitLab 共用个人／多用户的平台目录，不再因部署模式拒绝连接。多用户 Scion 使用 Space 私有凭据，可接入账号、Issue 通知及远端 Issue／Review 工具；普通 Room 和 Scion 协作的受管副本按下段的部署能力开放，Git 继续限制。opencsg 包包含固定原生 `scn 0.1.33`，服务绑定当前物理 release 中的程序，无需管理员另装。旧包仍须提供固定版本及可信程序路径；缺少程序时返回依赖不可用。各平台的真实账号验收与模块开放分别确认，旧 Session 的程序引用仍按原生命周期保留。

新构建在 Linux amd64 上使用有效 SRT、选入 Scion 且部署授权实际 Scion origin 时，沿原普通 Room 提供 Scion Workspace、独立成员 cwd 和通知仓库关联。执行能力绑定真实 User／Space 和当前受信服务 CLI；旧 Agent 的 DSH 和 Session 仍可保留旧 release，Scion 命令独立使用当前服务程序。无新增 Space 开关，缺能力即拒绝，Git 仍受原限制。支持范围与发布状态须按实际归档核对。

Scion 协作还需要真实 owner、私有临时根、账号及成员目录命令，以及 Claims、Deliveries、WorkspaceVersion。验证双 Space 并行、慢准备续租、claim 失效后的结清、依赖集成和副本退役。完整评审和目标合入另行验证。复验方法见 [Scion 执行探针](../scripts/scion_execution_probe/README.zh.md)。

恢复时先只读检查程序、原账号与权限，再观察原通知查询；采集仍可能等待原退避到期。若接入记录只有工具未完成，读取原 operation 并继续该步骤，不重建连接、订阅或重走 OAuth。`unknown/submission_unconfirmed` 保持原结果核对规则。升级后还应分别检查原通知和成员工具、真实令牌刷新及旧 Session 续接。


先确认运行版本、目标包摘要、原登记路径和足够磁盘空间。新备份使用版本 3：`snapshot.tar` 保存整个 home、安装登记等可变信息及可用的服务单元，`backup.json` 记录当前版本和配置／Space／Room／Session 所需程序归档的 SHA-256、大小与原 release 名称。程序文件不再写入数据快照，也不生成逐文件摘要清单。数据归档流式写入、同步落盘并顺序回读校验。

程序原归档在安装时校验并登记到 `<server_root>/programs/`；旧 release 首次使用时，在停服前校验并补登记一次。备份父目录的 `.teamx-programs/<实例摘要>/` 保存只读程序对象，各备份通过自身 `programs/<SHA-256>.tar.gz` 的硬链接持有对象。相同文件系统内不重复存储程序字节；安装目录与备份跨文件系统时，首次向备份侧入库会复制并校验归档，后续仍复用。备份侧文件系统须支持硬链接，能力不满足会在停服前拒绝。

每份备份拥有完整恢复所需的程序对象，不依赖构建缓存、已安装 releases 或共享池路径。搬运／异地保存时复制整个备份目录，保留 `programs/` 内实际文件内容和只读权限，不只复制 `snapshot.tar` 与清单；恢复仍遵循下面的同实例、同账号、原绝对路径约束。程序存储目录仅允许维护账号访问，程序归档为 `0400`，禁止原地修改；备份路径只检查引用和文件元数据，恢复时完整校验程序归档及其展开清单，后台留存清理也会顺序校验保留备份的程序归档，同一 inode 在一次清理中只读取一次。

备份父目录须存在，目标目录须全新，且在安装根／home 之外：

```sh
sudo install -d -m 700 /srv/teamx-backups
sudo /usr/local/bin/teamx service upgrade --server-root /opt/teamx \
  --archive /srv/teamx-delivery/new-standard.tar.gz \
  --backup-dir /srv/teamx-backups/before-upgrade-UNIQUE
```

升级复用登记的账号、home、执行方式和端点；不再传首次 `--deployment-config`、`--execution` 或 `--srt-endpoint`。它在旧服务继续运行时校验目标包、准备执行环境及程序归档，再停服、结清、取得锁、重新确认依赖引用、一致备份、提交新描述、切换 `current` 并启动认证检查。停服后的路径不临时装配程序；引用变化导致依赖未准备时明确失败并保留原选择。仅使用受信任且已验收的对应版本；生产机建议固定离线包与摘要，避免无意追随 `latest`。

受管执行描述仅接受格式 2，当前 Session 和 pending 目标使用已验证的兼容身份。升级准备不再拆分旧描述、加载旧摘要映射或补写模型收据；`--execution-baseline-backup` 参数已移除。新建会话、正常恢复和仅宿主库内容更新继续使用统一兼容判断，固定程序、库路径与权限检查保持。

在 Linux SRT 部署上，使用受信任的**完整候选包**运行 `sudo "$candidate/bin/teamx" service inspect --server-root /opt/teamx --execution-compatibility`。检查会读取该程序所在包的清单、启动文件和运行时。用现网 `current/bin/teamx` 执行只能检查现网版本。首次采用这项检查时用新包安装器升级，旧 CLI 不含新的预检逻辑。检查涵盖模型目录正在使用的收据、当前 Session、pending 和未决目标，包括暂停及可恢复归档空间。

- `checked_identities` 统计对照该程序内置 supervisor、当前宿主基线与保留描述检查的 SRT 引用数。同一成员可能有多条引用。
- `target_dsh` 是候选包声明的 DSH 版本。`checked_model_targets` 单独统计通过原身份检查后，又按 `current/bin/dsh` 核对过的可选模型回执。固定使用历史 release 的 Space 不计入此数。若受管 Room 的启动路径或参数会与 Space 分离，检查直接报出对应配置文件。
- `incompatible_dependencies` 按空间、物理版本和文件定位冲突。候选 DSH 无法复用回执时，`model_id`、`validated_dsh` 和 `reason` 标明受影响的模型、验证时的 DSH 版本和冲突原因。升级前和停服锁内都由目标程序复核。目标程序无法确认兼容，或仍有冲突时，保留原版本选择。
- `legacy_dependencies` 和 `legacy_descriptors` 列出缺少兼容身份的引用和未迁移的描述。损坏或无法判定的数据阻断检查。

**切换 `current` 时，已有会话和新会话分别选择 DSH。** 以下规则适用于 Linux amd64 的受管 SRT 部署，普通升级与产品迁移使用同一套检查。

- 已有会话和已冻结的待执行目标继续使用快照记录的物理 DSH 和原 SRT 环境，按当前部署授权核验。原程序或描述丢失时拒绝续接。请保留仍被引用的 release。
- 跟随 `current/bin/dsh` 的 Space 在新建会话或正常换代时使用候选包。除了固定依赖相容的同版升级，目前支持已核对的官方 DSH `0.2.3-alpha.4` → `0.4.0-rc.2`。两端发行包的 DSH 文件清单摘要、启动器、参数、ACP 身份和其余执行依赖必须符合兼容条件。模型配置、凭据引用和路由验证继续独立检查。满足条件的模型无需重新验证，无需重置会话。原回执保持不变，新一代快照记录实际使用的新版运行时。
- 未确认的版本、反向变更或自定义构建不会自动取得跨版兼容资格。若报告 `DSH runtime/dsh changed`，先保留当前服务，选择兼容的候选包，或在隔离副本中安排目标版本的模型重验和会话换代验证。模型重验可能产生费用，需事先取得授权。不要改写回执摘要、复制其他空间的回执或强行切换 `current`。

预检不启动模型。实际启动仍要核验程序和库、成员策略以及 ACP 身份。已核实的 Node 24.22.2 固定产物可识别仅扩展 Node 26 允许列表前的 supervisor 摘要，原收据和冻结快照不变。其他冲突先在隔离副本核对差异。有必要时通过模型管理重新验证对应模型，单独核对旧 Session 能否续接。无法续接时保留原版本和备份，结清未决操作，再由用户决定是否换代。不要手改摘要或批量清空会话。

恢复会在停止现有服务和替换 Home 之前检查备份内容。版本 1、2、3 均按可执行引用判断，不能因备份格式较新就认为身份已经迁移。已退出执行路径的历史代和已准备收据的原 Result 仅作审计，不因此拒绝恢复；已迁移收据的执行投影及原验证事实关联继续核验。

未迁移数据须先通过保留的、支持阶段 2 适配的过渡版本维护：在隔离的原绝对路径环境恢复同实例一致备份，核验旧基线并完成身份维护，再生成新一致备份供当前版本恢复。不要在隔离环境重复执行生产业务，不降级宿主库，也不为清零而修改 Stop、暂停、未知动作或正常关闭证明。迁移前的一致备份与过渡安装包须保留。复验见[安装后会话恢复](testing.zh.md#安装后会话恢复)。

已固定到物理 release 的 Space 保持原选择。新 Space 使用当前 release。程序留存仍保护配置、归档 Space、Room 和冻结 Session 的引用，不能把旧映射退场当作删除 release 的授权。正常关闭、执行结清、ACP 握手、policy、用户意图及动作结果门禁保持，pending 仍按原授权懒创建，不重放历史失败工作。

旧的逐文件清单备份（版本 1）和包含完整程序的流式归档备份（版本 2）仍可校验和恢复，旧清单保留 512 MiB 有界读取上限。使用新包内安装器才能采用程序／数据分离备份；直接调用旧 CLI 仍使用旧版本逻辑。恢复继续要求相同实例、相同绝对路径，并保留恢复前数据及已有版本。

**升级或恢复后的验收**。服务命令及 Linux 部署回执用 `agent_acceptance: "not_run"` 标明尚未执行真实 Agent 验收。恢复选择备份携带的程序，恢复前只核验备份格式、关联和旧身份，不能用发起恢复的程序代替备份版本判断 supervisor。恢复后须用实际版本重新盘点，旧版缺少该能力时单独记录限制。

1. 核对安装身份、原用户、空间、Room、成员与平台连接，确认控制面认证和浏览器登录。自然过期的登录会话重新登录。
2. 在经授权的测试空间先用原模型记录发起新私信，验证真实回复。用独立无业务写入的探针验证文本、工具往返和清理。不要先更新旧收据掩盖问题。
3. 续接升级前准备的测试会话，核对原 Session ID、私有记忆与冻结快照，检查暂停意图、未决操作及资源结清。单独记录各项结果，未验证项保持待验收。

跨版本回归入口为 `internal/room` 的 `TestSessionRuntimeLinuxUpgrade`（Linux、`-tags=e2e`）。在隔离环境设置 `TEAMX_RUNTIME_UPGRADE_ROOT`、`TEAMX_RUNTIME_UPGRADE_RELEASE`，分别指向一次性验收目录和保留的物理 release。目录内私有 `input.json` 提供测试用 `Entry` 和 `Key`。使用同一测试夹具，按 `TEAMX_RUNTIME_UPGRADE_STAGE` 依次执行管理员 `descriptor`、旧程序普通账号 `before`、候选程序同账号 `upgrade`。普通账号须满足 SRT 运行条件并可读描述。该用例覆盖 supervisor 变更后的真实后端执行，不覆盖浏览器或整机备份还原。

单独备份与原路径恢复：

```sh
# 备份完成后保持停止；确认成功后再显式启动。
sudo /usr/local/bin/teamx service backup --server-root /opt/teamx \
  --backup-dir /srv/teamx-backups/manual-UNIQUE
sudo /usr/local/bin/teamx service start --server-root /opt/teamx

# 恢复前先保留当前状态到另一个新目录。
sudo /usr/local/bin/teamx service restore --server-root /opt/teamx \
  --from /srv/teamx-backups/before-upgrade-UNIQUE \
  --backup-dir /srv/teamx-backups/before-restore-UNIQUE
```

**恢复后检查分享链接。** 本版 `service restore` 在发布恢复后的数据前移除各受管空间的会话分享授权、分享密钥和交付文件副本，保留会话历史、工作区原件和备份原件。确认旧链接不可用后再开放访问，需要分享时由所有者重新预览并生成链接。使用旧版工具或手工恢复时，请先隔离外部访问，在停服状态下移出各受管空间数据目录的 `conversation-shares.json`、`conversation-share-key.json` 和 `conversation-share-files/`，避免恢复已撤销的授权。普通重启和原地升级保留分享。

恢复要求同一安装登记、账号和**原绝对路径**；完整 home／releases、私有配置／历史 Key、执行描述及宿主依赖须匹配。不是将旧个人数据改成多用户，也不是任意换机器／换 UID 的迁移命令。

失败时先读命令输出、`service status` 和 `service logs`：尚未切版本的备份失败可在排除原因后启动原版本；已经切版本或数据则依据完整一致备份恢复。部署命令不会自动切回旧 binary；不要只改 `current` 软链接来回滚数据格式。平台授权／刷新和不兼容模型操作仍按各自状态处理。

## 7. 多用户部署验收与交接

在同一候选归档上逐项记录环境和结果。开发包允许人工验证，正式版本仍受多用户发布条件限制。

- 核对普通账号 systemd、SRT、外部 HTTPS、代理长连接与整机重启后的访问。按部署选择检查 [OpenCSG 登录与续期](opencsg-login.zh.md)或[内置账号登录与重置](#内置账号与本机管理)。分别验证第二个真实账号的首次使用、交叉访问拒绝、停用与撤权传播。
- 在隔离的原绝对路径恢复整份备份。覆盖保留多个 release 时的清单容量，核对原 User、Space、模型凭据和运行时身份，再验证新消息能续接原私有 Session。备份成功或兼容预检通过都不足以证明续接。
- 按所选平台验证授权、刷新、通知和工具，托管 GitLab 还需核对[共享应用及空间授权](reference/gitlab-oauth.zh.md)。单账号成功不能推断多账号隔离。容量、长时观察和故障恢复分开报告。

实际地址、账号和安装路径只保留在本地私有文件中。以下是可选的交接材料。

- `.local/linux-environment.md`：实际访问入口、路径表、只读状态／日志命令及部署命令。
- `.local/deploy-linux.json`：当前主机的实际部署参数，不含 SSH host／port。
- 私有验收目录保留候选摘要、失败记录、恢复回执与待验项。

仓库示例使用脱敏地址。私有文件以 `0600` 保存，另换工作区时须自行安全保管。

## 8. 一条命令部署本地最新 commit

仓库提供 [deploy-linux.sh](../scripts/deploy-linux.sh)，本地需要 Node、Git、tar 和可非交互登录的 SSH；远端需要原生 Linux amd64、systemd（含 systemd-run）、Git、tar、Go／Node 及所选运行依赖。仓库配置只含通用占位值，须先在忽略的本地副本中填写实际工具链、目录及 SRT 上游；当前留存环境的副本已保存在 `.local/deploy-linux.json`，沿用时不要被模板覆盖。SSH 主机必须使用 `--host` 指定，非默认 SSH 端口使用 `--port`，JSON 不接受这两个字段。非 root SSH 账号还须有可用的 `sudo -n` 管理权限。

在本地仓库根目录准备配置：

```sh
mkdir -p .local
# 仅为新环境创建副本；已有文件时保留原值。
if [ ! -e .local/deploy-linux.json ]; then
  cp packaging/deploy-linux.example.json .local/deploy-linux.json
fi
chmod 600 .local/deploy-linux.json
```

`teamx-linux` 是 SSH 别名示例，也可传 `user@server`。可在仓库外的 `~/.ssh/config` 配置实际地址、账号、端口和私钥位置，命令只引用别名；私钥继续由 SSH 管理，不写入 JSON。若需要覆盖端口，在命令追加 `--port 2222`。

`server_root`／`home`／`bin_dir` 必须指向原安装登记的路径；`node_binary`／`build_path` 指向可用工具链。SRT 的 loopback 端口、模型域名也必须换成实际 origin；`https://model.example.com` 仅为占位值。这些环境参数及初始配置路径也只保存在本地副本中。

通过 `--profile standard` 或 `--profile opencsg` 明确选择包型。省略时新装使用 standard，已有安装沿用原包型。预演不连接远端，因此省略时只显示选择规则。普通升级必须保持包型和组合 ID。带完整组合登记的旧 standard 必须显式选择迁移目标。先加 `--build-only` 只准备归档，按[定向迁移](#旧-standard-的定向迁移与回退)完成检查和写入隔离。去掉 `--build-only` 后会实际执行迁移，安装器仅接收命令行明确指定的目标。

先确认要交付的代码已提交到本地 Git；不要求 push。脚本在启动时固定 HEAD 的完整 commit，使用 Git bundle 传输已提交对象；远端运行器及其依赖也取自同一 commit，避免与打包脚本的参数协议不一致。工作区未提交修改、未跟踪文件及日常运行 home 不会混入；新增部署能力也须提交后才会在远端生效。Git 中若误提交已知私有运行路径会提前拒绝。构建包内记录的 commit 必须与请求一致。

```sh
# 查看固定的 commit、主机、远端新任务目录，不连接 SSH、不部署。
./scripts/deploy-linux.sh --host teamx-linux --config .local/deploy-linux.json --dry-run

# 实际上传并只构建、校验归档，不执行安装／升级。
./scripts/deploy-linux.sh --host teamx-linux --config .local/deploy-linux.json --profile opencsg --build-only --full-smoke

# 上传、构建、校验，并自动选择首次安装或升级。
./scripts/deploy-linux.sh --host teamx-linux --config .local/deploy-linux.json

# 显式要求完整 smoke；已缓存的快速检查产物只补跑 smoke，不重新构建。
./scripts/deploy-linux.sh --host teamx-linux --config .local/deploy-linux.json --full-smoke
```

缓存完整时可追加 `--offline`；新增固定依赖缺缓存时，使用默认联网模式补齐，不修改 lock。每次调用仍创建新的任务目录，但会自动复用已验证结果：

- **依赖复用**：`<cache_dir>/prepared-dependencies/<key>/` 保存已展开依赖的归档、文件清单与元数据。key 包含目标平台、包型、libc、固定依赖及依赖装配代码摘要；应用源码、主打包流程和压缩模块变化可命中，锁文件／工具版本／依赖装配代码变化会重新准备。复用时核对缓存归档、文件哈希／权限／内部链接，并重新执行原生模块检查；普通应用更新执行快速应用检查；首次部署、无法确定基线、运行时依赖／打包／安装恢复逻辑变化时执行完整 smoke。
- **同 commit 归档复用**：`<work_dir>/artifacts/<key>/` 保存通过相应检查的原归档、摘要和报告，报告明确标记 `smoke_level: quick|full`。key 包含完整 commit、目标、包型、组合 ID、构建宿主信息及部署运行器摘要。命中后再次核对归档 SHA-256、完整源码身份、报告摘要和 smoke 验证器指纹，复用原字节与原报告。`--build-only` 后可直接执行普通部署；安装失败后重试也不必重新编译和 smoke。

构建失败或 smoke 未通过的产物不进入可复用归档缓存。缓存损坏／身份不匹配时在安装前拒绝，保留现场；检查后只移走报错指向的缓存项再重试。依赖缓存和归档缓存用途不同：需要同 commit 强制重建时，只移走对应 `artifacts/<key>/`，下一次仍可复用未变化的依赖。旧脚本任务未登记这些缓存，首次执行新脚本仍需构建。

流程为：本地固定 HEAD → SSH 上传 bundle／运行器 → 远端检出同一 commit → 复用 Go／依赖缓存打所选 `linux-amd64` 开发包 → 核对摘要、smoke 报告和包内源码身份 → **使用新归档内的安装器** → 核对已安装程序的 commit、包型、组合 ID、归档摘要和认证服务状态 → 排入独立后台留存清理任务，部署命令返回。已有 `service.json` 时升级，不再传首次 home／账号／执行选择；否则新装。升级使用全新备份目录，不跳过备份，不自动回滚。

JSON 配置可设置 `"keep_releases": 2`、`"keep_backups": 2`，省略时均为 2。程序版本至少保留 2 个（当前及上一个成功版本），配置／Space／Room／Session 仍引用的版本额外保留；完整备份至少保留 1 份，默认保留最近两次成功部署的升级前快照。每份新备份收录完整 home 和所需程序归档的引用及只读文件链接；清理安装目录不会改变已发布备份的恢复能力。删除程序登记和旧备份后，仅回收共享池中已无其他硬链接的程序对象；手工及失败部署备份持有的链接同样受到保护。

清理调用 `teamx service prune`，在安装根的私有 `retention.json` 中登记成功部署的版本和备份路径，按部署顺序保留，不以目录修改时间判断新旧。只清理已登记的部署备份；既有手工备份、其他实例及失败部署的未登记备份保持原样，不会因目录名相似而被删除。首次使用新策略时，这些旧备份仍需按实际恢复价值手工整理。相同归档重跑未切版本时不登记不存在的备份。

归档校验、安装／升级或服务身份检查失败时不执行清理。清理前再次认证服务、核对版本引用，并完整校验要保留的备份；不能确认依赖或备份时停止清理。清理通过独立 `teamx-retention-*.service` 执行，`deployment.json` 的 `retention` 保存排队结果、unit、回执与日志路径；真正的执行状态由任务内 `retention.json` 的 `queued/running/passed/failed` 表示，结果位于 `result`，错误位于 `error`。清理排队或执行失败不改变已部署状态，新版服务继续运行；可根据 `retention-request.json` 中的原 `backup`，使用 `teamx service prune --server-root DIR --from BACKUP` 重试并补登记该备份（首次安装或同包无操作时省略 `--from`）。下一次构建可与上一次清理并行，但安装前会等待前次清理结束，保持版本／备份登记顺序。后台清理与其他直接调用的维护命令也共用维护锁，最多等待 15 分钟，可取消；等待不停止业务服务。直接调用 `service upgrade`／`backup` 不会自动执行保留策略。

远端通过独立 systemd 临时服务执行任务，SSH 只跟随 `run.log`，断线不会中断任务。相同 commit、相同行为参数的命令可重新执行以跟随原任务；不同 commit 或检查／构建选项会明确拒绝并给出原任务位置。任务目录是 `<work_dir>/jobs/<commit>-<time>-<random>/`，不覆盖旧源码快照。每个任务保留 `source/`、`dist/`、`source.bundle` 和 `deployment.json`；后者通过原子写入和落盘记录源码 commit、归档 SHA-256、检查级别、PID、开始／更新时间、当前阶段、备份路径、缓存命中及最终状态；`finished_at` 表示部署及清理排队收尾完成，不表示后台清理结束。重连回执的 `followed_job` 指向实际执行任务。失败保留现场，以服务状态／日志和一致备份诊断，不把旧服务仍可访问当作新部署成功。

终端会显示 `[local]` 的 bundle／上传／远端总耗时，`[deploy]` 的构建或复用／校验／安装／认证检查耗时。首次构建还有 `[package]` 的依赖、原生模块、各个 Go 程序、清单、压缩及完整 smoke 耗时；smoke 各检查显示相邻检查之间的耗时和累计时间。SSH 与远端长任务期间每 15 秒报告仍在执行。

开发包使用 gzip level 1 流式压缩，正式发行保留 level 6；格式仍为 `.tar.gz`，构建机无需额外安装压缩工具。完整包扫描结果同时用于各 runtime 摘要和 checksums，完整 smoke 复用解压扫描结果校验 SRT。依赖准备另记录装配、npm 安装、文件扫描、缓存 tar 写入与哈希耗时及条目数／归档字节数；smoke 将归档摘要、列目录、解压和文件扫描分别计时，避免将这些成本归入 SRT 模块加载。远端在一次扫描中读取 manifest 与安装器，并逐字节比对固定 commit 中的安装器源码；安装器另在一次扫描中提取并核对唯一 bootstrap。包摘要、最终解压校验和一致备份继续保留。

新 CLI 同时提供 `browser_url`，部署后从该浏览器入口检查匿名登录页及递归依赖、私有接口仍返回 401；不以内部端口匿名访问替代公网代理验收。该检查不登录真实账号、不触发模型或平台写入。

远端任务内可回看 `run.log`（完整后台输出）、`build.log`（实际构建时产生）、`installer.log`（安装或升级时产生）、`deployment.json`、`retention.json`（后台清理状态和结果／错误）及 `retention.log`（后台清理日志），实际构建另有 `dist/*-timing.json`。升级 CLI 把归档准备、执行环境检查、程序入库、停服、锁定、数据归档落盘、归档回读校验、版本切换、启动和认证检查分别计时，并在长阶段每 15 秒输出执行中状态，并显示停服流程耗时；详细输出留在 `installer.log`。日志及缓存含环境路径，按私有运维材料保存，不提交到仓库。

先将本次脚本、打包辅助模块、备份和保留策略改动纳入 commit，再使用上述命令测量。构建／完整 smoke 发生在旧服务继续运行期间，备份和切换阶段才进入停服流程；清理在新版启动认证后进行。备份和落盘校验始终保留；完整 smoke 按改动范围选择，正式发行和 CI 仍要求完整检查。

新装其他主机时，先按第 3–5 节准备宿主依赖、HTTPS、专用部署目录和认证配置。在 JSON 中增加 `"deployment_config": "/remote/private/initial.toml"`，仅引用远端已存在的 0600 文件，不在本地配置中写 Key／密码。首次选择 SRT 时，`execution`／`srt_endpoints` 必须与私有初始配置匹配。脚本不配置 Caddy、DNS、模型 Key 或平台登录，也不绕过当前正式多用户生产门槛。

`.local/`、`.env*` 和私有运行文件不应提交；公开示例不写真实主机、域名、账号标识或 Key。命令行和终端日志可能显示 SSH 目标，有保密要求时优先使用 SSH 别名。当前文件脱敏不会删除已经进入 Git 历史的信息；脚本传输的 Git bundle 也包含 HEAD 的可达历史，不能当作历史脱敏工具。

脚本的 Git／tar／SSH 传输、commit 固定、新装／升级参数、失败阻断、只构建、保留数量、同包重跑与清理失败隔离有本地夹具回归；备份依赖选择、独立恢复、旧格式兼容、引用保护和中断清理另有 Go 回归。此次保留策略尚未在 alpha 执行真实升级与清理。检查入口：

```sh
node --test scripts/deploy-linux.test.mjs scripts/package-cache.test.mjs
go test -race ./internal/room -run '^(TestService|TestSpaceExecution)' -count=1 -timeout=180s
```
