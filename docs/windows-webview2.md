# Windows WebView2 下载与部署

DADU Windows 教师端和学生端目前均为 x86（32 位）程序。DADU 优先使用已安装的系统运行时，也支持和两个 `.exe` 放在一起的 `webview2` 目录或 `webview2.zip`。

## 下载运行时

- **Windows 10 或 11**：系统若缺少运行时，在微软下载页选择 Evergreen 安装程序。离线电脑可选与系统架构匹配的 **Evergreen Standalone Installer**，安装后直接启动 DADU。若需制作便携包，在同一下载页选择 **Fixed Version → x86**，再按下文处理 CAB。[微软官方下载页](https://developer.microsoft.com/en-us/microsoft-edge/webview2/#download-section)
- **Windows 7 或 8.1**：109 是微软支持这两版系统的最后一个 WebView2 主版本。可从第三方历史存档获取 `109.0.1518.78` 的 x86 固定版 CAB。使用前请在 Windows 上检查下载文件的 Authenticode 签名，确认状态有效且签名者为 Microsoft。[109.0.1518.78 x86 CAB 下载](https://github.com/westinyang/WebView2RuntimeArchive/releases/download/109.0.1518.78/Microsoft.WebView2.FixedVersionRuntime.109.0.1518.78.x86.cab) · [微软支持公告](https://blogs.windows.com/msedgedev/2022/12/09/microsoft-edge-and-webview2-ending-support-for-windows-7-and-windows-8-8-1/)

## 制作和使用 webview2.zip

1. 在 Windows 命令提示符进入 CAB 所在目录，创建临时目录并解包。把示例文件名换成实际下载的 CAB 文件名。

   ```bat
   mkdir webview2-extract
   expand "Microsoft.WebView2.FixedVersionRuntime.109.0.1518.78.x86.cab" -F:* webview2-extract
   ```

2. 找到解包后包含 `msedgewebview2.exe` 的目录。在资源管理器中压缩该目录的**全部内容**，将压缩包命名为 `webview2.zip`。打开 ZIP 时应能在顶层直接看到 `msedgewebview2.exe` 和其他运行时文件。
3. 将 `webview2.zip` 放在 `DADU.exe` 和 `DADU-Student.exe` 同一目录。也可以把包含 `msedgewebview2.exe` 的整个目录命名为 `webview2` 并放在同一位置，直接使用解包后的文件。
4. 启动 DADU。如果程序采用 ZIP，首次启动会把运行时解压到当前用户的本地缓存，请预留磁盘空间。更换 ZIP 时，先退出教师端和学生端，再将 `%LOCALAPPDATA%\Dadu\WebView2\109.0.1518.78` 缓存目录移到别处后重试。较新的固定版在部分 Windows 10 部署环境中还需要微软文档列出的目录权限设置。[微软固定版部署文档](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution#the-fixed-version-runtime-distribution-mode)

课堂也可以用浏览器试用。教师端执行 `DADU.exe -headless`，在教师机访问 `http://127.0.0.1:18280/teacher`，学生用浏览器访问教师机的 `/student` 页面。
