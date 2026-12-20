# Unreleased / 待发布

本文件是下一版说明草稿，尚未发布；确定版本时合入对应 `vX.Y.Z.md`。

## What's changed

- Conversations support versioned Markdown task sets with dependencies and images. A confirmed set can drive code collaboration in a connected Scion repository without creating Issues. Existing task links and startup cards retain their original scope.
- The default core package now provides platform-free collaboration with Node, DSH and team templates. Platform business code, dedicated resources, helpers and platform CLIs are excluded.
- The ordinary development executable and default full package include GitLab, Gmail, Lark and Scion. Standard retains its original three platforms, with Gmail available through an explicit recipe. Gmail supports personal deployments; full retains its existing target restrictions.
- Default full now uses `selected/v1` resources and has a different composition from historical full packages. Use an explicit compatible recipe for existing installations; cross-composition upgrades remain rejected.
- Existing recipes and historical packages keep their original meaning. Old core packages retain the original three-platform composition. New and old core are different compositions; use a compatible build for existing data. Cross-composition upgrades remain rejected, and core remains outside resident service installation.
- Product packages retain their established concise names. Custom compositions keep their complete identity suffix, and packaging refuses to overwrite existing archives.

## 更新内容

- 会话支持带依赖和图片的 Markdown 任务集，可按版本导入、导出。确认任务集和已连接的 Scion 仓库后即可开展代码协作，无需创建 Issue。原有任务链接和启动卡沿用原范围。
- 默认 core 改为无平台基础协作产品，保留 Node、DSH 和团队模板，排除平台业务、专属资源、helper 及平台 CLI。
- 普通开发入口和默认 full 包包含 GitLab、Gmail、飞书、Scion；standard 保留原三平台，可通过显式配方选择 Gmail。Gmail 当前仅支持个人部署，full 保留原目标限制。
- 默认 full 使用 `selected/v1` 资源，与历史 full 属于不同组合；已有安装应使用显式兼容配方，跨组合升级仍拒绝。
- 旧配方与历史包的解释保持，旧 core 仍为原三平台组合。新旧 core 属于不同能力组合，旧数据须使用匹配构建；跨组合升级仍拒绝，core 不增加常驻安装范围。
- 产品默认包保留简洁包名，自定义组合保留完整摘要，已有归档禁止覆盖。
