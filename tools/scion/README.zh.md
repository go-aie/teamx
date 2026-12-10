# 独立 Scion 工具

> 脱敏说明：历史验收身份和目标已通用化；原始回执保留在本地私有材料。示例值不表示示例环境已经验收，原结果与限制不变。

`teamx-scion` 是只依赖 Go 标准库的原生 CLI 封装，每次先核对 **scn 0.1.33**，再原样执行命令。不导入 TeamX 内部包，不调用内部协议，不重写 Review API。通过 TeamX 开发与评审的首次配置见 [Scion 使用说明](../../docs/scion.zh.md)；本文维护安装、认证与执行细节。[接入方案](../../docs/SCION-SOFTWARE-DEVELOPMENT-PLAN.zh.md)的 S1–S4 已实施，真实流程与未验项见 [Scion 验证与待验项](../../docs/scion.zh.md#验证与待验项)。

## 安装

新的 standard／full 包包含固定 **scn 0.1.33**，与 `teamx-scion` 一起安装；core、旧包及源码运行可按下述方法自行提供原生程序。封装本身不自动下载、安装或升级。已保存的 0.1.13 连接资料继续作为账号凭据证据读取，实际执行仍须使用 0.1.33。

[scn.lock.json](scn.lock.json) 固定官方 [Scion v0.1.33 发布](https://scion.opencsg.com/OpenCSG/scion-team/scion/releases/v0.1.33) 的四个平台归档、归档 SHA-256 和原生二进制 SHA-256；归档摘要已与该发布的 `SHA256SUMS` 核对。不复用旧版本的归档或摘要。

1. 下载与服务系统、架构对应的归档及 `SHA256SUMS`；需要登录的仓库使用有读取权限的账号，凭据不要写进命令参数、仓库或共享日志。
2. 核对发布清单及 lock 中的摘要，检查压缩包内容，再解包到新的空目录。
3. 源码运行可在 TeamX 仓库根目录构建并安装：

   ```sh
   mkdir -p bin
   go build -o bin/teamx-scion ./tools/scion
   install -m 0755 /absolute/path/to/extracted/scn bin/scn
   bin/scn --version
   bin/teamx-scion --help
   ```

构建完整包时由打包器执行下载与双重摘要校验；私有上游的构建鉴权、离线缓存见[打包指南](../../packaging/README.zh.md#scion-发布依赖)。最终用户安装完整包无需下载凭据。

二进制解析顺序：显式 `TEAMX_SCN_BIN` 绝对路径 → `teamx-scion` 同目录的 `scn` → 服务 PATH 中的绝对目录。不搜索成员 Workspace，不接受相对覆盖路径或相对 PATH 项。显式覆盖失效不会回退；存在但不可运行的同目录依赖也会清楚报错。依赖缺失、版本探测失败（上限 5 秒）或版本不符返回 127，并提供安装诊断，不运行实际业务命令。

已安装个人服务绑定控制面物理 release 的 `teamx-scion`，管理员 `TEAMX_SCION_BIN` 覆盖优先；原生 `scn` 从已选封装同目录解析，`TEAMX_SCN_BIN` 覆盖优先。两层覆盖须为规范化绝对路径；安装缺失、不可执行或覆盖失效均不回退到其他程序。列表预检、版本／subject 核验、帮助、业务及 Workspace 使用同一选择结果，并以唯一的 `TEAMX_SCN_BIN` 注入封装；版本探测后也不重新解析符号链接。变更服务环境后需重启。

独立个人／源码运行保留每个 profile 的外部程序；无 profile 时按服务同目录、绝对 PATH 发现封装，没有封装且无显式覆盖时可发现原生 `scn`。直接选择原生 `scn` 无需另装封装或重复依赖。连接 profile 的历史 `executable` 继续参与原凭据证据，但在服务管理模式不选择实际程序；多用户源码服务同样由可信服务环境选择程序。升级不改写旧连接、账号或成员授权。凭据快照、目的地址与固定版本／账号检查保持。Agent shell 临时修改 PATH、环境或 `cd` 不影响服务端选择；旧 Session 的 DSH／Agent CLI 独立保留。多用户支持连接、通知及远端 Issue／Review 调用；已验证的 Linux amd64 standard＋SRT 新构建还支持普通 Room 的独立受管副本，宿主文件与未受管目录仍限制，见[使用说明](../../docs/scion.zh.md)。

## TeamX 页面登录

正常使用见 [Scion 使用说明](../../docs/scion.zh.md#首次配置)。页面填写实例后，自动检测当前服务受管目录中的账号；单个账号自动选中，多个账号显式选择。没有可用账号时，可在页面输入 PAT 登录；后台生成新的 profile ID，调用固定 CLI 的 `login --with-token`（仅经 stdin 传入 PAT），再用 `whoami` 核实账号。成功后保存连接，无需手工准备 profile。

PAT 不进入命令参数、公开响应、Room、成员环境或连接 JSON；凭据文件仍由 scn 在服务私有目录中保存。重新登录始终创建新 profile，原连接和在途调用继续使用原凭据，直到操作者保存替换引用；保存时沿用现有引用确认和调用结清。登录可取消，服务退出会等待登录进程结清；失败或取消清理本次未完成的新 profile。

检测只枚举当前服务的受管 profile，不隐式扫描全局登录文件或 Keychain；已有手工配置也可自动发现。原生 device flow 是否可用仍取决于服务端能力，本次页面入口使用 PAT，不需要 device flow。

## 独立调用与环境

帮助、版本和原生用法错误无需登录、Workspace 或业务 API：

```sh
bin/teamx-scion --version
bin/teamx-scion help review
bin/teamx-scion review show --help
bin/teamx-scion review comment --help
```

每次调用使用新的临时私有 HOME、XDG 配置和缓存目录、Scion 配置文件与默认空凭据路径，结束后删除。强制 `SCION_CREDENTIALS=file`、`SCION_NO_DAEMON=1`；不读取 Keychain 或操作者全局 Scion/Git 配置。仅保留 PATH、语言、时区、TLS 证书与代理环境，以及以下显式运行输入：

| 变量 | 含义 |
| --- | --- |
| `SCION_ENDPOINT` | 明确的仓库服务地址 |
| `SCION_HUB` | 明确的 Review Hub 地址；TeamX 始终显式设置，不依赖 CLI 的默认推导 |
| `SCION_REPO` | 仓库 canonical name，原生 `--repo` 也可指定 |
| `SCION_CREDENTIALS_FILE` | 已登录的隔离凭据文件绝对路径；未提供时只使用本次临时空路径 |
| `SCION_AUTHOR` | 明确的非秘密提交作者，如 `Developer <dev@example.com>`；也可使用原生 `--author` |

`SCION_TOKEN` 始终被过滤，即使操作者环境中存在也不会覆盖已保存登录。其他 `SCION_*`、Git 环境、SSH agent、其他平台和模型凭据均不传入原生进程。版本探测只用空凭据和临时配置，不注入上述运行输入。原生参数保留，帮助由 scn 自己解析，不通过扫描参数中的 `--help` 改变认证或执行方式。

Linux 多用户的已准入 Scion 调用由部署显式注入 SRT；缺少该能力时拒绝执行。需要额外 CA 时，部署可设置 `TEAMX_SCION_TLS_CA_FILE`，文件须已在受保护 release 的只读授权内。该隔离路径将 CA 传给 scn 的 `SCION_TLS_CA_FILE`，继续核验证书、主机名和部署批准的 origin；wrapper 的空凭据版本探测保持原规则。成员工具、账号查询、通知、服务私有 CLI 及其必要核验共用该隔离路径，见 [R1a.2 记录](../../docs/implementation/scion-execution-r1a2.zh.md)；操作者登录／检测保留原 native 路径。个人部署也仅传递服务显式配置的 `TEAMX_SCION_TLS_CA_FILE`，不继承 Agent 的原生 TLS 覆盖；证书及主机名校验保留。

Linux amd64 standard＋SRT 的新构建可将普通 Room 的已准入成员工具绑定到一个显式初始化的受管 Scion 副本，执行显式 commit、任务分支 land 与 Review 创建／更新。业务命令复核原副本的仓库身份；version／whoami 仍使用本次私有材料，同伴副本、Space 根和原 profile 不授权。成员 `-C`、clone/import 和 Git 继续拒绝。沿原部署能力选择，无新增配置、缓存或个人版迁移要求；既有服务不自动升级，见 [R3 记录](../../docs/implementation/scion-execution-r3.zh.md)。

同一组合的新构建支持 Scion 协作的并行独立副本、准确依赖的原生 `cherry-pick`、任务分支发布、交付与退役。部署须具备真实 owner、有效 SRT、私有账号／成员目录命令及任务源必要能力，无新增用户开关。R4.1／R4.2 已通过，见 [R4.2 记录](../../docs/implementation/scion-execution-r42.zh.md)；完整代码评审／目标合入策略、正式发行及日常服务升级仍分别处理。

独立运行由操作者明确提供 endpoint、Hub 和 profile。TeamX S2 在服务端约束连接身份与凭据目的地址；独立封装本身没有成员连接上下文。工具使用账号实际权限，不构成平台权限沙箱。不要把 shell 中已有的全局配置当作成员绑定。

操作者可用**原生 scn** 为独立 profile 登录；目录权限为 0700、凭据文件为 0600，通过 stdin 提供可交换 PAT：

```sh
env -u SCION_TOKEN \
  SCION_CREDENTIALS=file \
  SCION_CREDENTIALS_FILE=/absolute/private/profile/credentials.json \
  SCION_NO_DAEMON=1 \
  bin/scn login https://scion.opencsg.com --with-token < /absolute/private/pat.txt
```

常规工具不负责登录、切换账号或查找凭据。使用已登录文件进行只读调用：

```sh
export SCION_CREDENTIALS_FILE=/absolute/private/profile/credentials.json
export SCION_ENDPOINT=https://scion.opencsg.com
export SCION_HUB=https://scion.opencsg.com
bin/teamx-scion --json whoami "$SCION_ENDPOINT"
bin/teamx-scion --json repo info demo/teamx-demo
bin/teamx-scion --json --repo demo/teamx-demo review ls --state all --limit 100
```

## 执行合同

封装保留启动时的 cwd。TeamX 在成员有效 Workspace 启动；未配置时使用本次临时目录。按子目录运行显式使用原生 `-C PATH`，相对路径由原生执行目录解释。参数通过 argv 直接传给 scn，不使用 shell，也不转换 GitLab 命令、对象或 JSON schema。

stdin 支持文件和管道；stdout/stderr 按字节流转发，不增加标题或重写 JSON。Unix 使用独立会话与进程组，不继承控制终端；原生输出通过管道转发。正常结束也清理同组遗留后代。SIGINT/SIGTERM 取消会终止原生进程组、等待结清并清理临时目录，返回 130；版本探测阶段同样受取消管理。首期关闭自动 daemon，不应在常规任务中显式启动 daemon 或执行 self-update。

原生正常退出码保持不变：0、1、2、3、4、5 分别保留原意；5 既可能是认证失败，也可能是权限不足。依赖/启动错误为 127，取消或信号终止为 130。封装没有自动重试或 REST 回退。远端写入在超时、取消、断流后的结果可能未知，应先只读核对实际目标，不能重复创建 Review、评论、提交或发布来探测结果。

原生开发语义仍须遵守：指定路径 commit（没有 Git 暂存区）；`scn land` 发布当前分支，`scn review land N` 才是 Review 合入；使用完整 Scion ObjectId；发布后核对实际 head；评审用 `switch --detach FULL_HEAD`。团队开发、修正与复审流程见 [Scion 使用说明](../../docs/scion.zh.md#日常使用)。

## 验证

```sh
make test-race TEST_PACKAGES='./tools/scion'
go vet -tags=integration ./tools/scion
TEAMX_SCN_BIN=/absolute/path/to/verified/scn \
  go test -tags=e2e -race ./tools/scion -run '^TestPinnedScnOffline$'
```

前两项为组件验证；最后一项额外使用固定官方二进制验证离线帮助、版本、原生用法错误、相对 `-C`、JSON 和配置隔离。组件测试覆盖 argv/stdin/输出/退出码保留、二进制解析、错误版本、取消探测与业务进程、后代结清及无控制终端。未提供 `TEAMX_SCN_BIN` 时，官方二进制测试明确跳过。当前验证范围见 [Scion 验证与待验项](../../docs/scion.zh.md#验证与待验项)。

连接与页面回归由 `make test-race TEST_PACKAGES='./internal/platform/scion ./internal/room' TEST_RUN='Test(Scion|Profile)'` 和 `node --test internal/web/tests/web*_test.mjs` 验证。`TestScionRealLoginDiscovery` 通过 `TEAMX_SCION_AUTH_REAL=1` 显式启用，需提供 `TEAMX_SCION_TEST_CREDENTIALS` 私有原生 PAT 凭据源、`TEAMX_SCN_BIN` 与 `TEAMX_SCION_BIN` 绝对路径。

2026-11-07 已在隔离服务根实测两种 CLI 路径的 PAT 登录、自动发现、连接保存/验证及成员仓库读取，实际 subject 为 demo-user；原生 scn 路径的三份 Workspace clone 与重开回归也通过，没有仓库远端写入。实际浏览器控制仍超时，页面事件测试不能代替浏览器操作验收。

## TeamX 连接与成员绑定（S2）

正常页面使用无需手填 profile ID。下面保留命令行部署的手工登录方式，已有配置可由页面自动检测。在 TeamX 服务私有数据根目录（管理模式的 rooms 根目录）创建 `scion-profiles/<32位小写十六进制ID>/credentials.json`。`scion-profiles` 和 profile 目录均为 0700，凭据为 0600，不能使用符号链接。不要填写全局登录目录或任意凭据路径。

```sh
scion_profiles_root=/absolute/service/private-root/scion-profiles
scion_profile_id=0123456789abcdef0123456789abcdef
scion_profile_root="$scion_profiles_root/$scion_profile_id"
install -d -m 0700 "$scion_profiles_root" "$scion_profile_root"
env -u SCION_TOKEN SCION_CREDENTIALS=file \
  SCION_CREDENTIALS_FILE="$scion_profile_root/credentials.json" SCION_NO_DAEMON=1 \
  /absolute/path/scn login https://scion.opencsg.com --with-token < /absolute/private/pat.txt
chmod 0600 "$scion_profile_root/credentials.json"
```

页面「设置 → 平台连接 → 新增连接」选择 Scion，填写实例 HTTPS origin；仅独立个人／源码运行可指定外部 CLI 路径。检测后选择上述 profile 对应的账号，无需输入 ID；保存后自动运行固定 CLI 的 `--json whoami`。有效的 `scion:subject` 账号才能被成员选择。内部引用结构保持不变，例如（不含秘密）：

```json
{
  "provider": "scion",
  "url": "https://scion.opencsg.com",
  "cli_profile": {
    "version": 1,
    "brand": "scion",
    "profile": "0123456789abcdef0123456789abcdef",
    "executable": "/absolute/path/teamx-scion",
    "cli_version": "0.1.33"
  }
}
```

每名成员再到详情的工具设置单独选择 Scion 连接并应用。无工作副本可通过 `tools run scion --json --repo OWNER/REPOSITORY review ls` 读取 Review；启用工具不初始化 `.scion`。Workspace 设置选择 Scion 类型、仓库 HTTPS URL、分支和已验证连接，再显式应用，为每个 membership 分别 clone；留空分支会核实并冻结默认分支。提交作者每次用 `--author` 明确提供；三角色流程与验收见 [Scion 验证与待验项](../../docs/scion.zh.md#验证与待验项)。

服务为每次调用复制仅含当前 origin 的凭据至私有临时文件，并用该文件核对实际 subject 后执行同一调用；结束或取消后删除。原 profile 不被业务调用修改。此路径只验收原生 PAT，不承诺 refresh-token 轮换保存。原生错误输出保留；执行前检查失败返回 5 和安全分类，如 `identity_mismatch` / `credential_unavailable`，业务命令不启动。

在页面重新登录会自动创建新 profile ID，保存替换引用后重新验证，再核对成员绑定。命令行重新登录也应使用新 profile。替换引用、重新验证、停用、关房和退出均取消并等待在途调用。外部原地换号也会被下一次调用的 subject 检查阻止；已接纳调用只使用其已核验的凭据副本。帮助无需凭据，但仍要求该成员已显式绑定工具。

服务固定 Endpoint/Hub 为所选 HTTPS origin，拒绝指向其他 origin 的全局参数或仓库 URL，不继承全局 `SCION_*`。成员入口不执行 login/logout/token/config/daemon/self-update；这些由操作者维护。常规提交明确提供 `--author`。测试与实际边界见 [Scion 验证与待验项](../../docs/scion.zh.md#验证与待验项)。

协作新代码策略的 P3.2 已增加受管 `collaboration publish`、原意图只读恢复和对应 native 写入限制（隔离组件）。这一限制仅用于新代码策略，不改变普通 Room／既有协作。后续原入口、Review、返工、合入及正式收尾已在固定受限组合完成[P3.8b 联调](../../docs/implementation/scion-collaboration-code-integration-p38b.zh.md)；P4 已完成同一固定 macOS arm64 隔离组合的[综合验收](../../docs/implementation/scion-collaboration-code-acceptance-p4.zh.md)；其他实际部署组合的验收与日常服务采用仍待完成。评审期间依赖原服务持续维护同一 claim，关闭缺少成功证据时仍 unknown，不允许重放、重认领或强制解锁依赖。见[P3.2 记录](../../docs/implementation/scion-collaboration-code-publication-p32.zh.md)。
