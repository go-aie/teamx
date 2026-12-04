# Unreleased / 待发布

本文件是下一版说明草稿，尚未发布；确定版本时合入对应 `vX.Y.Z.md`。

## What's changed

- The default core package now provides platform-free collaboration with Node, DSH and team templates. Platform business code, dedicated resources, helpers and platform CLIs are excluded.
- Default standard and full packages retain GitLab, Lark and Scion. Gmail remains an explicit option; full retains its existing target restrictions.
- Existing recipes and historical packages keep their original meaning. Old core packages retain the original three-platform composition. New and old core are different compositions; use a compatible build for existing data. Cross-composition upgrades remain rejected, and core remains outside resident service installation.
- Product packages retain their established concise names. Custom compositions keep their complete identity suffix, and packaging refuses to overwrite existing archives.

## 更新内容

- 默认 core 改为无平台基础协作产品，保留 Node、DSH 和团队模板，排除平台业务、专属资源、helper 及平台 CLI。
- 默认 standard／full 保留 GitLab、飞书、Scion；Gmail 仍为显式可选，full 保留原目标限制。
- 旧配方与历史包的解释保持，旧 core 仍为原三平台组合。新旧 core 属于不同能力组合，旧数据须使用匹配构建；跨组合升级仍拒绝，core 不增加常驻安装范围。
- 产品默认包保留简洁包名，自定义组合保留完整摘要，已有归档禁止覆盖。
