# 本机运行老师端（Linux 无窗口模式）

在 Linux 上可以用 **`-headless`** 启动老师端 HTTP 服务，再在本机浏览器打开老师界面。
有 GTK3 和 WebKit2GTK 的环境也可直接打开原生窗口。学生可以使用浏览器或桌面客户端。

## 1. 启动老师服务

在项目根目录执行以下命令，需要 Node.js 24、npm、Go、GTK3 和 WebKit2GTK 4.1 开发库。

```bash
npm --prefix frontend ci
npm --prefix frontend run build
cd backend
go build -o ../dist/linux/DADU ./cmd/teacher
../dist/linux/DADU -headless -lesson ../assets/default.dadu
```

启动后日志会打印：

```text
teacher UI (this machine): http://127.0.0.1:18280/teacher
student UI (LAN):          http://<本机局域网IP>:18280/student
```

停止：`Ctrl+C`。

## 2. 老师打开界面

在**本机**浏览器打开：

```text
http://127.0.0.1:18280/teacher
```

必须用 `127.0.0.1`（老师界面只允许回环访问；用局域网 IP 打开会 403，这是安全设计）。

老师端在启动时先检查本机 Jupyter Server，并验证 Python 内核。地址和令牌读取可执行文件同目录的
`dadu-client-config.json` 中的 `jupyter server` 和 `jupyter token`，默认地址为
`http://127.0.0.1:7655`。Jupyter 不可用时检查 PATH 上的 Python 3，每次运行启动一个独立进程。
原生窗口和 `-headless` 模式下的本机老师页面使用同一套执行顺序。

## 3. 学生用浏览器访问

先查本机局域网 IP：

```bash
hostname -I
```

以下使用文档示例 IP。学生访问时，请将示例 IP 替换为老师机的实际局域网地址。

```text
http://192.0.2.100:18280/student
```

学生与老师须在同一局域网，且防火墙放行 TCP 18280。同一台机器测试也可以打开
`http://127.0.0.1:18280/student`。

浏览器版点击「运行」时检查老师端程序同目录的 `dadu-client-config.json` 指定的 `jupyter server`。该地址指向学生机自己的回环端口，例如 `http://127.0.0.1:7655`。连接和 Python 内核可用时，运行当前编辑器的整段代码。地址缺失、浏览器拒绝访问、连接失败或缺少内核时，
在代码发送前回退到随程序分发的 Brython。执行到 `input()` 时，当前学生页会打开浏览器原生输入框。
输入由浏览器本地处理。点击「停止」可中止循环。机房无需连接互联网。
老师在学生机上可用发布目录中的 `jupyter.sh`（Linux）或 `jupyter.bat`（Windows）启动 Jupyter。脚本只监听本机 `127.0.0.1:7655` 并保留 Jupyter 默认认证。需要完整 Jupyter 功能时，可在桌面端配置令牌。浏览器无法通过本机 Jupyter 认证时会回退到 Brython。

桌面学生端直接从程序加载界面，老师机提供课件、图片和课堂同步。在学生端可执行文件
旁的 `dadu-client-config.json` 中设置老师机地址和本机 Jupyter 地址。

```json
{
  "server": "http://192.0.2.100:18280",
  "jupyter server": "http://127.0.0.1:7655"
}
```

本机 Jupyter 启用了令牌认证时，老师可在桌面客户端配置中添加 `"jupyter token": "你的令牌"`。
客户端只检查配置指定的 Jupyter 服务，连接成功后为自己创建 Python 内核。地址缺失、连接失败或没有可用内核时，直接使用独立进程的本机 Python 3。Jupyter 内核支持交互输入、
图片输出和连续运行时共享变量。旧版 `dadu-student.json` 仍可读取。桌面练习保存在当前用户的配置目录，
并在课堂页面提供「导出练习」。旧客户端的练习位于老师机网址对应的 WebView 存储，
新版桌面端不会自动导入这些练习。

## 4. 可选参数

| 参数 | 说明 |
|---|---|
| `-port 18280` | 改监听端口 |
| `-lesson <路径>` | 启动时打开指定 `.dadu` |
| `-headless` | 不打开原生窗口，只跑 HTTP 服务 |

老师端从可执行文件同目录的 `student-list.py` 读取学生名单，刷新学生名单时会重新加载。
在文件中编辑 `STUDENTS` 字典，每项为 IP 到姓名的映射。旧版 `roster.json` 仍可读取，
也可以使用 `-roster` 指定名单路径。

## 4.1 浏览器里打开/保存本地文件

浏览器本身不能直接读写任意路径，但 dadu 的**文件 I/O 在 Go 服务端完成**，浏览器只调用
回环地址上的接口，所以老师用普通浏览器也能操作本地文件：

- **打开**：点“打开”弹出浏览器原生文件选择框，选中 `.dadu` 后文件字节上传到本机服务，
  服务端解析并载入（`POST /api/lesson/import`，仅回环）。
- **保存 / 另存为**：浏览器模式下点保存会下载一个 `.dadu` 文件，由浏览器弹出保存位置
  （`GET /api/lesson/export`，仅回环）。若当前课程已绑定服务器端路径，保存会直接写回该路径。
- 新建的课程没有服务器路径，第一次保存就是浏览器下载。

因此 Linux 无窗口模式下也能完整“新建 → 编辑 → 发布 → 保存为本地 `.dadu` → 再打开”。
Windows WebView2 外壳则使用原生打开/保存对话框和服务器端路径，行为与浏览器模式不同但
产物完全一致。

## 5. Windows 真机

在目标电脑上按 [Windows WebView2 下载与部署说明](windows-webview2.md) 安装系统运行时或准备 `webview2.zip`。双击 `dist/win/DADU.exe` 会打开老师窗口；学生仍用浏览器访问 `http://<老师机IP>:18280/student`，
或更新同目录的 `dadu-client-config.json` 后双击 `DADU-Student.exe`。

## 6. 用 go run 运行（开发模式）

从项目根目录进入 `backend` 运行。首次运行请先按第 1 节构建前端。

```bash
cd backend
go run ./cmd/teacher -headless -port 18280 \
  -lesson ../assets/default.dadu \
  -roster ../assets/student-list.py
```

说明：

- 没有图形环境时加 `-headless`，有图形环境时 Linux 原生窗口使用 GTK3 和 WebKit2GTK。
- `go run` 的可执行文件在临时目录，`student-list.py` 不会从 exe 同目录自动找到，
  因此用 `-roster` 显式指定（不指定则名单为空）。
- `go run` 嵌入的是 `backend/internal/webui/dist` 里已有的前端产物；改了
  `frontend/src` 后要先 `npm run build`。
- `go run` 使用本机当前 Go 工具链，适合 Win10/Win11 或 Linux 开发；**Win7 发布**
  必须用 `build.sh` 的 `GOTOOLCHAIN=go1.20.14`（Go 1.21+ 的 PE 10.0 会被 Win7 拒绝）。

## 7. 编译和发布目录

从项目根目录执行：

```bash
npm --prefix frontend ci
./backend/package.sh
```

- `dist/linux/` 包含 `DADU`、`DADU-Student`、示例课件和配置。
- `dist/win/` 包含 `DADU.exe`、`DADU-Student.exe`、示例课件和配置。Windows 目标机需要单独准备兼容的 WebView2 运行时。

打包前请将源码目录下既有的 `dist/linux/` 和 `dist/win/` 移到别处。分发前核对包内配置、课件和许可证。
