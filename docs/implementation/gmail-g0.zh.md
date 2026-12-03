# Gmail G0：官方 CLI 与部署合同核验

日期：2026-12-03。对应[接入方案 G0](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md)。源码基线为 `7fd4b639d4ef3f67e0474f02deb7a8640b541769` 加已有 P6a／P6b／P6c 工作树；P6 状态沿用[完成记录](architecture/platform-author-delivery-extension.zh.md)，本轮没有重跑其业务验收。

**G0 本轮原生验证已收尾：个人原生 CLI 的有界查询、元数据读取、刷新及确认等待取消／重开已通过；后续首先实施 G1a 的账号与读确认基础闭环。** 补权后 `gmail.messages.readonly` 与 `userinfo.profile` 均已保存，真实查询／元数据读取成功；三次 Google 提示分别在用户明确同意后提交 `ALLOW_ONCE`。资料响应仍只有 `name`，不能将其当成稳定账号 ID。G1a → G1b → G4a 为当前主线，G4b、通知、Linux 多用户和写入后置；各业务／交付子阶段均未实施。

此前阶段修订纠正了“停止扩大业务实现”的笼统判断。本次继续完成了无账号存储补证及上述真实账号原生检查，原制品、失败和权限不足收据均保留；真实原生通过不替代 TeamX 账号／成员／工具的 G1 产品验收。

## 执行范围与复验

首轮无账号二进制、上游文档、摘要、命令输出和失败收据保存在 `.local/acceptance/gmail-g0-2026-12-03/`，存储补证在 `gmail-g0-storage-2026-12-03/`，真实账号补证在 `gmail-g0-account-2026-12-03/`，均不纳入版本控制。用户在终端完成 setup／login 及补权；代理随后执行已授权的有界读取和 CLI 原生刷新。没有读取或保存邮件正文、主题及附件，没有执行草稿／发送／标签写入，也没有解析私有 token 文件、创建云资源或实现 Gmail 业务接入。

[探针](../../scripts/gmail-g0-probe.py)只运行版本、认证帮助／无账号状态，以及服务的 help／schema／scope 元数据。它先核对二进制摘要，再将原字节复制到新的私有验收目录；macOS 沙箱拒绝读取用户目录内的其他文件、访问 Security 服务和向证据目录外写入，清除继承的凭据环境，关闭 stdin，关闭 telemetry。保留实际 HOME 值，不用更换 HOME 冒充 CLI 的 profile 合同；TMPDIR 指向验收目录以收纳 CLI 启动日志。在线模式仅为动态命令发现放行网络，可继承网络代理配置，但不记录代理值。

复验已经审阅的 macOS 制品：

```sh
python3 scripts/gmail-g0-probe.py \
  --binary .local/acceptance/gmail-g0-2026-12-03/upstream/gwscli-macos-arm64 \
  --sha256 0a9c6eea783a2c911a576772c02248848a5f446bfc773b68b9a52822495f8c41 \
  --output .local/acceptance/gmail-g0-2026-12-03/recheck \
  --online-discovery
```

`--output` 必须是不存在的目录；省略 `--online-discovery` 只执行离线静态检查。每条命令限时 20 秒，超时杀死并回收进程组；输出、退出码、耗时及 stdout／stderr 摘要写入 `summary.json`。任一命令失败，探针返回非零；不能只看产出文件就视为通过。探针限 macOS，无不受沙箱约束的回退，也不提供登录或任意命令入口。

## 制品、来源与供应

