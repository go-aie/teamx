# M4：core 默认产品与交付消费者

状态：**已完成 M4 默认产品与实际交付出口**。日期：2026-12-04。对应[模块化方案 M4](../../PLATFORM-MODULARIZATION-AND-SELECTIVE-DELIVERY-PLAN.zh.md)。开工 HEAD `338b8d2427167fbda3fbd91be5a71fa318a6c6f8` 加已有工作树；保留 M3 及其他未提交内容。本批不提交、不发布、不升级日常服务。

## 产品、旧记录与配方

唯一产品描述为 `build/recipe/platform-delivery.json` 的可选 `product_defaults`，继续使用 schema 2；Go Build、JS 与生成的 `internal/delivery/policy.json` 验证同一来源。无效产品键、空值、未知字段、未知／重复／未排序平台及未知变体拒绝；旧策略没有该字段时，各档位产品保持历史选择。

| 情形 | 解释 |
| --- | --- |
| 新包不传 `--recipe`，profile 为 core | 显式空平台、`selected/v1`；只供应 Node／DSH 基础项，无平台 helper／CLI／宿主平台依赖 |
| 新包不传 `--recipe`，standard／full | 原三平台、`legacy-full/v1`；standard 不带 Git，full 仍受目标发行门槛限制 |
| 显式 Build 配方省略 platforms／resource_variant | 原三平台／`legacy-full/v1`，包括显式旧 core；空数组仍表示空选择 |
| 历史记录缺 composition | `DefaultComposition` 始终按原三平台解释，不按新 core 产品默认值重释 |

Gmail 显式可选。profile 仍决定供应方式，platforms 决定能力上界；部署权限与多用户／SRT 准入保持原 owner。没有新增安装档位或服务升级迁移。

新 core 的 ID 为 `1e328d1ea02e844427da05ac3870c6086d167372fb291b5c170043232c9e06ca`，`default=false`。默认 standard／full 及历史 core 的 legacy 组合 ID 保持 `a9850c0ab578857cef58ecad7966c22cb5880d4e9f39c98380217d3ff3de443c`。

## 包名与消费者

`Composition.default` 保持原平台集合含义；`IsProductDefault`／JS 对应纯函数比较完整组合 ID，包含扩展入口与资源变体。历史 default 或当前档位产品默认使用原简洁包名，其他组合追加完整 ID。SDK 候选继续按原规则命名，新 core 原始候选带摘要；打包器通过原 manifest-link／SDK 记录接纳确切候选后采用发行包名，不改写原记录。

Snapshot 的初始文件名语法允许摘要，但解包后必须与 `packageName` 和 manifest 完全对应。Release 候选同样核对组合与简洁发行名；离线 ZIP 延续精确 standard 身份，core 不能变成常驻安装包。manifest／doctor／服务／备份按明确组合推导；历史记录依旧走原默认解释。prepared 依赖缓存仍按实际供应和输入共享，CI 自动产品计划先投影实际组合；已有最终归档无论 dev 或 release 都拒绝覆盖，包括新旧 core 同名但不同组合的情形。

## 必要的 M3.2 有界修复

实际交付回归发现 `access.mjs → space-reset.mjs → platform-contributions.mjs` 把登录页连到受保护的平台 UI 模块，真实 quick 启动返回 401。共享 reset 组件改为接收展示回调，由已登录的 `app.js` 注入同一静态贡献；首次使用／加载页保留通用的系统登录保留说明，不再加载平台 UI。平台专属文案和生成贡献仍归原平台，未扩大匿名资源许可，没有动态加载或第二个注册表。

重新验证空集合、原三平台 selected 的 SDK／传递依赖／符号／HTTP／资源和桌面／手机浏览器，以及全部 Web 和真实登录页依赖图。所有最终归档重建于该修复后的源码。只改变共享资源消费，M3 的账号、授权、通知、贡献查找和存储合同未变；Linux 使用新归档复验运行与交付差异。

另修正两条服务升级测试仍匹配旧 GitLab 文案的断言；生产通用应用文件保留／错误行为未变。完整 smoke 现在复用登录页依赖检查，并在 ACP fixture 正常关闭、重启后读取已发送消息，验证输入／历史恢复。

