# P5a.2 公开入口与代码构建矩阵

2026-12-02，基于 `47e1104` 加既有工作树及 P5a.1b 构建模块实施。未提交其他工作树内容，未修改根运行依赖、打包器或日常数据。

独立 `build/` module 延续固定 Gordis Build SDK；`tools` 配方选择外部公开工厂，规范化包／模块／固定版本／名称及显式开发来源。SDK 统一解析、生成、编译、候选检查和交付，外部工具不另建构建引擎。生成器比较实际扩展集合，不依赖不同排序方式产生的声明顺序；保留原 `boot.ExitError`、链接元数据及构建证据合同。

省略 `-source` 可使用固定已发布 TeamX module。源码记录保留 checksum 和完整 Origin commit；缺少证据拒绝，不回退本地目录。开发源码与已发布模块分别记录，来源复核保持。release 外部工具禁止本地映射。

## 当前源码矩阵

执行 `python3 build/matrix.py --output .local/acceptance/teamx-build-matrix-p5a2-final`，macOS ARM64、Go 1.27.1。输出 `summary.json` 及每格 `.build/`、SDK 原记录／生成源码／依赖图、CLI 和隔离运行材料。

| 集合 | 实际构建／依赖排除 | 静态装配／帮助／指引 | 隔离启动／Room／工具 |
| --- | --- | --- | --- |
| 全集 | 通过 | 通过 | 通过 |
| 空集合 | 通过 | 通过 | 通过 |
| GitLab | 通过 | 通过 | 通过 |
| 飞书 | 通过 | 通过 | 通过 |
| Scion | 通过 | 通过 | 通过 |
| GitLab＋飞书 | 通过 | 通过 | 通过 |
| GitLab＋Scion | 通过 | 通过 | 通过 |
| 飞书＋Scion | 通过 | 通过 | 通过 |
| 飞书＋外部 local-example | 通过 | 通过，含发现／完整 Skill／主题 | 通过 |

依赖规则直接复用原平台矩阵，并传入真实生成 module 作为依赖链起点；仅审计生产 ImportPath。所有候选无 Gordis Build 运行依赖，未选平台原生实现排除。SDK 原输入／生成文件与 binary／recipe／record 关联摘要核对通过。静态检查及帮助不获取私人资源；服务使用隔离 HOME、假凭据与平台 CLI tripwire，未发生平台 CLI 执行，关闭均正常结清。指引通过离线 ACP 夹具中的真实成员 CLI 读取，未伪造管理员身份来读取成员接口。

首次矩阵八组合通过、外部格暴露声明顺序比较问题，修正后复验。随后新增指引验收曾直接调用成员接口而收到 403；改为离线成员进程后，夹具模型广告与配置不一致导致暂停，修正为同一 fixture 模型。期间源码变化触发 SDK 来源复核拒绝，保留失败日志；最终冻结源码运行九格全部通过。以上均是构建／验收夹具问题，不修改产品权限或模型校验。

## 无本地映射的固定版本

`python3 build/published.py --version v0.0.5 --output .local/acceptance/teamx-build-published-p5a2-final` 提供可复现验收，`result.json` 已通过。使用独立空模块缓存，以 direct 获取已发布 `v0.0.5` 的版本及 Origin，再用同一适配器构建默认完整候选；无 TeamX 或其他 dependency replacement，`localDevelopment=false`。来源 commit 为 `64c72893b1fbcca884cacc42f0eb2b65feacbe9a`，链接版本／静态扩展检查／帮助及原输入、模块图、摘要核对通过。

当前 HEAD 远端查询返回 unknown revision，因此上述固定解析不声称是当前 HEAD 的发布。旧 `v0.0.5` 尚无当前 HTTP `platform_guidance` 字段，曾用新 smoke 核验时暴露差异；无映射样本限定为解析、实际编译和静态装配，当前运行／指引行为由前述九格证明，不为旧版本添加产品兼容分支。

## 验证与边界

构建 module 的普通／race 测试、vet、模块校验通过。新增合同测试覆盖外部包身份、版本不改变组合身份、冲突拒绝、声明集合比较和无映射 SDK 请求。Python 入口语法检查通过。收尾曾在根目录误触发全仓 race，立即中断；该中断不计作验证，随后独立 build module 的 race／vet／模块校验正常通过。

本阶段不接原打包流水线，不证明资源字节裁剪、签名、归档、安装或跨组合升级；这些分别保留给 P5a.3／P5b。没有真实模型、平台账号或远端业务写入，也未部署。默认与裁剪组合的业务准入仍由原 owner 决定。