| 项目 | 本轮结果 |
| --- | --- |
| 官方来源 | [CLI 安装说明](https://developers.google.com/workspace/guides/workspace-cli#manual-install)、[用户指南](https://dl.google.com/workspace-cli/README.md)、[第三方声明](https://dl.google.com/workspace-cli/NOTICES.txt)；直接下载，未执行 `install.sh` |
| 运行版本 | macOS ARM64 与 Linux amd64 均为 `1.0.6.1026726559` |
| macOS ARM64 | `https://dl.google.com/workspace-cli/macos_silicon/gwscli`；SHA-256 `0a9c6eea783a2c911a576772c02248848a5f446bfc773b68b9a52822495f8c41` |
| Linux amd64 | `https://dl.google.com/workspace-cli/linux/gwscli`；SHA-256 `443a4905c521df18484805fe6e789c02abf79435b4ac8fea3219eb3a3115b1d5`；静态链接 ELF |
| macOS 来源核对 | `codesign --verify --strict` 成功；签名为 Google LLC，TeamIdentifier `EQHXZ8M8AV`，签名时间 2026-11-21 |
| Linux 执行 | 已有 `teamx-platform-acceptance:linux-amd64` 镜像，ID `sha256:ebe4b9e1ca8e97701410e2450063c94377017e53e5ab66d999c1f5b3ae8a863b`；Darwin ARM64 上模拟 Linux amd64，不能代替原生 Linux 服务验收 |
| 许可资料 | `NOTICES.txt` 摘要 `34581490d897f87fcc6bd0bf830a0f17c269c770f93caadb3a5ae387ce0d2780`，内容为第三方依赖许可；`gwscli terms` 指向 [Google APIs Terms](https://developers.google.com/terms)。本轮未确认主程序独立的再分发许可，不能把依赖的 Apache／BSD 许可当成主程序许可 |
| 供应决策 | 两个目标可下载并记录实物摘要；下载 URL 是可变的非版本化地址。本轮未取得官方不可变版本地址／校验清单、未建立 TeamX 镜像或依赖锁，也未核验其他目标。standard／full 随包供应门槛未通过；core 也须等待相应账号／读取门槛 |

全部下载资料的 URL、字节数和本地摘要见 `upstream-manifest.json`。摘要用于固定本轮实物，不声称是官方发布的校验值。官方[发行记录](https://developers.google.com/workspace/cli/release-notes)尚未逐个列出上述构建号，不能据其 GA 声明推导版本兼容。

## 原生命令与数据合同

在线发现无需本轮登录，实际访问 `gmailmcp.googleapis.com/mcp/v1`；不是对 Gmail REST 的通用透传。`discovery-staged/` 保存动态命令表、8 个 Gmail 操作及 People profile 的 help／schema／scope。以下“可行”只描述命令声明已经取得，真实数据行为仍按后面的矩阵设门槛。

| 核验 | 状态与发现 | 对后续实现的约束 |
| --- | --- | --- |
| 搜索／分页声明 | 可行：`search_threads` 有 `query`、`pageSize`（默认 20、最大 50）、`pageToken`、`view`；输出 `threads`、`nextPageToken`、`resultCountEstimate`、`omittedContent` | 有 next token 时即使本页为空也继续分页；`{}` 是空结果，estimate 不是精确计数 |
| 搜索完整性 | 搜索每个 thread 最多给 5 封消息摘要，不含完整正文；部分安全／策略过滤在搜索前发生，不一定计入 `omittedContent` | 不能将摘要子集作为 thread 全部邮件，不能声称搜索覆盖邮箱全部内容；需保留遗漏诊断 |
| 消息／会话详情声明 | 可行：`get_message --messageId`、`get_thread --threadId`；默认 `PLAIN_TEXT`，支持 `FULL_CONTENT`／`MINIMAL`／`METADATA_ONLY`；会话输出有 `messageCount`、`messages` | 两种详情都排除草稿；会话返回完整性的实际比较、正文上限和缺失字段仍需真实样本 |
| 身份与时间字段 | schema 有 message `id`、`threadId`、`labelIds`、`date`、`internalDate`（epoch ms 字符串）、`historyId`、`sender`、收件人、`viewUrl` | schema 有字段不保证所有格式或数据都填充；不能混用 RFC3339 `date` 和服务接收时间，也不能用单封邮件 historyId 代替邮箱 anchor |
| MIME／正文 | message schema 有 `plaintextBody`、`htmlBody`、`raw`；`RAW` 仅支持简单正文，复杂 MIME／附件等可返回 `INVALID_ARGUMENT` | G1 应优先受限纯文本；不能设计为所有邮件都可取原始 MIME；真实正文完整性未验证 |
| 账号主体 | `people get_user_profile` schema 有 `name`、`emailAddress`，没有 `sub`；本次真实响应仅有 `name`，没有邮箱 | schema 中有邮箱字段不保证实际响应填充，显示名也不是稳定账号 ID；须继续取得可核验主体或明确身份合同，不能用邮件 From／显示名补足 |
| A：邮箱增量历史 | 不可行（本轮版本／命令表）：没有 history list、mailbox anchor 或对应分页命令 | 消息 schema 的 `historyId` 不补足历史查询与恢复合同；不以搜索／未读列表替代 |
| B：短期同授权 lease | 不可行（当前公开合同）：认证命令只有 setup／login／status／refresh／logout／reset；未找到受支持的 token 导出／lease 接口 | `auth refresh` 是刷新动作，不是 lease；`--oauth_token` 是外部输入，不是 CLI 输出；不解析私有 token 文件 |
| 无账号错误 | 已验证：沙箱无账号 `auth status` 退出 0、提示未登录；补充 `search_threads --query=in:inbox --pageSize=1` 退出 1，报告无有效缓存 token，未取得邮箱数据 | 状态命令退出 0 不代表已认证；后台不能据错误自动发起 login |
| 空结果／404／403／撤权 | 未验证真实平台；只获得空结果与 RAW 错误的 help 声明 | 不将元数据错误或沙箱拒绝误报为真实权限／不存在邮件验收 |

动态 scope 的推荐最小值如下，均由本轮 `--show-scopes` 取得，前缀为 `https://www.googleapis.com/auth/`：

| 操作 | 推荐最小 scope |
| --- | --- |
| search_threads／get_message／get_thread | `gmail.messages.readonly` |
| people get_user_profile | `userinfo.profile` |
| get_draft | `gmail.readonly` |
| create_draft／update_draft | `gmail.compose` |
| reply／send_message | `gmail.send` |

这些是 CLI／MCP 的原生声明，尤其读取的 `gmail.messages.readonly` 不能未经核对就等同于 Gmail REST 的 `gmail.readonly`。即使未来补出 lease，也须另证它具有 history REST 所需 scope；不假设一份只读授权可用于全部传输。scope、服务启用和 agent-client 条件仍须用指定专用账号验证。

## 凭据 owner、隔离与远程授权

| 核验 | 状态 | 证据与条件 |
| --- | --- | --- |
| CLI 是唯一 refresh owner | 真实原生刷新命令及刷新后重开通过；并发／刷新中断未验 | `auth refresh` 退出 0，随后新进程仍报告两项 scope，显示资料不变；未导出 token、复制 refresh token 或另建 writer。不将显示名不变等同于稳定主体已证明 |
| 私有 profile 入口 | Linux 无账号目录分离已验证；macOS XDG 重定向不成立 | `--profile`／`--config-dir` 不受支持，但 Linux 实测使用 `XDG_CONFIG_HOME`；macOS 同名环境变量不改变原生目录。有效账号及 keyring 行为须另证，不能从无账号结果推导完整多用户安全性 |
| 配置与凭据位置 | 已验证当前 macOS 原生目录足以供此登录读取；多 profile／Space 隔离未验证 | 原生目录为 0700，凭据／client／lock 文件为 0600 且非符号链接。在只允许该目录与验收根、拒绝其他用户文件及 Security 服务的沙箱中取得登录资料；拒绝读取该目录后明确失败。Python 探针不读取／解析凭据内容 |
| 两目录／两个账号 | 未验证 | 本轮只有当前一次人工登录，尚无两个已核验主体；不能推导多账号或同宿主多成员隔离 |
| 并发／刷新／取消／重开 | 发现请求和真实 Google 待确认读取的取消／重开通过；刷新中断／并发未验 | 等待 Google 确认时未发送任何选择，SIGTERM 后约 0.003 秒回收，未返回内容，新进程仍能报告登录与 scope。客户端退出不证明 Google 端待确认状态已撤销；原 Linux 持锁探针仍不计通过 |
| 个人本地 OAuth | 人工授权、增量补权及原生读取通过 | 当前 scope 包含 `gmail.messages.readonly`、`userinfo.profile`，原生目录在限定沙箱下支持这组读取；不推导稳定账号或多 Space 隔离已通过 |
| Linux 远程 OAuth | 普通 TeamX Web 授权不成立；人工转发路径未验证 | 官方支持用户自行转发动态 localhost 端口；这不能直接充当浏览器到 TeamX 服务的 OAuth callback。预授权引用仍依赖私有存储与主体核验，当前没有开放 |
| 外部 token 注入 | 当前共享宿主方案不可采用 | 公开参数只有 `--oauth_token` argv 输入；未找到受支持的 stdin／FD 输入。且外部 token 不由 CLI 刷新，不能据此另设 TeamX refresh owner |

OS 用户／容器隔离可作为另行评审的部署选择；Linux 容器用于无凭据启动和存储行为验证，没有将其变成新的平台运行架构，也没有从该结果推出同一宿主 OS 用户下的多成员 profile 安全性。

## 草稿、回复／发送与 Google 确认

8 个操作的 schema 包含消息读取、草稿读取／创建／更新和回复／发送。草稿结果有 draft `id`、`messageId`、`threadId`、正文和 `viewUrl`；reply／send 返回 Message 声明。这些结果字段可用于后续原动作关联设计，但没有真实写入收据。

`update_draft` 当前是非空字段合并；省略／空正文保留旧值，省略附件则删除已有附件。help 未提供版本／ETag／条件更新参数，schema 也没有版本字段。G3a 必须先明确冲突检查和并发编辑边界；不能凭本地内容 digest 宣称上游原子 compare-and-set 已成立，也不能把“不传附件”解释为保持附件。

官方[人类确认说明](https://developers.google.com/workspace/guides/workspace-cli#human-in-the-loop-verification)给出 stderr 提示、stdin choice 和按策略决定是否提示的合同。具体草稿、回复和发送的确认适用条件、等待／拒绝／取消、结果未知与原动作关联，本轮均未执行，分别标为未验证；没有写入授权就不为填表创建草稿或发邮件。G3a／G3b 均保持关闭，未来即使 Google 不提示也须保留 TeamX 的人类预览与受管动作。

## 分能力／部署模式决策

| 能力或交付 | 个人 macOS | Linux 多用户 | 本轮决策 |
| --- | --- | --- | --- |
| 二进制启动／静态帮助 | 可行（ARM64 原生） | 可行（amd64 模拟、ARM64 原生架构容器）；真实服务未验证 | 固定已验目标的版本与来源 |
| 查询／元数据读取原生通路 | 可行：ID 查询、两页元数据与一封邮件元数据已验；Google 确认按本次策略逐次适用 | 未验证真实账号 | 可以据此设计 G1 只读适配，不等待通知／写入；正文和完整分页另验 |
| 账号／profile 与正式工具开放 | 当前原生目录访问成立，但稳定主体未通过，Google 读确认宿主合同待明确 | 无账号 XDG 分离已验证，有效凭据／keyring／多用户仍未验证 | 先闭合 G1 的身份与读确认适配，不将原生测试写成产品已可交付 |
| A 通知 | 不可行（当前命令表） | 不可行（同一命令合同；Linux 在线未另验） | 不实施 G2 |
| B 通知 | 不可行（当前公开 lease 合同缺失） | 不可行（同左，且 argv 注入不满足共享宿主边界） | 不实施窄 REST 或第二 refresh owner |
| 草稿 | 未验证 | 未验证 | G3a 不开放；版本／冲突还需设计补证 |
| 回复／主动发送 | 两项均未验证 | 两项均未验证 | G3b 两项均不开放 |
| 人工远程授权／预授权引用 | 个人本地 setup／login 已完成；产品 profile 引用合同未闭合 | 未验证 | 不增加无法完成的 Linux 登录按钮 |
| standard／full 供应 | 未验证 | 未验证 | 主程序再分发、不可变供应及完整目标矩阵未通过 |

只读原生通路已经验证，无需先具备历史命令或导出 token，也不等待 Linux 多用户、写入和随包供应全部通过。正式产品仍须解决稳定账号及原生读确认的接入，不能把显示名当成账号 ID，或由 Agent 自行替用户回答 Google 提示。新发现的读确认语义反馈到 G1 的宿主适配设计，不自动扩展 P6 合同。若最终必须由 TeamX 自持 Google OAuth，则对该 owner 变更另行评审；不自动引入社区 `gws`、读取内部 token 文件或将搜索轮询作为可靠增量通知的静默降级。

## G0 最小账号／存储核验：存储补证

补证保存在 `.local/acceptance/gmail-g0-storage-2026-12-03/`。所有自动化原生调用均无 Google 凭据；容器无网络、只读根、普通用户、移除 capabilities，未挂载宿主配置或 keyring。没有执行 setup／login，没有接触当前账号的 token 内容。

| 实验 | 结果与证据边界 |
| --- | --- |
| macOS XDG 对照 | 在拒绝访问现用用户文件／Security 服务的沙箱内设置 XDG 配置／数据／缓存目录，`logging off` 仍尝试创建原生 `Library/Application Support/gwscli`，被拒绝。不能用 XDG 为此版本 macOS CLI 提供每个 Space 的私有根；这不否定个人 OS 原生 profile 引用的候选方式 |
| Linux ARM64 配置分离 | A 目录写入 telemetry off，B 目录写入 on；清除 telemetry 环境覆盖后，新进程分别读回 disabled／enabled。证明配置落点和跨进程重开分离，不包含有效凭据验证 |
| 认证文件查找 | `strace -f -e trace=file,connect` 显示 A／B 的 `auth status` 分别查找自身 XDG 目录下的 `gwscli/token.json`，没有尝试另一个目录；无账号分支只观察到系统日志 Unix socket，不能据此保证有效凭据从不使用 keyring |
| 损坏／缺失存储 | 仅在空容器 A 目录放入非 JSON 的损坏测试字节，B 目录保持无 token；两者都报告未登录。A 的 `auth status` 还删除了损坏测试文件。随后 `auth refresh` 均退出 1，报告无有效 token，未回退到其他目录。没有仿造有效 token 结构或解析真实文件 |
| 状态退出码 | 缺失或损坏 token 时 `auth status` 都可退出 0；业务核验必须取得且匹配真实主体，不能将退出 0 当成已登录。状态查询可能清理损坏文件，因此上述破坏性样本只在临时空存储中运行 |
| 原生锁 | `auth refresh` 跟踪包含所属目录的 `token.json.lock`、`flock(LOCK_EX\|LOCK_NB)` 和 `LOCK_UN`；锁文件模式 0600。取消探针中 CLI 已取得锁并按无凭据失败，没有形成持续阻塞，故不能计为取消／刷新并发通过 |

观察到的文件名只作诊断定位，不作为读取／解析私有 token 的实现接口。Linux 的环境变量行为属于本轮固定版本的实测结果，后续兼容检查仍需核对。原生 ARM64 制品来自 `https://dl.google.com/workspace-cli/linux_arm64/gwscli`，版本同为 `1.0.6.1026726559`，SHA-256 为 `bcd704210130a2696549a66c8df8799b37ce2ea8b968d5d639ce81339c542985`。容器镜像为已有的 `teamx-space-isolation:experiment`，固定 ID `sha256:736c5336c52d96e21144fb7aa6e57d35be64122b8497483b6fce7885c282127d`，Debian 12 ARM64，运行于 Darwin ARM64；不代表生产 Linux 服务验收。

跟踪工具来自 Debian 官方的 `strace_6.1-0.1_arm64.deb`，SHA-256 `751817724af91cb95df566a21a154f9a7dcdd938e700e5cb9a5a47eb19752ea2`，只解压到临时容器使用，不成为 TeamX 依赖。`summary.json` 固定制品来源、检查及收据摘要；`linux-*-command.json` 保留确切容器／shell 复验命令。主要收据为 `macos/`、`linux-arm64/`、`linux-trace-exec/`、`linux-invalid-storage/` 和 `linux-lock-cancel/`。

失败收据也保留：早期 Linux amd64 模拟运行超时，未将其判为目录隔离失败；改用 ARM64 后配置对照通过。首次 strace 位于 noexec tmpfs 而无法执行，随后只对临时工具目录启用 exec，未放宽网络、宿主配置或凭据访问。持锁取消探针的退出 0 也不代表取消用例通过，判断依据是缺少预期阻塞事件。

## Personal mode 账号准备流程

按[方案第 12 节](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md)继续原 G0，不新增阶段。首个目标为个人模式的明确绑定账号：

1. 确认配置、缓存、凭据及 keyring 的实际落点，验证如何固定所选凭据，以及缺失／替换时不会继承开发者全局账号或其他 Space 账号。
2. 从已认证的原生接口确认当前主体，核验 `sub` 或明确的邮箱身份合同及换号／地址变化后的失效规则。
3. 核验 CLI 唯一 refresh owner、正常刷新、进程取消、退出重开和重新核验，不要求短期 token 导出。
4. 在指定专用账号下确认 scope 和一次有界真实读取；完整搜索、消息／会话详情、分页、成员准入及最小 UI／指引留给 G1 验收。

账号准备按以下流程进行；用户已完成登录与后续单独 Gmail 补权，实际结果由下文收据接续，不需重复 setup。首轮只验证个人原生 profile，不自动推导每个 Space 的私有存储或多账号通过。某种部署方式失败仅阻断该部署方式，所有候选方式都失败时再针对具体缺口调整接入方式。

账号准备优先使用官方 [Personal mode 快速入口](https://console.cloud.google.com/auth/overview/personal?apis=ws,wsmcp,tasksmcp&clientType=desktop&isAgent=true)。按[官方说明](https://developers.google.com/workspace/guides/workspace-cli#quick-setup-personal-mode)，该模式创建只供当前 Google 账号使用的 OAuth client，自动启用核心服务并省去独立同意屏幕配置／应用验证；仍需下载 client JSON、执行 CLI setup 和浏览器 login。已有符合条件的 Personal mode client 可复用，不要求重建项目或 client。

在仓库根目录的用户终端执行，setup 会询问 client 文件路径并要求人类确认：

```sh
gwscli_probe_bin="$PWD/.local/acceptance/gmail-g0-2026-12-03/upstream/gwscli-macos-arm64"
GWSCLI_TELEMETRY_ENABLED=0 "$gwscli_probe_bin" auth setup
GWSCLI_TELEMETRY_ENABLED=0 "$gwscli_probe_bin" auth login \
  "gmail search_threads" "people get_user_profile"
```

上述 login 只申请 Gmail 消息读取与当前账号识别；已验 schema 中搜索、邮件及会话详情的推荐读取 scope 相同，无须逐个列出三个 Gmail 读取命令。官方通用 `--bundle=readonly` 也可用于只读登录，但覆盖范围不同，且不包含账号识别所需的 `userinfo.profile`，因此此处采用一次登录的两个明确读取目标。Personal mode 简化 Google 侧准备，不改变 CLI 的存储位置和隔离行为。

最初无账号检查开始时 macOS 原生配置目录不存在；用户现已反馈 setup／login 完成，实际已取得登录资料，终端步骤不自动绑定 TeamX 业务。setup 会替换其原生配置中的已有授权，已有 client 不需为补权重做 setup。账号核验只需预期账号标识，不收集 client 文件、密码或 token；Gmail 读取在对应权限具备后继续。

## 真实登录首轮：补权前的权限与字段缺口

本轮证据保存在 `.local/acceptance/gmail-g0-account-2026-12-03/`，使用同一已核验 SHA-256 的 macOS ARM64 CLI。CLI 可以读取用户刚完成授权的原生目录；Python 只处理 CLI 输出及文件元数据，不解析私有凭据文件。资料原始输出仅保存在私有本地目录，本文不包含姓名、邮箱、client 标识或 token。

| 检查 | 结果 |
| --- | --- |
| 登录／权限 | `auth status` 退出 0，报告已登录；保存的 scope 仅有 `https://www.googleapis.com/auth/userinfo.profile`，没有 Gmail 消息读取权限。取消后重开仍得到相同权限与资料 |
| 资料响应 | 首次 `people get_user_profile` 退出 0，仅返回 `name`；其原始输出摘要与 status 内资料 JSON 字节匹配。未取得 `emailAddress` 或 `sub`，没有将显示名当成账号身份 |
| scope 展开 | `auth login --print-scope-only gmail search_threads` 成功给出 `gmail.messages.readonly`。联合目标的 metadata 探针一度因 People 服务 TLS 超时返回误导性的 unknown-command，不能据此认定命令不存在，也无法据此判断用户之前授权缺失的原因 |
| 存储访问 | 所选 macOS 原生目录 0700，token／client／lock 文件 0600、普通文件且无 symlink。允许该目录、拒绝其他用户文件与 Security 服务时可读取登录资料；现有目录被拒绝读取时 `auth status` 退出 1，明确报告权限错误，没有转用其他凭据 |
| 确定阻塞下的取消 | 本地代理接到 `people.googleapis.com:443` 的 CONNECT 后保持不响应，向 CLI 进程组发送 SIGTERM，约 0.002 秒内退出并回收；代理没有建立 TLS 或转发请求，原生目录写入由沙箱拒绝。新 CLI 进程随后仍能报告登录。只证明发现阶段的进程取消／重开，不证明账号动作或刷新中的取消 |
| Gmail／刷新 | 因当前无 Gmail 读取 scope，未读取邮箱内容，也未在等待人类补权期间并发运行 refresh。真实 Gmail 读取、成功刷新和主体绑定继续待验 |

首轮据此请求人类只补一次 Gmail 读取权限，用户已完成，不需重新 setup：

```sh
.local/acceptance/gmail-g0-2026-12-03/upstream/gwscli-macos-arm64 auth login gmail search_threads
```

下节记录补权后的实际检查，首轮 scope 缺失没有被当成 CLI 不支持 Gmail 读取的结论。资料只有显示名的缺口独立记录，不能在取得读取结果后自动算作稳定身份已通过。

## 补权后：真实 Gmail 与 Google 确认

用户完成单独 Gmail 补权后，本轮证据保存在 `gmail-g0-account-2026-12-03/after-gmail-grant/`。以下原生调用均使用用户明确授权的当前个人 OS 原生 profile；不声称已取得稳定 Google 身份。

| 检查 | 结果及边界 |
| --- | --- |
| 补权实际保存 | 新进程报告 `gmail.messages.readonly` 与 `userinfo.profile`；资料仍只有 `name`，没有 email／sub |
| ID 查询 | `search_threads --query=in:inbox --pageSize=1 --view=THREAD_VIEW_IDS_ONLY` 返回 1 个 thread、nextPageToken，退出 0；没有取得正文或主题 |
| 原生刷新 | `auth refresh` 退出 0；新进程保留两项 scope，显示资料不变。stdout 未出现 token 字段，探针未导出 token，也未另建刷新 writer |
| 关闭 stdin 的元数据查询 | `THREAD_VIEW_METADATA_ONLY` 请求实际触发 Google 的额外确认；stdin 关闭后退出 1，未取得元数据。OAuth scope 足够不等于 Google 无需确认；该条件也适用于读取，不能只留到 G3 写入 |
| 人类明确批准的元数据检查 | 用户同意“最多两页、每页一会话及其中一封邮件的元数据”后，三个独立进程各在匹配到实际只读提示后发送一次 `ALLOW_ONCE`。两页均返回 1 个 thread，两页 ID 不重叠，pageToken 可继续使用；单封邮件 ID 与搜索结果匹配 |
| 实际字段 | 单封 METADATA_ONLY 响应有 `id`、`threadId`、`date`、`internalDate`、`historyId`、`labelIds`、`sender`、`toRecipients`、`viewUrl` 等；标签数组存在，两个时间字段及 historyId 有实际值。未出现正文、主题或 snippet；正文、附件及 MIME 完整性没有测试 |
| 等待确认时取消 | 在真实 Google 的待确认提示出现后，不发送任何选择，SIGTERM 进程组；约 0.003 秒回收，stdout 为 0 字节。重开仍报告两项权限与相同显示资料；未测试刷新中途取消或 Google 端待确认记录的撤销 |

通过的是有界原生样本，不是全邮箱完整分页、换号／撤权、多账号、TeamX 成员准入或真实 Agent 产品验收。元数据内容只在进程内做字段／数量验证，收据保存字段名、计数和摘要，不保存邮件正文、主题、收发件地址等内容。先前关闭 stdin 的失败、首轮缺 scope 以及 TLS 超时均保留，不用后续成功覆盖历史结果。

### 交接给 G1a 的两个适配点

1. **稳定账号与个人 profile 绑定。** 真实资料在当前两项 scope 下仍仅有显示名，不能直接完成现方案的 sub／邮箱身份合同。应取得受支持的稳定标识，或先评审明确受限的个人 profile 身份合同与换号失效规则；不能从邮件 From／To 推断登录账号，也不能解析私有 token 取身份。此缺口不否定已验证的读取与刷新通路。
2. **读取也可能需要 Google 人类确认。** 需要冻结账号、成员、操作、查询／目标、数量和原生进程，并由真实的人类选择衔接 stdin；拒绝、超时、取消和晚结果沿原 Call／关闭 owner 结清。当前公开 [`Runtime.Messages`／`Host.Messages`](../../platform/account/account.go) 没有显式的确认往返接口；先核对可复用的人类操作 owner，确需增量时按方案第 3.2 节提出有实际消费者的窄合同。不能仅在 Agent argv／JSON 中接受自报的 `ALLOW_ONCE`，也不能将真实平台提示当成空结果。G0 的外部交互探针不等于这项产品桥已实施。

本次不修改共享业务或公开 SDK；G0 输出是原生通路可行及上述接入条件。按[方案第 12 节](../GMAIL-PLATFORM-INTEGRATION-PLAN.zh.md)逐步交接：

- **G1a** 在同一实施单元先收敛上述合同，再通过正常管理、成员和工具入口验收一次受控元数据读取、真实人类确认及失败／取消边界；不要求开工前已完成其自身出口。
- **G1b** 以 G1a 全部通过为前置，补齐完整个人只读工具、正文／会话、最小 UI 和 Agent 指引。G1a＋G1b 才声明 G1 完成。
- **G4a** 在完整只读里程碑之后验证宿主提供 CLI 的 core 实际归档与兼容；**G4b** 等固定制品、许可及供应成立后，再验 standard／full，不由 G4a 完成推导其已通过。

这些子阶段均尚未实施，本次阶段拆分没有新增账号／邮箱调用或改变 G0 原始收据。通知 A／B、Linux 多用户、草稿／发送保留原独立门槛。

## 收据与验证结果

| 收据 | 结果及边界 |
| --- | --- |
| `offline/summary.json` | 10 条 macOS 离线命令通过，包含版本、root／auth 帮助、未登录状态及 terms／privacy |
| `discovery-staged/summary.json` | 38 条 metadata 命令中 37 条首轮通过；`update_draft --help` 一次 TLS handshake timeout，原始失败保留 |
| `discovery-staged/supplemental.json` | 上述 help 定向复验成功；无账号搜索拒绝；两个不支持的 profile／config 参数准确拒绝。不是对所有 metadata 再做一次成功矩阵 |
| `linux-offline/summary.json` | 5 条命令通过：version、root／auth／login 帮助和未登录状态；无网络、只读容器、无宿主配置挂载、移除 capabilities；二进制只读挂载，日志仅用容器 tmpfs，结果写到隔离报告目录 |
| `verification.json`、`timeout-boundary/summary.json` | 9 份 schema 可解析，metadata 输出摘要逐项一致；错误制品摘要在创建输出目录前拒绝；极短超时下 10 个探针命令均被杀死并回收。此项不替代真实账号刷新／取消验收 |
| `upstream-manifest.json`、`worktree-status.txt` | 固定本轮下载与工作树边界；现有 P6 和其他改动保留 |
| `gmail-g0-account-2026-12-03/after-gmail-grant/summary.json` | 补权后两项 scope、ID 查询、原生刷新、三次人类明确批准的有界元数据读取、待确认取消／重开及当前身份缺口；相关 stdout 只保存摘要，不保存邮件内容 |

早期探针收据仍保留：最初 CLI 启动向默认 `/tmp` 写日志被沙箱拒绝，改用隔离 TMPDIR；省略本机必需代理的发现请求超时；随后调整读取边界时出现 macOS TLS 校验失败。最终探针将已核验原字节放入同一证据根后取得完整 metadata。上述均作为探针环境问题记录，没有解释为 Google 认证／邮箱错误，没有关闭 TLS 校验或放行现用凭据。

本批只有探针和文档变更，无生产 Go／前端／构建接入；验证限探针实际执行、制品签名／摘要及记录一致性，没有为 G0 运行不相关的全仓测试或真实 Agent／模型调用。