## 复验入口与范围

```sh
node scripts/generate-delivery-policy.mjs --check
node scripts/check-packaging.mjs
go test ./internal/delivery ./internal/architecture
go -C build test ./...
node --test --test-concurrency=1 scripts/package-*.test.mjs scripts/deploy-*.test.mjs
node --test internal/web/tests/web*_test.mjs

go test -tags integration ./internal/room \
  -run '^Test(Service|Installed|Bundle|Doctor|Delivery)' -count=1 -timeout=300s
go test -tags integration ./internal/room \
  -run '^Test(PlatformMatrixPopulatedRecovery|SavedPlatformInputsOfflineAndMissingCodec|SavedInputsMissingCodecPrecedesCleanup)$' \
  -count=1 -timeout=180s

python3 build/resource_matrix.py --platforms --output OUTPUT_EMPTY
python3 build/resource_matrix.py --platforms gitlab lark scion --output OUTPUT_DEFAULT
python3 build/delivery_matrix.py --products --jobs 2 --output OUTPUT_NATIVE
```

M4 有界模式沿用原归档器、完整 smoke、core 常驻拒绝、SDK 输入／平台资源检查、原 macOS launchd 安装与备份恢复；覆盖新 core、默认 standard、Gmail 自定义 selected、显式旧 core、允许目标的 full 以及默认 standard 的实际第二版本。产品模式补核实际 snapshot transport；依赖投影用现有 16 组合 × 三档位测试，不重建另一套矩阵。

Linux 复用 `linux_delivery_matrix.py --deployment-only`，另提供 `--other-archive` 验实际不同组合归档的拒绝。仅挂载本轮冻结源码、测试归档与报告，外部网络关闭，不挂载日常 Home、工作区或安装根。实际三平台 standard／selected-v1／multi-user／SRT 使用普通 UID、原安装器和生产 SRT／DSH／ACP，无模型 turn。

```sh
sudo python3 build/linux_delivery_matrix.py \
  --archive STANDARD_SELECTED_ARCHIVE --next-archive SAME_COMPOSITION_NEXT_VERSION \
  --other-archive DIFFERENT_COMPOSITION_STANDARD_ARCHIVE \
  --deployment-only --srt-probe FROZEN_SRT_PROBE --source FROZEN_SOURCE \
  --image EXISTING_SYSTEMD_IMAGE --output OUTPUT_LINUX
```

## 验收结果

正式证据保留在 `.local/acceptance/platform-modularization-m4/`。

| 证据 | 通过范围 |
| --- | --- |
| `native-final/summary.json` | macOS ARM64 的新 core、默认 standard、Gmail selected、显式旧 core、full 及 standard 第二版本共六份真实归档；完整 smoke、原 SDK／资源／原生依赖检查通过 |
| `native-final/*/snapshot.json`／`transports.json` | 六份实际 snapshot transport 的文件名、manifest、SDK 记录、源码输入及摘要通过；新 core 与旧 core 均可用简洁包名，自定义 Gmail 必须保留完整摘要 |
| `collision.json`／`offline.json`／`core-offline-refusal.json` | 真实新旧 core 同名不同组合拒绝覆盖，已有归档字节不变；默认 standard 离线 ZIP 保留原始归档，新 core 不能进入 standard 离线安装入口 |
| `product-core/archive-symbols`／`archive-runtime.json` | 实际归档主程序无四个平台专属原生符号、API／CLI／资源；离线 help／静态装配不取资源，正常 Room／指导正文及运行目录不生成未选平台状态；CLI 执行 tripwire 为零 |
| `native-final/installed-*` | 两份真实 launchd 安装通过：默认 standard 完成实际第二版本升级、备份／原路径恢复和跨组合拒绝；Gmail 自定义安装另验证实际 HTTP 资源、有效 Skills、桌面／手机浏览器。测试 job 与日常 label 隔离，前后无残留 TeamX launchd job |
| `linux/archives-audit.json`／`linux/systemd-final/summary.json` | Linux amd64 三份 full-smoke 归档：实际三平台 standard／selected-v1 的两个版本，加不同资源变体的 default standard 拒绝用归档；原安装器、普通 UID、systemd／SRT、跨组合拒绝、同组合升级、备份恢复与显式停止通过 |
| `linux/systemd-final/.../srt-initial`／`srt-upgraded` | 两版本均在 UID 999、NoNewPrivs=1、空 capabilities 下通过实际命名空间、DSH 版本、ACP handshake 与正常关闭；无模型 turn |
| `resources-empty`／`resources-default` | M3.2 有界资源修复后的两个实际 SDK／HTTP／资源／指导正文及桌面／手机浏览器代表通过；未重跑无关 16 组合业务矩阵 |
| `contracts-final.log`／`sdk-final.log`／`web.log`／`packaging-serial.log` | Go 交付／架构和独立 SDK 通过；1,083 项 Web、157 项串行打包／部署脚本测试通过。`service-final.log` 的服务／安装／doctor 分组与 `missing-capabilities.log` 的旧树／缺 codec 回归通过 |
| `guide-export.log`／`input-audit.json`／`source-inputs.json` | 收尾安装说明／待发布说明更新后，32 项导出／发行说明测试通过；六份本机归档的 1,002 个不同输入与当前源码逐字对应，唯一后置变化为安装指南，明确保存新旧摘要；Linux 三归档单独核对 SDK、主程序／helper 及其全部源输入 |

