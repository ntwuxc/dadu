# dadu 通信协议（HTTP + WebSocket）

状态：规格冻结（阶段 0）· 版本 v1

## 1. 端口与地址

- 老师端监听 `0.0.0.0:18280`（可用 `-port` 覆盖）。
- 老师窗口访问 `http://127.0.0.1:18280/teacher`。
- 学生外壳访问 `http://<老师机IP>:18280/student`。

## 2. 安全边界

- **教师接口（写操作）只允许回环地址**（`127.0.0.1` / `::1`）访问。服务端校验，不依赖
  前端隐藏按钮。
- `/teacher` 路由同样只允许回环；`/student`、`/api/publish`（读）、`/ws`、`/api/assets/*`
  允许局域网访问。
- 学生外壳不注册任何 JavaScript binding，不提供本地文件能力。
- 教学内容渲染前经白名单 HTML 净化，杜绝脚本与事件属性执行。

## 3. HTTP 接口

| 方法 | 路径 | 访问范围 | 说明 |
|---|---|---|---|
| GET | `/healthz` | 局域网 | `200` + `{"ok":true,"revision":N}` |
| GET | `/teacher` | 回环 | 老师界面 |
| GET | `/student` | 局域网 | 学生界面 |
| GET | `/api/document` | 回环 | 读取草稿 `document.json` |
| PUT | `/api/document` | 回环 | 保存草稿（不发布） |
| POST | `/api/lesson/new` | 回环 | 新建空课程 |
| POST | `/api/lesson/open` | 回环 | 打开 `.dadu`（文件对话框） |
| POST | `/api/lesson/save` | 回环 | 保存到当前文件 |
| POST | `/api/lesson/save-as` | 回环 | 另存为 |
| GET | `/api/publish` | 局域网 | 读取当前课堂快照、版本、段落与演示代码 |
| POST | `/api/publish` | 回环 | 发布草稿。请求可附带 `document`、`lessonId` 和 `sectionId` |
| GET | `/api/state` | 局域网 | 当前备课文件和课堂版本。两者来自同一课件时含已发布文档 |
| POST | `/api/section` | 回环 | 设置老师当前段落并广播给学生 |
| POST | `/api/live/code` | 回环 | 老师教学演示的代码增量变更 |
| GET | `/api/roster` | 回环 | 读取在线名单、上报时间、运行环境状态和已确认收到的课件版本 |
| GET | `/api/assets/{assetId}` | 局域网 | 按 ID 返回资源字节（带 MIME） |

约定：教师写接口返回 JSON `{"ok":true, ...}` 或 `{"ok":false,"error":"..."}`。
未授权返回 `403`；文件损坏/版本不兼容返回 `422` 并带 `error` 与 `code`。

## 4. WebSocket（`/ws`）

学生连接后收到 `hello`，然后通过 `GET /api/publish` 读取快照。重新连接、收到发布通知、事件序号出现间隔或单个代码块版本不连续时，学生端重新读取快照。等待重连或同步期间继续显示上一版课件。

课堂事件含服务进程标识 `classroomId`、课堂版本 `revision` 和顺序号 `sequence`。

- `hello` 包含当前发布状态、版本和段落位置。
- `publish` 通知学生读取新版本。已有文件路径时，服务端保存成功后才切换课堂版本并广播。打开、新建或导入备课文件时保留当前广播及其图片。
- `section` 包含 `sectionId` 和发布课件里的 `index`。老师选中已发布的段落时，学生按 ID 跟随。草稿里的独有段落和顺序变化会在下次发布时生效。
- `code` 包含 `blockId`、块版本 `version` 和 `changes`。学生端根据老师代码的偏移，将增量合并到学生正在编辑的代码。

学生应用发布快照后，经同一条 WebSocket 发送确认，供老师在学生机列表查看。

```json
{"type":"received","classroomId":"<服务进程标识>","revision":4}
```

### 4.1 代码演示

老师在授课模式下对已发布代码块提交变更，例如：

```json
{
  "blockId":"blk_1234",
  "revision":4,
  "baseVersion":6,
  "changes":[{"from":6,"to":7,"insert":"42"}]
}
```

`from` 和 `to` 使用 UTF-16 code unit 偏移。成功返回 `version`。课堂版本或代码块版本不一致时返回 `409`，老师端重新读取当前演示状态。发布新版本时清空演示层。晚加入的学生可以通过快照获取当前演示全文和每个块的版本。

## 5. 学生端本地代码编辑

每个代码块使用一个可编辑的代码区。老师的直播增量合并到当前代码，学生可直接编辑和运行。同一段代码被双方替换时优先保留学生输入。学生编辑只保存在本机，按课件和代码块保存，刷新或重新发布同一课件后可继续使用，也可导出为文本。

## 6. 编辑器技术选型（冻结）

- 文本块：Tiptap 富文本（标题、粗体、列表、链接）。
- 代码块：CodeMirror 6（Python/Markdown/C++ 高亮、行号、缩进、One Dark 主题）。
