#!/usr/bin/env bash
# Build the teacher and student executables for Linux x64 with the native
# GTK3 + WebKit2GTK 4.1 shell (cgo, distro-provided system libraries).
# Windows packaging stays in build.sh (WebView2, Win7 32-bit / Win10 / Win11).
#
# Build prerequisites (already present on the desktop dev machine):
#   sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev
# Target-machine runtime prerequisites:
#   sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0
set -euo pipefail

cd "$(dirname "$0")"

export GOOS=linux
export GOARCH=amd64
export CGO_ENABLED=1
export GOTOOLCHAIN=local

go version
if ! pkg-config --exists gtk+-3.0 webkit2gtk-4.1; then
  echo "!! 缺少开发库：sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev" >&2
  exit 1
fi

mkdir -p ../dist/linux
go build -trimpath -buildvcs=false -ldflags="-s -w" -o ../dist/linux/DADU ./cmd/teacher
go build -trimpath -buildvcs=false -ldflags="-s -w" -o ../dist/linux/DADU-Student ./cmd/student
install -m 0644 ../assets/default.dadu ../dist/linux/

if [[ ! -e ../dist/linux/student-list.py && ! -e ../dist/linux/roster.json ]]; then
  install -m 0644 ../assets/student-list.py ../dist/linux/
fi
if [[ ! -e ../dist/linux/dadu-client-config.json && ! -e ../dist/linux/dadu-student.json ]]; then
  install -m 0644 ../assets/dadu-client-config.json ../dist/linux/
fi

cat > ../dist/linux/README.txt <<'EOF'
dadu 课堂广播（Linux x64）
==========================

老师端：./DADU
  - 本机起 HTTP/WebSocket 服务（默认 0.0.0.0:18280），并打开
    GTK3 + WebKit2GTK 4.1 原生窗口（全屏）。
  - 直接启动打开内置示例。要载入随包课件：./DADU -lesson default.dadu
  - 可选参数：-port 18280 -roster student-list.py
  - 无图形环境或想用浏览器：./DADU -headless，然后本机浏览器打开
    http://127.0.0.1:18280/teacher
  - 先检查同目录 dadu-client-config.json 指定的本机 Jupyter（默认 http://127.0.0.1:7655）。
    可用 jupyter token 配置令牌。服务或 Python 内核不可用时检查 PATH 上的 Python 3。

学生端：./DADU-Student -server http://<老师机局域网IP>:18280
  - 默认最大化启动，可通过标题栏最小化、最大化、还原和关闭窗口。
  - 双击启动前请先编辑同目录的 dadu-client-config.json，将 server 改为老师机地址。
  - jupyter server 指定学生机上已运行的 Jupyter，默认 http://127.0.0.1:7655。
    服务需要令牌时，由老师在客户端配置中添加 jupyter token。无法连接时直接使用 PATH 上的 Python 3。
  - 浏览器访问老师端 /student 时，点击运行会检查老师端同目录的 dadu-client-config.json
    指定的本机 Jupyter（例如 127.0.0.1:7655）。浏览器需要允许回环访问。连接失败时使用内置 Brython，
    无需外网或安装 Python。Brython 的 input() 会打开浏览器原生输入框。

首次运行前安装系统库（Ubuntu 24.04 等）：
  sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0
需要图形环境（X11/Wayland）。WebKit2GTK 由发行版提供，不随包捆绑。

名单：在老师端可执行文件旁编辑 student-list.py（IP→姓名），可热重载。
老师写接口仅允许本机回环访问；学生端只读。
EOF

install -m 0644 ../frontend/public/assets/brython/LICENSE.txt ../dist/linux/Brython-LICENSE.txt
install -m 0644 internal/webui/dist/assets/brython/QuickJS-LICENSE.txt ../dist/linux/
cat > ../dist/linux/jupyter.sh <<'EOF'
#!/bin/sh
exec jupyter server --ip=127.0.0.1 --port=7655
EOF
chmod +x ../dist/linux/jupyter.sh

ls -lh ../dist/linux/
echo "OK: Linux teacher and student executables written to ../dist/linux/"
