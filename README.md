# DADU 课堂广播

DADU 是面向学校机房和信息科技课堂的开源局域网教学工具。老师可以在教师机上编辑并发布 `.dadu` 课件，学生在同一局域网用浏览器或桌面客户端加入课堂，跟着讲解编写和运行 Python。提前准备好发布包和运行依赖后，也可以在无外网的机房使用。

## 主要功能

- **备课与发布**：按教学段落组织文本、代码、表格和图片。教师可保存备课草稿，并在准备好后发布给学生。
- **课堂同步**：在授课模式下，向学生同步当前教学段落和教师在演示代码框中的修改。
- **学生练习**：学生可以修改并运行代码、查看输出和报错、导出自己的练习。
- **执行环境**：学生浏览器可用内置 Brython 运行基础 Python，也可在配置可用时连接学生机上的 Jupyter。教师端和学生桌面端优先使用各自设备上的 Jupyter，服务或 Python 内核不可用时使用本机 Python 3。

## 快速开始

1. **启动教师端。** 在对应平台的发布目录中，Windows 双击 `DADU.exe`，Linux 运行 `./DADU`。在 Linux 上也可运行 `./DADU -headless`，然后在教师机浏览器打开 `http://127.0.0.1:18280/teacher`。Windows 桌面端需要兼容的 WebView2，Linux 发布包需要 GTK3 和 WebKit2GTK 4.1。
2. **发布课件。** 打开包内的 `default.dadu` 或上方下载的教学示例，然后点击「发布」。
3. **让学生接入。** 学生在同一局域网内用浏览器打开 `http://192.0.2.100:18280/student`，把示例 IP 换成教师机的局域网 IP。若防火墙拦截连接，请在教师机上为机房网段放行 TCP `18280`。使用学生桌面端时，在可执行文件同目录的 `dadu-client-config.json` 中将 `server` 设为 `http://192.0.2.100:18280`，再运行 `DADU-Student.exe` 或 `./DADU-Student`。
4. **试讲一段。** 教师点击「授课」并切换教学段落，检查学生页面是否跟随。让学生在 Python 代码块中运行 `print("课堂测试")`，确认能看到输出。

如果只有一台电脑，可以先启动教师端，再在同一台电脑的浏览器打开 `http://127.0.0.1:18280/student` 试收课件。

## 从源码运行

下面以 Linux 为例。准备 Node.js 24、npm、Go（`go.mod` 声明为 1.20）、C 编译器、`pkg-config`，以及 GTK3 和 WebKit2GTK 4.1 的开发库。Linux 构建在无窗口模式下也需要这两套库。

在项目根目录执行：

```bash
npm --prefix frontend ci
npm --prefix frontend run build
cd backend
go run ./cmd/teacher -headless -port 18280 \
  -lesson ../assets/default.dadu \
  -roster ../assets/student-list.py
```

前端构建产物会嵌入 Go 程序。服务启动后，在本机打开 `http://127.0.0.1:18280/teacher` 和 `http://127.0.0.1:18280/student`，即可在同一台机器验证师生流程。在终端按 `Ctrl+C` 停止服务。

如需生成 Linux 和 Windows 发布目录，可在项目根目录运行 `./backend/package.sh`，产物位于 `dist/linux/` 和 `dist/win/`。重新打包前，将旧发布目录移到别处。发布包包含项目与第三方许可文件，Windows 运行时由使用者按微软官方文档安装。Windows 打包脚本使用 Go 1.20.14 构建 32 位程序。桌面依赖和机房配置见部署手册。

## 文档与反馈

- [机房部署与教学使用手册](docs/user-manual.md)
- [Windows WebView2 下载与 webview2.zip 使用](docs/windows-webview2.md)
- [本机运行与构建](docs/run-local.md)
- [课件文件格式](docs/format.md)
- [课堂通信协议](docs/protocol.md)

提交问题时，请附上操作系统、浏览器或桌面端版本、复现步骤和经脱敏的日志。涉及课件时，可以附上最小可复现的 `.dadu` 示例。公开提交前，请移除真实学生名单、机房 IP 和访问令牌。

## 下载 v0.1.0

[Windows 下载（32 位 ZIP）](https://github.com/ntwuxc/dadu/releases/download/v0.1.0/dadu-windows-386.zip) · [Linux 下载（x86-64 tar.gz）](https://github.com/ntwuxc/dadu/releases/download/v0.1.0/dadu-linux-amd64.tar.gz) · [版本说明](https://github.com/ntwuxc/dadu/releases/tag/v0.1.0)

## 课堂演示

老师打开《Python · for 循环》，切到「for 每次取出一个值」并发布课件。学生在浏览器里收到课件，点击「运行」，看到数字 1、2、3 和「循环结束」。

![DADU v0.1.0 的 for 循环课堂演示，展示老师发布、学生接收并运行代码的过程](docs/images/classroom-demo-v0.1.0.gif)

<details>
<summary>查看教师端和学生端静态截图</summary>

**教师端**　打开示例课件并发布，进入授课模式后可向学生同步当前教学段落。

![DADU 教师端的 for 循环课件和演示代码](docs/images/teacher-v0.1.0.png)

**学生端**　在浏览器里接收同一份课件，并运行 Python 示例查看输出。

![DADU 学生端的 for 循环代码与运行输出](docs/images/student-v0.1.0.png)

</details>

## 下载教学示例

下载 `.dadu` 文件后，在教师端点击「打开」，选择课件，然后点击「发布」。

- [Python · if 分支语句](https://raw.githubusercontent.com/ntwuxc/dadu/main/assets/examples/01-Python-if.dadu)
- [Python · for 循环](https://raw.githubusercontent.com/ntwuxc/dadu/main/assets/examples/02-Python-for.dadu)
- [Python · 函数和模块](https://raw.githubusercontent.com/ntwuxc/dadu/main/assets/examples/03-Python-functions.dadu)

## 免责声明

- 本项目按现状提供，供教学、学习与交流使用。在适用法律允许的范围内，项目作者和贡献者不对软件的可用性、兼容性、安全性或特定用途适用性作任何明示或默示保证，也不承担因使用或无法使用本项目所产生的损失责任。
- 本项目面向受信任的局域网。部署者应限制课堂服务的访问范围，避免将课堂服务或本机 Jupyter 暴露到公网。通过本机 Python 或 Jupyter 执行的代码以相应进程的系统权限运行，请仅执行可信代码，并在正式上课前用实际设备验证环境。
- 部署者和使用者应妥善保管课件和学生练习，按适用法律及学校规定处理学生姓名、IP 地址和练习内容，并确认所使用或分发的课件、图片及其他素材具有相应授权。

## 许可证

DADU 项目代码采用 [MIT 许可证](LICENSE)。随附的第三方组件和资源适用各自的许可证。
