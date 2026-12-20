---
id: verify
title: 联调并补端到端测试
depends_on: [api, ui]
---

在测试环境用同一组筛选条件对比列表和下载内容。

## 设计说明

![导出流程](../assets/export-flow.png)

## 验收标准

- 空结果可下载，列名完整。
- 请求失败后可重试，不重复下载。