归档验收绑定冻结源码、SDK 与确切字节。安装指南随后完成纯文档更新，由导出／发行说明测试独立验证；归档内旧版指南仍以 manifest 摘要为准。本轮产物用作验收，不作为正式发行，未把文档收尾说成重新制作过归档。当前运行／打包逻辑及所选资源没有后置漂移，后续正式打包会沿既有 asset 映射带入更新后的指南。

Linux 实际组合为 `b39b83ebec3e53aaebbb127996f8cf9c7bc8d745fcb7861246f322569ec6f105`；初始归档 SHA-256 `b8e06bd789de343a8afbbe5e73b4b6f268ed7635c9db846e70635f6762c75d9c`，第二版本 `8cfbef4cafd0d62740d077d8f040c0aa0d164f7cadb6425b583d692e7c4b8e1c`。不同资源变体的拒绝归档为 `bca8952897728f55814de560434ba846896a43b7f6aaee3eb10e313f1003b83e`。原宿主服务 PID、启动时间、物理程序及 unit 摘要前后一致；本轮正式和诊断容器均已删除。

## 失败、修复与复跑

首次真实 quick 检查暴露上述登录页依赖问题，修复后真实启动及最终归档全部重新通过。服务分组原有两条旧错误文案断言改为当前通用应用配置文案。脚本全量并行轮出现一次监督器时序失败，独立复跑通过，随后原 157 项完整串行轮全部通过。

新 core 复用符号探针时，验收器漏传 SDK 编译包清单而触发 StopIteration；改为从实际 SDK 输入派生 ImportPath／GoFiles，完成所有原有断言，并沿原 `--resume` 重验已有归档。没有修改产物、填空包清单或放宽符号规则。

Linux 两次初始安装在 SRT 预检中失败。隔离诊断副本保留 stderr 后确认 DSH launcher 报 `Cannot fork`：容器 256 PID 预算使 systemd 默认 TasksMax 只有 38。相同诊断程序与权限在 38 时失败、153 时就绪。验收容器改为有界 1,024 PID（该镜像对应 TasksMax 153），保留 2 GiB／1.5 CPU、普通 UID、空 capabilities 和全部 SRT 校验；探针改为单文件只读挂载，避免私有宿主父目录阻挡普通 UID。诊断副本不作候选；最终完整一轮使用原三份归档，未改变产品 unit、超时或执行保护。原失败、诊断对照及最终完整收据均保留。

本轮仅删除自身新建的三份 prepared 缓存 payload 以回收临时空间，原缓存和全部受验归档／原始 SDK 记录保留；没有清理用户数据。

没有执行真实平台账号、远端写入、模型 turn、SSO、签名／公证或正式四目标发行。Linux full 的 Git/TLS 阻断及 core 常驻安装限制继续保持；历史 core 用户须使用匹配配方，不能跨组合升级或自动裁剪数据。
