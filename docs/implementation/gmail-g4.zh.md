# Gmail：个人可选交付与兼容

状态：**G4 已完成所验 macOS ARM64 个人开发交付。** 基线 `f22b571b2ac26724bb509b382cb1ad9321eeafd8` 及既有 G1／G2 工作树；初始 diff、状态与依赖固定于 `.local/acceptance/gmail-g4-20261203/`。本批仅验本机 macOS ARM64 未签名开发交付，不安装或重启日常服务，不调用真实 Google／模型，不扩大 G2 邮件读取范围。

| 接点／归属 | 已有合同 | G4 工作 | 验收入口 |
| --- | --- | --- | --- |
| Build recipe／静态装配 | schema 2、原三平台默认集合、selected/v1／legacy-full/v1、SDK 输入摘要 | Gmail 四平台 16 选择实际构建／接纳，默认及可选资源／传递依赖核对 | `build/gmail_delivery.py` |
| 原打包器／交付消费者 | core／standard／full 依赖供应、doctor／smoke、组合 ID、原生目标限制 | 代表组合实际归档、core 消费者拒绝、standard 接纳、同组合第二版及跨组合拒绝 | 原 package／ServiceDelivery 入口 |
| 原 registry／保存输入 owner | 授权 schema、codec、升级备份／恢复、缺能力预检 | 正常 Gmail 接入及持久 Inbox 后，缺授权／codec 拒绝且全保存树不变 | Gmail 定向测试 |
| 原平台功能 | GitLab／飞书／Scion 原依赖与帮助 | 保留原八组合／默认身份及各档位供应回归 | Build／delivery／Room 定向组 |

不新增 helper、CLI、下载依赖、程序探测或公共运行时合同。Gmail 交付包含 G1b 只读工具与 G2 通知实现；真实历史增量／新到信、G3 写入、G5 多用户仍按原门槛，不从归档验收推导。

## 实现

- 更新从静态描述生成的运行时交付策略，保留 `default_platforms = [gitlab, lark, scion]`。Go 消费者忽略空的原生程序依赖，不再把 Gmail 的空依赖解释成宿主 CLI 或 `bin/`／`runtime/` 供应检查；所属 helper 校验仍独立执行。JS 及 Go 升级矩阵扩展到四平台 16 选择，原八组合及各档位依赖保持。
- 管理器在恢复操作、刷新及旧会话配置写入之前核验已保存授权，并复用 Store 的只读保存能力预检。当前权威输入即使在开启自动旧格式转换的启动路径也必须通过；已有转换 fence 交回原升级 owner 恢复。不新增 Gmail 专属保存分支、writer 或转换器。
- 正常 Gmail 卡片连接、成员工具／通知配置、Runner → 持久 Inbox → ack 后重开真实保存树；原旧 Inbox 材料另经已有备份式输入升级转换为当前格式。构造中断打开操作后，分别缺 Provider、授权 schema、codec 的候选在普通／自动升级两条启动路径都拒绝且全树字节不变；恢复完整组合后保留通知进度。
- 新增仅 Gmail 的 `build/recipes/gmail.json` 与独立 `build/gmail_delivery.py` 验收器。只导出受控源码目录及扩展名，不复制 `gwscli-secret`、运行 HOME、凭据或缓存。候选仍走原 Gordis Build／Verify／打包接纳，归档走原离线下载缓存、许可、doctor／完整 smoke 和消费者；没有测试专用产品协议。

## 验证与限制

最终证据根为 `.local/acceptance/gmail-g4-20261203/`，最终汇总见 `completion.json`。静态矩阵及归档收据位于 `delivery-final/`。其首次真实归档升级检查在大型安装树遍历时触及五分钟测试时限，`summary.json` 的失败状态及 `real-archive-upgrade.json` 原样保留。以相同 Go verifier、确切原归档和十二分钟专项上限独立重跑，**369.56 秒通过**，见 `real-upgrade-final.json`／`.log`；仅修正验收脚本的专项时限，没有改变产品行为。未把超时尝试写成通过，也未覆盖旧收据。

