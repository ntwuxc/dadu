# dadu 课程文件格式（.dadu）

状态：规格冻结（阶段 0）· 版本 v1

## 1. 概述

`.dadu` 是一个**单文件课程容器**，本质是带特定内部结构的 ZIP 包。一个课程 = 一个
`.dadu` 文件，包含元数据、草稿文档、已发布文档和二进制资源。老师端负责读写，学生端
只消费老师端发布后的内容。

## 2. ZIP 内部结构

```text
lesson.dadu
├── manifest.json       # 必需：容器元数据
├── document.json       # 必需：草稿（编辑态）文档
├── published.json      # 可选：已发布文档；未发布时不存在
└── assets/
    └── <asset-id>      # 二进制资源（图片等）；文件名不含扩展名，MIME 记在块里
```

限制与防护：

- 根目录只允许上述四个条目；`assets/` 下只允许一层普通文件。
- 所有路径必须使用 `/` 分隔符；拒绝 `\`、`..`、绝对路径和任何形式的路径穿越。
- 单文件解压后总量上限 200 MiB，文件数上限 4096，单文件压缩比超过 1000:1 时拒绝
  （防 ZIP 炸弹）。
- 同一资源 ID 在 `assets/` 下唯一。

## 3. manifest.json

`id` 是可选的课件标识。新建课件时生成，保存在 `manifest.json` 中，作为同一浏览器内区分学生练习的依据。旧课件打开时会补上标识，下次保存后写入文件。

```json
{
  "schemaVersion": 1,
  "app": "dadu",
  "title": "课程标题",
  "createdAt": "2026-11-18T18:10:00+08:00",
  "updatedAt": "2026-11-18T18:10:00+08:00"
}
```

| 字段 | 类型 | 说明 |
|---|---|---|
| schemaVersion | int | 容器结构版本，当前为 1；大于当前支持值时报“版本过新” |
| app | string | 固定 `dadu` |
| title | string | 课程标题 |
| createdAt / updatedAt | string | RFC3339 时间 |

## 4. document.json / published.json（内容文档）

两者结构完全相同；`document.json` 是草稿，`published.json` 是发布快照。

```json
{
  "formatVersion": 1,
  "title": "课程标题",
  "sections": [
    {
      "id": "sec_8f3a",
      "title": "第一章 循环",
      "blocks": [
        {
          "id": "blk_1c2d",
          "kind": "text",
          "html": "<p>大家好</p>"
        },
        {
          "id": "blk_9e07",
          "kind": "code",
          "language": "python",
          "code": "for i in range(3):\n    print(i)\n",
          "caption": "示例"
        },
        {
          "id": "blk_5a12",
          "kind": "image",
          "assetId": "a3f1",
          "mime": "image/png",
          "alt": "示意图",
          "caption": "图 1"
        },
        {
          "id": "blk_77d0",
          "kind": "table",
          "rows": [
            ["姓名", "分数"],
            ["张三", "95"]
          ]
        }
      ]
    }
  ]
}
```

### 4.1 段落（Section）

| 字段 | 类型 | 说明 |
|---|---|---|
| id | string | 稳定 ID，`sec_` 前缀 |
| title | string | 段落标题，可空 |
| blocks | Block[] | 有序块列表 |

### 4.2 内容块（Block）

所有块共有 `id`（稳定，`blk_` 前缀，课程内唯一）与 `kind`。`kind` 未知时：
**原样保留**，渲染为“未知块类型”降级提示，不删除、不整体失败。

| kind | 专有字段 |
|---|---|
| text | `html`：富文本 HTML，渲染前经白名单净化 |
| image | `assetId`、`mime`、`alt`、`caption` |
| table | `rows`：二维字符串单元格（每个单元格也是净化后的内联 HTML） |
| code | `language`、`code`、`caption` |

### 4.3 ID 规则

- 段落与块 ID 由创建方生成，使用随机 4 字节十六进制后缀，保证课程内唯一。
- 资源 ID 由 `assets/` 文件名决定，使用 4 字节十六进制；导入时冲突则重新生成。
- 变更块顺序、中间插入新块**不改变已有 ID**（ID 是数据键，顺序由数组下标决定）。

## 5. 发布版本

- `revision` 是单调递增的发布版本号，持久化在 `published.json` 的 `revision` 字段，
  跨老师端重启保持单调，并随发布事件广播（见 protocol.md）。
- 发布 = 将当前草稿 `document.json` 原子写入 `published.json`，随后 `revision += 1`
  并广播。先落盘、后广播。

## 6. 默认模板

首次启动无课程时，老师端打开内置默认模板（含示例文本块、代码块、表格块、图片占位说明），
保存为 `.dadu`。默认模板在 `assets/default.dadu`。
