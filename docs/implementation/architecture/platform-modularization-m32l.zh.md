# M3.2L：Linux 多用户差异装配与运行边界

状态：**已完成 M3.2L 阶段出口**。日期：2026-12-04。对应[模块化方案 M3.2L](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。开工 HEAD `338b8d2427167fbda3fbd91be5a71fa318a6c6f8` 加原工作树；保留 M3.1／M3.2、测试拆分和其他未提交改动。本批不提交、不发布、不安装或升级日常服务。

## 组合与原装配路径

受验组合为 Linux amd64、Ubuntu 22.04.5、standard、GitLab＋飞书＋Scion、`selected/v1`、多用户 SRT。使用冻结源码构建的 SDK 候选与同源 Room integration 测试程序。已有 standard 归档仅提供锁定 Node／DSH／SRT 依赖；容器内将主程序替换为本轮候选后重新通过生产 `InstalledConfig` 测量。该目录不是本轮交付归档，也不经过安装、升级或备份恢复入口。

| 原接点 | 本批验证及保留范围 |
| --- | --- |
| `spaceServer.assemble`／`newSpaceRuntime` | 同一所选 Catalog，按登记 User／Space 绑定 `ForSpace`、Source、私有 Home、账号、临时目录和新运行代际 |
| `openApplicationCatalog`／`ForSpace`／原 grant writer | 部署配置允许的 GitLab 托管应用、全局 callback 的所属 Space；浏览器与执行凭据不能获得部署管理权限 |
| `startPlatformConnections`／`connectionEnvironment` | 每个 Space 独立的飞书原生 runtime 与 CLI 配置／数据／临时目录；程序由控制面选择，外来 profile 不成为本 Space 的凭据 |
| 账号 HTTP／进程与 `platformCalls` | GitLab 项目／飞书目录经正常查询路由和实际候选 CLI；冻结账号、主体版本、取消和物理完成仍归原 owner |
| 所选通知与 Workspace 来源 | 两个 Space 分别配置 GitLab todos，原 worker 实际读取受控 HTTP，保存各自的来源／账号／目标；共享部署仍不提供仓库 Workspace offer，正常 apply 拒绝 |
| 生产 SRT factory | 原 `selectAgentExecution`、实际主机／命名空间检查，再由 SpaceRuntime 绑定用户和空间；普通 UID 读取自己的工作区、拒绝另一 Space 私有目录及错误 binding／未冻结程序 |

实际复核与验证未暴露生产接线缺口，没有需要替换或删除的生产路径；本批仅增加测试、验收入口和说明。没有新增 Linux 平台实现、注册表、授权开关、账号／通知／Workspace owner 或操作持久目录。共享服务仍由同一普通操作系统账号运行；平台 CLI 是服务端受控进程，Agent 执行才使用 SRT。两条边界分别留证。

适用与拒绝范围：GitLab 托管应用、飞书私有 CLI 和 Scion 账号／受限进程读取沿原能力接入；Scion 的跨 Space 凭据、注销／重开与无 Selection／通知依赖的账号查询复用原用例，仓库 Workspace 在共享部署明确拒绝。补充夹具在编入 Gmail 的情况下验证 Desktop 授权于原部署门内拒绝，未启动授权会话或取得凭据；实际三平台候选不包含 Gmail。部署禁用的 GitLab、复制到另一 Space 的 grant、其他不支持的 scope 复用既有明确拒绝用例。本批不扩大这些平台的多用户支持范围。

## 可复验入口

新增 `TestPlatformHostedAssemblyIsolation` 和 `TestPlatformHostedDesktopAuthorizationRefused` 可在原 integration 分组运行；Linux 专项 `TestPlatformHostedLinuxSRT` 还要求普通 UID、显式环境变量、隔离容器、固定依赖和实际 CLI。普通测试不会自动访问 Linux、真实账号或模型。

```sh
go test -tags integration ./internal/room \
  -run '^Test(PlatformHostedAssemblyIsolation|PlatformHostedDesktopAuthorizationRefused|NativeAuthorizationNormalProductReadAndRestart)$' \
  -count=1 -timeout=120s
go test -race -tags integration ./internal/room \
  -run '^Test(PlatformHostedAssemblyIsolation|PlatformHostedDesktopAuthorizationRefused)$' \
  -count=1 -timeout=120s

# 在冻结源码上构建测试消费者及既有受控进程；候选沿原 SDK Build／Verify：
go test -c -tags integration -o /PRIVATE/room.test ./internal/room
go build -o /PRIVATE/query-helper ./testdata/account-platform/query-native

# Linux 宿主上，以已有隔离镜像运行一轮；输出目录必须全新：
sudo python3 testdata/linux-delivery/modularization.py \
  --source /PRIVATE/frozen/source \
  --candidate /PRIVATE/current-sdk-candidate \
  --room-tests /PRIVATE/room.test --query-helper /PRIVATE/query-helper \
  --runtime-archive /PRIVATE/locked-standard-runtime.tar.gz \
  --image EXISTING_SYSTEMD_IMAGE --output /PRIVATE/new-evidence
```

验收器复用原 Linux delivery 的镜像／宿主服务盘点合同；不另建平台选择矩阵。容器不发布端口、外部网络关闭，不挂载日常 Home、身份、安装或工作区。采用普通 UID 999、`NoNewPrivileges` 和空 capabilities，实际执行目录放在容器自身文件系统，只有报告向外导出。源码副本仅对既有私有可执行夹具补普通账号所需的读取／执行 mode；文件字节不变，mode 差异单独记录。

## 结果与来源

本轮私有材料位于 `.local/acceptance/platform-modularization-m32l/`，包括开工状态、源码清单、SDK Build／Verify、候选／测试程序／辅助程序／SRT 输入摘要、完整命令和失败／重跑回执。最终独立完整一轮为 `remote/attempt-4/summary.json`，状态 `passed`。

| 最终输入／结果 | 证据 |
| --- | --- |
| Linux 开发候选 | `dev-3e491edf1914`，SHA-256 `6100499a5a4a157e2221f89846d16c536bbbad5cf6f74af9dec1e71b94303a57`；SDK Build／Verify 及 883 个编译输入逐项核对通过 |
| 源码来源 | 2701 个文件的冻结快照；隔离快照仓库 commit `3e491edf191414d60cb432d242a502775e87dc1b` 仅用于候选来源标记，不是日常分支提交。当前工作树的 2134 个适用源码／测试／配置输入与快照逐字一致 |
| 双用户实际 Linux／SRT | `hosted-srt.json` 通过，37.815s；普通 UID 999 的两个独立 Space，正常 HTTP／实际候选 CLI、通知读取／暂停、新 runtime／epoch 及旧执行凭据失效。`ordinary/srt/assembly.json` 保存各自来源、目标与原持久设置 |
| 实际执行边界 | `ordinary/srt/report.json` 的两个 Space 均通过物理程序、错误 binding／未冻结程序拒绝、另一 Space 私有文件不可读、工作区可写、环境过滤及实际 DSH／ACP 正常关闭；无模型 turn |
| Linux 生命周期与适用差异 | `lifecycle.json` 的 18 个顶层用例通过，18.935s；包括 Scion 个人／共享凭据、飞书个人／共享接入、Call／私有凭据清理、第二同型来源、原 ID／unknown、部署禁用／跨 Space grant 与关闭超时 owner |
| 本地回归 | 正常 hosted／个人原生授权分组通过（9.680s）；双用户／拒绝门 race 通过（13.305s）；architecture、Catalog／Extension 和公开平台包通过。Python 编译／帮助入口和 diff 检查通过 |
| 环境与清理 | Linux amd64／内核 5.15.0-101、Ubuntu 22.04.5 镜像，构建 Go 1.27.1／Node 24.22.2；原服务 PID、启动时间、物理 executable 和单元摘要前后一致，所有本批临时容器已删除 |

`remote/input-audit.json`／`remote/source-files-final.json`、`local-source-match-qualified.json` 和 SDK record 关联上述输入；原始程序与锁定依赖仍保留在远端私有验收根。本轮复验以最终受验程序为准，没有沿用旧程序的功能通过收据。

生命周期补验复用原公开账号和 hosted 用例：慢 HTTP／真实阻塞进程覆盖取消、超时、账号切换、成员撤权与关闭；Call 必须等到进程及私有凭据清理完成，迟到结果不发布。原 ID／unknown、第二同型来源及独立 Workspace 重试由既有贡献用例复验；关闭超时保留原 manager／computer／锁，释放后才能重开。双用户专项另外通过正常 Space archive／restore 检查新 runtime／epoch、原账号与设置以及旧执行凭据失效，另一用户的 runtime 保持就绪。

失败记录保留：本地夹具先后修正了公开视图不含原生账号 ID、macOS 物理路径、恢复期 `busy` 和通知设置归一化后的版本／起点。第一次 Linux 专项在实际 SRT 隔离检查之后，因把进程探针目录当成新 ACP generation，被原 Session 恢复保护拒绝；改为两个独立 generation，未放宽生产恢复合同。首次远端模块下载超时后，补齐有校验的同版本模块缓存；根 module 依赖文件保持原样。

整体 `-tags e2e` 编译曾暴露旧真实验收测试仍使用已退役 DTO（如 `platformMemberView.GitLab`）的漂移，保留编译日志。本阶段显式 opt-in 的 Linux gate 使用可编译的 `integration && linux`，不据此声称完整 e2e 或完整 Room 套件通过。

## 完成边界

M3.2L 完成。M3.3 仍须将本轮 Linux 证据与其最终源码和候选对应；相关生产输入变化时复验受影响部分。M3.3 的最终 16 组合、独立作者联合冻结与 M4 的实际归档安装／升级／恢复保持独立；真实平台账号、SSO、模型 turn、其他发布目标和正式发行不在本轮范围。