组件、Build 模块、130 项原打包脚本测试及 6 项 Gmail Web 组件通过。`regression-final.log` 的最终代码定向 integration 通过；`race-verified.log` 覆盖 Gmail／原生授权与保存 codec 的定向 integration＋race；`vet-final.log` 为受影响包 vet。未执行全仓完整回归或全仓 race，不用所选正则冒充全量。

扩大回归时 `TestScionMemberAbsentPauseAndAccountReplacement` 返回既有 HTTP 400；单独重跑及撤去本轮启动预检的 overlay 均复现，见 `scion-recheck.log`／`scion-before-g4.log`，本批不修无关成员请求合同。`TestScionWorkspaceCloneCancelSettles/operation-cancel` 在高负载并跑时未及时启动，单独重跑通过；后续所选 Scion 组另有独立收据。这些不能写成全组通过。

旧资源变体的 Gmail 可选资源候选可经 Build／Verify；原打包器仍拒绝这种 `legacy-full/v1` 资源派生。自定义归档显式使用 `selected/v1`；普通旧默认及旧空选择的含义保持。没有放宽原打包消费者。

### 实际候选与归档

`delivery-final/summary.json` 保存各候选的原 SDK 记录、原始／派生输入摘要及归档 SHA-256。共 22 个实际候选：16 个四平台静态选择、3 个旧资源变体、Gmail core／full 及真实第二版本 standard。代表组合的 boot／HTTP／成员 Skill 检查使用空 HOME；网络拦截未观察到外部请求，未选平台没有凭据目录或原生程序执行。

以下均为 **macOS ARM64、selected/v1、未签名开发归档**，每份经原 doctor／完整 smoke，包含解包摘要、受限 PATH、首次启动／初始化、HTTP／Room、持久状态及进程清理。没有正式签名、发布或生产服务安装。

| 组合 | 档位 | 收据及实际归档目录（相对 `delivery-final/`） |
| --- | --- | --- |
| 原默认 GitLab／飞书／Scion | standard | `gitlab-lark-scion-archive/` |
| 仅 Gmail | standard | `gmail-archive/` |
| 默认＋Gmail | standard | `gitlab-gmail-lark-scion-archive/` |
| 空选择 | standard | `none-archive/` |
| 仅 Gmail | core | `gmail-core-archive/`；原服务安装入口明确拒绝 core，未建立 Home 或服务选择 |
| 仅 Gmail | full | `gmail-full-archive/`；原 Git runtime、对应来源及许可材料合同保留 |
| 仅 Gmail，真实第二版本 | standard | `gmail-next-archive/`；仅隔离源码副本新增空提交，未修改日常仓库 HEAD |

默认／全选／空选择的三份 standard 经原 Go 解包／消费者核验独立通过，见 `additional-real-consumers.json` 和 `real-consumer-*.log`。Gmail 的实际重新接纳、第二版本升级及跨组合拒绝由 `TestGmailDeliveryRealArchives` 在临时程序树中验证；它不注册 OS 服务。所有目标／档位声明仅限表中实际组合，不能扩大为 Linux、全部 OS／架构或实体安装验收。

Gmail 真实归档的同组合重新接纳和第二版本升级通过；跨组合在临时安装树中被拒绝，拒绝前后全树文件、摘要及模式一致。最终再次核对七份归档摘要与冻结的产品代码输入。正式签名、渠道发布、生产安装／部署、其他 OS／架构、G3 写入及 G5 多用户未验；G2 真实自然新邮件增量缺项保持。

复验：

```sh
python3 build/gmail_delivery.py --output .local/acceptance/gmail-g4-new
go test -tags=integration ./internal/room \
  -run '^(TestGmail|TestNativeAuthorization|TestServiceDelivery|TestSavedPlatform|TestSavedInputs)'
go test -race -tags=integration ./internal/room \
  -run '^(TestGmail|TestNativeAuthorization|TestSavedPlatformInputsOfflineAndMissingCodec$|TestSavedInputsMissingCodecPrecedesCleanup$)'
node --test scripts/package-*.test.mjs
go -C build test ./...
```
