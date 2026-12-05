#!/usr/bin/env bash
# Build unpacked classroom releases under dist/linux and dist/win.
set -euo pipefail

cd "$(dirname "$0")/.."

for release_dir in dist/linux dist/win; do
  if [[ -e "$release_dir" || -L "$release_dir" ]]; then
    echo "发布目录已存在：$release_dir。请将原目录移到别处后再打包。" >&2
    exit 1
  fi
done

npm --prefix frontend run build
./backend/build-linux.sh
./backend/build.sh

win_dir=dist/win
install -m 0644 assets/default.dadu "$win_dir/"
install -m 0644 docs/windows-webview2.md "$win_dir/WEBVIEW2.md"
install -m 0644 frontend/public/assets/brython/LICENSE.txt "$win_dir/Brython-LICENSE.txt"
install -m 0644 backend/internal/webui/dist/assets/brython/QuickJS-LICENSE.txt "$win_dir/"
install -m 0644 assets/student-list.py assets/dadu-client-config.json "$win_dir/"
printf '%s\r\n' '@echo off' 'jupyter server --ip=127.0.0.1 --port=7655' > "$win_dir/jupyter.bat"

for release_dir in dist/linux "$win_dir"; do
  install -m 0644 LICENSE backend/internal/webui/dist/assets/Frontend-LICENSES.md "$release_dir/"
done

(
  cd backend
  go mod download
  modules=$(go list -m -f '{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}' all)
  goroot=$(go env GOROOT)
  printf '=== Go 标准库 ===\n\n'
  cat "$goroot/LICENSE" "$goroot/PATENTS"
  shopt -s nullglob
  while IFS='|' read -r module version module_dir; do
    [[ -n "$module" ]] || continue
    licenses=("$module_dir"/LICENSE* "$module_dir"/COPYING*)
    if (( ${#licenses[@]} == 0 )); then
      echo "缺少 Go 模块的许可文本：$module $version" >&2
      exit 1
    fi
    printf '\n=== %s %s ===\n' "$module" "$version"
    for file in "${licenses[@]}" "$module_dir"/NOTICE* "$module_dir"/PATENTS*; do
      printf '\n--- %s ---\n\n' "${file##*/}"
      cat "$file"
    done
  done <<< "$modules"
  webview2_module=$(go list -m -f '{{.Dir}}' github.com/jchv/go-webview2)
  printf '\n=== Microsoft WebView2Loader SDK ===\n\n'
  cat "$webview2_module/webviewloader/sdk/LICENSE.txt"
) > "$win_dir/Go-LICENSES.txt"
install -m 0644 "$win_dir/Go-LICENSES.txt" dist/linux/

cat > "$win_dir/README.txt" <<'README'
dadu 课堂广播（Windows 7 32 位 / Win10 / Win11）
================================================

老师端：双击 DADU.exe，启动 HTTP/WebSocket 服务（默认端口 18280）。
  - 直接启动时打开内置示例。可通过“打开”加载同目录的 default.dadu。
  - 老师界面只允许本机访问 http://127.0.0.1:18280/teacher。
  - 在同目录的 student-list.py 中填写学生 IP 和姓名。
  - 先检查同目录 dadu-client-config.json 指定的本机 Jupyter（默认 http://127.0.0.1:7655）。
    可用 jupyter token 配置令牌。服务或 Python 内核不可用时检查 PATH 上的 Python 3。

学生端：把同目录 dadu-client-config.json 中的 server 改为老师机局域网地址，
例如 http://192.168.1.100:18280，然后双击 DADU-Student.exe。
  - 默认最大化启动，可通过标题栏最小化、最大化、还原和关闭窗口。
  - jupyter server 指定学生机上已运行的 Jupyter，默认 http://127.0.0.1:7655。
    服务需要令牌时，由老师在客户端配置中添加 jupyter token。无法连接时直接使用本机 Python 3。
  - 浏览器访问老师端 /student 时，点击运行会检查老师端同目录的 dadu-client-config.json
    指定的本机 Jupyter（例如 127.0.0.1:7655）。浏览器需要允许回环访问。连接失败时使用内置 Brython，
    无需外网或安装 Python。Brython 的 input() 会打开浏览器原生输入框。

Windows 桌面端需要兼容的 WebView2 运行时。下载入口和 webview2.zip 的制作方法见 WEBVIEW2.md。
README

echo "OK: classroom releases written to dist/linux/ and dist/win/"
