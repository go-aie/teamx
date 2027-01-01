# 工具与通知扩展

TeamX 支持在自定义 Go 入口中显式选择本地工具与通知来源。本文介绍如何声明、组合和验证扩展。要追踪产品配方如何生成入口、Space 如何使用所选能力，或判断新差异该放在哪个模块，见[插件架构](plugin-architecture.zh.md)。

## 本地工具

工具作者只需要公开包 `platform` 与 `extension`：

```go
package localtool

import (
    "github.com/go-aie/teamx/extension"
    "github.com/go-aie/teamx/platform"
)

func Extension() extension.Extension {
    return extension.Extension{
        Name: "local-example",
        Tools: []platform.Tool{{
            Name: "local-echo",
            Description: "Echo arguments and stdin locally",
            Version: "1",
            Executable: "teamx-local-echo",
        }},
    }
}
```

`Extension()` 声明能力，不启动进程、不读取账号或凭据。工具名和扩展名必须为不超过 64 字节的小写字母、数字、`-` 或 `_`；扩展名不可重复，工具名也不能与任何已选内置工具冲突。`Executable` 必须非空，但构造与 Compose 不检查文件是否存在。

入口显式组合后调用 `boot.Run`：

```go
selected, err := extension.Compose(localtool.Extension())
if err != nil {
    return err
}
return boot.Run(selected, os.Args[1:], os.Stdout, os.Stderr)
```

调用者负责进程退出；可以用 `errors.As(err, &exit)` 取得 `*boot.ExitError` 的 `Code`，保留工具退出码。完整外部入口见[独立 module fixture](../testdata/external-tool/cmd/teamx/main.go)。普通 `cmd/teamx` 也使用 Compose 与 boot.Run。

