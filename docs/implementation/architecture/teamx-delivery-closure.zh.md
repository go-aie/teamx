# 所选归档、安装与兼容联合出口（P5b.4）

日期：2026-12-02–03。本机联合验收已通过；最终收据为证据目录的 `summary.json` 和 `closure.json`。

Linux 服务采用前的关键差异补验见 [Linux 服务记录](teamx-delivery-linux.zh.md)。新增目标优先覆盖实际部署组合及必要排除场景，复用已有通用八组合证据，不逐 OS 无差别重复完整矩阵。

## 实施范围

沿用 P5a 的同一 Gordis Build 候选、P5b.1 的供应与交付合同、P5b.2／3 的平台前端和资源生成。生产改动集中在两个接点：

- 原 `scripts/package.mjs` 允许自定义 `selected/v1` 组合生成归档；自定义 legacy-full/v1 候选仍只允许接纳检查。默认包名保持，自定义归档、锁和报告名均追加完整稳定组合摘要，与原服务 release ID 一致。
- 离线 ZIP 使用相同组合命名，验证 manifest 身份并保留原归档字节。默认在线频道、core 常驻安装范围及跨组合升级拒绝不变。

没有新增安装器、供应／缓存服务或业务兼容层。账号、授权、Room／Member、输入消费、codec、动作回执／unknown 及关闭结清保持原 owner；复验既有保护，不增加数据格式迁移。

## 联合入口与证据

```sh
python3 build/delivery_matrix.py --output .local/acceptance/teamx-delivery-matrix --jobs 2
```

验收器冻结 tracked 工作树和明确后缀的新增源码文件，保留 HEAD、dirty 和显式本地映射；不复制 ignored 的缓存、凭据或运行数据。包源码清单与验收器摘要分别保存，后续说明文档不反写已冻结的包源码。独立 checkout 中的空提交只用于构造真实的同组合第二开发版本，不修改日常仓库 HEAD。

本次证据位于 `.local/acceptance/teamx-p5b4-delivery/`。八集合 standard 和全集／空集合 core 均经原打包器制作真实归档、完整 smoke；另制作空集合 standard 的第二开发版本。每格核对 manifest／组合、SDK 实际 Go／embed 输入、二进制专属资源与 Skill 字节、依赖／辅助程序和最终摘要，保留实际目标与档位。

standard 使用原服务发布、选择、配置初始化与 `service install` 入口，在独立路径和端口启动真实 launchd；仅将 OS 标签和 plist 路径映射到临时测试值。launchd 单独验证未配置模型的 setup_required；同一安装后的二进制再以独立离线 ACP 配置提供主界面资源，逐字节核对随包 SDK 输入，未选路径必须为 404。使用这些字节运行桌面／手机 Chromium，并读取平台 Skill／主题。所有测试任务在结束时停止，归档和报告保留，可恢复的安装程序与备份树随后清理。

八组合均验证安装启动与停止，备份恢复集中在默认和空平台代表路径，组合／数据保护由既有定向测试补齐。同组合真实第二版本经 `service upgrade --archive` 停服、备份、切换与启动，随后恢复初始备份并检查程序路径及认证令牌。跨组合真实归档经同一升级入口拒绝，服务保持就绪，current、Home 内容和业务证据不变，不创建拒绝操作的备份。core 只进行验包／init／启动和宿主依赖检查，真实 `service install` 拒绝其归档并保持 Home／注册未创建。

初次验收器误读未随包保存的 `dependencies.json`，当时归档本身已通过完整 smoke；修正为核对 SDK 实际编译输入后重验同一归档，初次失败日志保留。浏览器也捕获到夹具误将安装首用的登录／等待页面当作应用 HTML；修正为复用现有离线就绪配置，通过同一安装后的二进制重取并核对主界面及传递资源，未修改产品权限或首用行为。

## 兼容与回归

P2r.2 的三个平台保存正文、Seq、消费与回执、缺 codec／不兼容 codec、共享收件、未结 unknown 动作及升级恢复用例按原合同联合复验；缺能力拒绝前后比较保存树。安装／备份组合、新旧 manifest、漏包／额外程序、宿主程序探测、同组合版本更新、跨组合及自定义在线入口拒绝也由原测试覆盖。

打包回归 129 项、独立 build module 普通测试、服务／Bundle／保存输入定向回归及定向 race／vet 已通过。旧默认全集的真实 delivery/v1／legacy-full/v1 归档已由当前服务校验器解包核验通过，SHA-256 为 `e8a3f187ddb89a955c8fc9baa0f27cd68fbee6eaf82a53aaca3b9359b3c314b8`。日志为 `.local/p5b4-packaging-tests.log`、`p5b4-go-consumers.log`、`p5b4-race.log`、`p5b4-vet.log` 和 `p5b4-legacy-archive.log`。

## 完成边界

本轮限定原生 macOS ARM64／Go 1.27.1 的未签名开发归档与隔离安装。其他正式目标、签名／公证、正式发布和 Linux full 的原门槛分别保留；不把本机八组合通过扩大为完整正式发行矩阵通过。不进行日常部署、真实模型／平台业务或数据迁移。

## 最终结果

本次原生 macOS ARM64 上的实测归档如下；完整 SHA-256、manifest／SDK 关联和目标／档位保存在每格报告与 `summary.json`。

| 平台集合 | 档位 | Web embed | 归档 MiB | 归档 SHA-256 前 12 位 |
| --- | --- | ---: | ---: | --- |
| GitLab＋飞书＋Scion | standard | 129 | 365.0 | `7aba6a33448e` |
| GitLab＋飞书 | standard | 118 | 345.6 | `864e5f4e8722` |
| GitLab＋Scion | standard | 121 | 335.1 | `692c70b0f9f0` |
| 飞书＋Scion | standard | 119 | 341.6 | `7a6231300b0b` |
| GitLab | standard | 110 | 315.4 | `b21b3b221359` |
| 飞书 | standard | 108 | 321.9 | `2d6b0740ea62` |
| Scion | standard | 111 | 311.0 | `5a7bebecf35f` |
| 无平台 | standard | 100 | 291.2 | `3466e67c609f` |
| GitLab＋飞书＋Scion | core | 129 | 300.4 | `944628a95b60` |
| 无平台 | core | 100 | 291.2 | `ccb968c1e390` |
| 无平台（第二版本） | standard | 100 | 291.2 | `4b58e5c1d61d` |

11 份归档全部通过完整 smoke。八组 standard 实际安装／停止与跨组合拒绝、16 个桌面／手机 Chromium 页面及有效 Skill 均通过；默认组合和空平台验证真实备份恢复，空平台另经第二版本完成真实升级。两份 core 的安装拒绝及旧默认真实归档识别通过。`archive-input-audit.json` 补齐主程序与辅助程序的实际 Go 输入排除核对，全部通过。

所有八个临时 launchd 标签均已逐个确认停止。保留最终归档、原 SDK／manifest、源快照与验收器最终源码／摘要；本轮已完成的非空选择 prepared payload 仅保留缓存记录后清理，已有缓存及供 core／空平台复用的本轮缓存保持。初次夹具失败日志和修正后的收据分别保留。

P5b.4 及 P5b 在本机目标的联合出口闭合，其他正式目标仍按各自产物门槛验收；本次结果不升级为完整正式发行矩阵通过。