需要保留标准平台时，显式使用 `builtin/platforms.Extensions()`，再追加本地工具；也可从各 Provider 子包选择 `Extension()`。`extension.Compose()` 保持平台和工具为空。兼容入口 `boot.Run` 仍提供原有登录及个人网关。需要精确选择应用能力时，用 [boot/selected.Run](../boot/selected/run.go) 和[内置应用入口](../builtin/application/)，空组合也不会补入登录或网关。四平台的 16 种静态选择均需检查生产依赖和指引。资源物理排除使用 `selected/v1` 配方，`legacy-full/v1` 保留原含义。复验见[平台组合测试](testing.zh.md#平台组合验证)。

运行 `teamx extensions check` 可检查选择并查看静态工具、通知来源 schema 和可选 input codec。`application_plugins` 单独列出部署目录实际提供的类型 ID。该命令不加载服务配置、不读取凭据、不解析 executable 路径、不打开数据或启动日历／Actor／连接；它也不证明程序已经安装、成员已经绑定或远端权限可用。

启动服务后，工具在现有工具配置目录中可见，成员仍须显式绑定。实际执行继续经过原成员身份与准入、Calls、撤权／取消和进程结清：

```text
teamx tools list
teamx tools run local-echo [args...]
```

这两个命令需要正常的 Agent 执行上下文。仅知道成员 ID，或持有管理 token，都不能冒充 Agent。工具通过 argv、stdin、stdout、stderr 与退出码工作，不需要平台账号或远端 Workspace 绑定；没有可用工作目录时沿用原私有临时目录。可执行程序按原规则在 TeamX 旁或服务器 PATH 查找，也可以显式声明路径。进程环境继续使用原受限集合，不传入模型凭据、管理 token 或 Agent 传输凭据。

请求文件依然由 CLI 进程读取；服务端收到原有受控请求，不读取客户端路径。工具声明不提供凭据缓存、任意宿主访问或进程热替换。

可重复的隔离验收见[fixture 使用说明](../testdata/external-tool/README.md)。它在独立 module 中构建并启动真实服务，用离线 ACP fixture 取得临时执行凭据，验证发现、执行、退出码和关闭。验收不使用真实模型或平台账号，也不代替 DSH 后端验收。fixture 的临时本地模块映射只服务于开发验证；发行应固定包含这些 API 的真实已发布版本。

## 本地指引、主题与工作流

工具可在 `platform.Tool.Guidance` 中贡献只读正文，正常 `tools list`、`tools skill` 和动作 help 从同一所选 Catalog 读取：

```go
Guidance: &guidance.Tool{
    Default: guidance.ToolText{
        Skill: "# Local echo\nUse tools run {{ENTRY}} with literal arguments and stdin.",
        Topics: map[string]string{
            "stdin-example": "Use tools run {{ENTRY}} with stdin; preserve literal bytes.",
        },
        Workflow: "Read tools skill {{ENTRY}} --topic stdin-example directly when guidance is missing; reuse it once read.",
    },
},
```

正文由作者提供字符串或自身 `go:embed` 资源，不提供服务端文件路径或读取回调。只替换固定字面占位符 `{{ENTRY}}`，保留 `"$TEAMX_CLI"` 命令前缀；不解析模板或猜测替换原生命令。资源读取不访问远端、不读取凭据、不要求账号授权就绪，但工具指引仍核验当前成员及精确绑定入口。读取设置指引无需已有连接或工具绑定，业务授权仍由原操作判断。

`tools list` 返回准确的 `skill` 读取命令、排序的 `skill_topics` 和声明的 `workflow`。已有准确入口和主题时可直接 `tools skill ENTRY --topic TOPIC`，无需先读索引；已读内容继续复用。没有默认 Skill、只有主题时，发现命令直接指向其中一个主题；不带 topic 的请求明确失败。未选工具、未声明主题、路径穿越主题均不回退到内置资源。

`Restricted` 是受限执行下的完整 `ToolText` 替代值；不提供时使用 Default，不逐字段合并。它只影响说明，不改变部署准入。内置 GitLab 的受限说明仅包含 API／托管发送及其限制，不推荐仓库执行。可选 `ActionHelp` 只支持 `resolve`／`execute` 的平台补充；通用语法、身份与 unknown 规则由公共帮助提供，根帮助聚合所选贡献，内置精确入口仅取自身贡献。

Compose 校验主题标识、已声明正文非空、占位符和 ActionHelp 键；空贡献、空主题和超限资源均报错。单份 Topics map 只能表达唯一键，不能追溯构造前被覆盖的值；多来源合并须在写入 map 前自行拒绝重复，不能后者覆盖前者。Catalog 复制 map 和可选替代值，调用者不能通过修改原声明或读取快照改变其他消费者。Skill／平台组合正文沿现有 64 KiB 返回上限，组合或入口替换后超限明确失败，不截断工作流。

通知作者可在 `notification.Provider.Guidance` 提供 `guidance.Platform{Setup: map[string]string{...}}`。当前公开通知来源支持 `notifications`／`configuration`；没有连接／工具实现时不能声明 `connect`、`selection` 或 `tools`。正文随所选 Provider 进入 `platforms skill` 的完整或任务读取，不因此获得配置、授权或 UI 实现。内置设置正文也走同一 Catalog；部署禁用时只返回原因，不提供继续登录的流程。可同时声明 `Label`／`Summary`，使当前所选来源在 Agent 与 UI 的能力摘要中可见。`Onboarding{Label, Request}` 只用于已经实现连接路径的 Provider；普通外部通知来源不能仅凭该字段获得授权 UI 或接入能力。摘要中的 `allowed` 仅表示部署允许，不代表账号、成员绑定或实际权限就绪。内置接入按钮按声明发送普通人类请求；未选平台没有入口，部署禁用项只解释原因。

外部工具完整示例和实际读取验收见 [fixture](../testdata/external-tool/extension.go)。本节说明有效资源按选择读取；候选验证需核对依赖、符号、嵌入字节、HTTP 响应、浏览器和打包输入。归档安装、升级与恢复另验。

## 通知来源

在 `Extension.Notifications` 中声明 Provider、来源及本地持久编码：

```go
extension.Extension{
    Name: "local-notification",
    Notifications: []notification.Provider{{
        Provider: "local-feed",
        Sources: []notification.Declaration{{
            ID: notification.SourceID{Provider: "local-feed", Channel: "updates"},
            New: newSource,
            Bind: bindRuntime,
        }},
        Input: inputCapability,
    }},
}
```

`New` 只构造 `Source`，提供版本、严格解码和 `NewRunner`。Compose 校验来源与 Provider／channel 一致、名称无冲突。`Bind` 返回 `notification.Runtime`，只连接依赖，不做 I/O。静态检查不调用 Bind。实际采集由服务完成加载检查后的 Runner 开始。

远程普通成员的文本订阅默认关闭。来源须同时提供两个纯判断，均不得访问 `RuntimeHost`。`Runtime.SupportsRemoteText` 判断 Room、目标成员和连接是否适用。`Runtime.AcceptRemoteText` 核对原生订阅范围，在实际投递时还会收到待投的 `Item`。Room 另行核对部署选择、成员、设备、订阅版本和账号。混合选读中断后默认只允许原会话续选。新会话接手须另有 `RemoteTextTransfer` 和设备能力，[飞书](lark.zh.md#远程普通成员的群通知)未开放该路径。

[通知触发群发送](lark.zh.md#通知触发办理)还需独立的群发送授权和逐次人类确认。Room 从已接收的通知确定原账号和群，平台动作会话通过 `ActionSession.CheckGroupSource` 重新读取原消息，核对身份、目标和修订。缺少该能力或无法核实时，禁止基于该通知发布草稿或发起发送。查看既有操作结果另走只读核对。

`RuntimeHost` 只提供当前 Provider 的账号快照与当前来源的订阅快照，不提供 manager、Store、写入或直接投递入口。`Account` 含账号身份、代际、版本及 CLI 凭据引用，不含 token。这些方法只能在 `Admit`／`CheckLoaded` 内同步调用；二者在宿主原准入锁内执行，不得等待网络或启动任务。Runner 使用 `StepHost.Read` 得到固定查询 scope，离开准入锁后执行查询，再用 `Commit` 检查保存版本和 scope；不要从 Runner 回调 RuntimeHost。

`State` 自己拥有原生进度、pending、克隆、校验与确认转换。每个 Item 固定路由与配置版本，使用稳定 `DeliveryID`；仅在正式 Inbox 收件持久完成后，TeamX 调用 `Acknowledge`。订阅 ID 沿用现有投递合同的 **32 位小写十六进制值**，不能用显示名称代替。取消必须等待查询退出；不要把 context 取消当作底层工作已经完成。

`Input` 是纯本地的 Encode／Decode／Codec 合同，用于现有 JSONL 输入保存、读取和分组；它不开放存储 Provider 或 Repository。注册时可省略，实际持久投递必须提供；已经保存的分区缺 codec 时明确拒绝打开。`Project` 可选，用于同一份保存内容的人类／Agent 投影，读取不能要求远端在线。

完整实现与可重复验收见[外部通知 module](../testdata/external-notification/README.md)。该例在服务停止时写入隔离来源的显式 opt-in 快照，再由正常启动、来源 Runner 与 Inbox owner 完成持久投递；验证重开与缺 codec 的保护。它没有新增通用订阅配置 API；已有飞书 UI／授权／订阅操作继续使用原 owner。新增平台的账号、配置 UI 和授权属于对应产品接入工作。

## 账号元数据查询贡献

`Extension.Accounts` 的 `account.Declaration.Queries` 声明当前搜索／分页形状的普通账号列表：`Query` 仅含 `Query`／`PageToken`，`QueryResult` 仅含 `Candidates`，`QueryFunc` 使用现有已准入的 `QueryAccess`。普通查询不接收 Selection 的输入、草稿或 `Submit`，也不返回项目／聊天选择证据。`Routes` 提供精确 `POST` 路径、操作名及 `human`／`member` 调用类别，`Commands` 在 `platforms` 下配置现有 flag parser 并构造成员请求。公开声明由同一 Compose 转换为唯一 Catalog；不公开完整内部 Definition、Room manager、Store 或 writer。

Compose 校验重复操作、路径／命令冲突、核心保留路径及未声明操作，复制声明切片，不调用 Bind 或 parser。Space 绑定所选连接时绑定查询一次；实际请求才获得一个已准入账号的有界访问。宿主持有身份／连接版本检查、Call、取消和返回前复查；普通查询不会创建 Selection、订阅或操作回执。CLI parser 只构造原有请求，服务端继续执行准入。

生产消费者包括 GitLab 项目列表和 Scion 仓库列表，见[项目实现](../internal/app/builtinplatforms/gitlab/projects.go)、[仓库实现](../internal/app/builtinplatforms/scion/repositories.go)。内置 `BindAccountQuery` 只适配已有原生查询的列表部分，不复制查询算法。精确对象核验由 Selection／成员配置操作发起，继续复用原生核验和账号准入、Call 及版本复查，不依赖普通列表贡献。

人类 `/v1/platform/gitlab/projects`、成员 `/v1/platforms/projects` 及 `platforms projects` 均由所选贡献装配；未选 GitLab 时不提供这些入口。历史 `/v1/platforms/member/projects` 别名保留原访问限制，不向 Agent 执行凭据新增许可。授权／回调／部署管理不属于此只读贡献。

公开 `account.Runtime.AccountHTTP` 解释当前账号的原生 GET 形状，取得宿主发放的有界 `AccessCredential` 和所选 transport，返回 `account.HTTPResponse`。宿主通过原 OAuth lease／refresh flight／grant writer 取用凭据，原生 `Authorization` 与 Source／Use 各自保留其协议。作者不另存 token，也不获得刷新或提交 authority；响应读取、body 关闭及凭据释放必须同步完成后才返回。

CLI 查询声明 `Runtime.Process`：`Program` 从已核验 profile 确定固定程序和环境映射；`Prepare` 只为本次冻结账号在宿主私有目录中准备凭据；`OutputLimit` 和 `Error` 定义有界原生输出及安全错误转换。宿主复用 `tool.Process` 的受限环境、进程组取消、真实退出等待和私有目录清理。普通查询从本次 `QueryAccess.Execute` 调用该适配，原有 Call 在这些工作实际完成后才结清；无需声明 Selection、通知来源或工具。请求不能选择新的程序、环境、账号或权限。

Bind、Compose 和 `extensions check` 不探测账号、CLI 或目录。能力缺失时 `QueryAccess.Read`／`Execute` 为 nil，查询应明确拒绝；禁止回退到另一账号或自行执行宿主命令。查询回调同步使用访问函数并传递其 context；宿主也将访问绑定到原 Call 的 context，取消或版本变化后的晚结果不发布。

[外部平台示例](../testdata/account-platform/queries.go)只声明账号和普通查询，分别通过实际本地 HTTPS 与实际子进程完成工作。[验收入口](../testdata/account-platform/README.md)将同一源码导出到独立 module，再通过公开 Compose、唯一 Catalog、Space 绑定、人类 HTTP 和成员 CLI 访问。同型扩展和资源验证见下文。

内部 `LegacyMember` 是现有 Scion schema 4 成员参数、配置和回执的协议适配；新来源使用 `Settings`／`MemberConfig`，不因同样读取仓库而继承该协议。现有 CLI `Authentication` 只描述固定的人类原生授权操作，不作为 OAuth callback、飞书 grant 等原生流程的统一状态机。账号进程与通知业务准入相互独立。查询、Selection 与通知各自保留原准入和结果复查，不提供任意 HTTP／进程入口，也不公开完整内部 Runtime。

## 同型贡献与来源定位

普通作者继续通过公开 `account.Declaration` 提供账号、工具、通知和输入 codec；内部 Workspace／附件合同按实际消费者保留在内部。受控示例 [`testdata/repository-platform`](../testdata/repository-platform/README.md) 将第二个仓库来源与 Scion 同时装配，复用公开账号示例及原通知和 Workspace owner，不复制 Scion schema 4 成员协议。

通知关联 Workspace 使用完整 `SourceID{Provider, Channel}` 查找；选择卡片从所选 Provider 唯一解析来源，通知保存使用原 Key.Source，重试使用所属声明的路径。新 intent 保存来源，旧 intent 仅由冻结账号 Provider 唯一推导；身份不匹配或能力缺席直接拒绝。目录仍为各贡献声明的 `<provider>-workspace-intents`，后续推进仍是原 Workspace operation／writer，不能因此为一个 Room 创建多个 Workspace。`notification_workspace_offers` 按 provider/channel 投影；`scion_workspace_offer` 仅为既有客户端保留。

同型前端表单在现有 `platform-contributions.mjs.tmpl` 中静态装配，通过当前表单、保存连接或通知来源选择贡献。固定 profile／repository 控制协调共同主体、草稿及晚结果，不提供任意表单 schema、动态加载或第二份全局 registry。资源须在 `resources.json` 中显式归属，并提供既有生成规则要求的 `assets/styles/<provider>.css`；未选入时静态 import、embed 字节和 HTTP 资源同时排除。声明与配方示例及受控资源验收见上面的示例目录。

保留限制：每个 Provider 只支持一个通知关联 Workspace 来源；现有耦合通知设置仍为单一 owner，私有 askpass 仍显式限制为一个适配器。飞书范围通知及历史 profile 字段、Scion schema 4／旧键和 GitLab 耦合设置分别保持，不据本批宣称任意授权家族或范围通知家族可并存。Gmail 独立来源继续使用原公开通知配置入口。


## 接口兼容与验证边界

公开作者合同为本页的工具、通知／持久输入、账号／普通查询及引用能力；Workspace、附件及原生授权差异的必要内部接点继续由所选内部贡献消费。公开薄别名不授权直接导入 internal，也不授予 manager、writer、锁或部署管理权限。缺能力明确拒绝，原 ID／unknown／pending、撤权／取消后的物理完成及旧树保护沿原 owner 保持。

生产接线或协议变化后，复验受影响的真实消费者、旧状态读取、撤权及关闭重开。按[组合矩阵](../testdata/platform-matrix/README.md)核对源码、构建输入、资源与 Linux 隔离证据。最终归档的安装、升级和恢复另按[交付指南](../build/README.zh.md)验证。
