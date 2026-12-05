#!/usr/bin/env bash
# Cross-compile the teacher and student executables for Windows 7 32-bit
# (WebView2 shell; the portable 109 runtime also covers Win10/Win11).
# Linux x64 packaging (GTK3 + WebKit2GTK 4.1) lives in build-linux.sh.
# Go 1.21+ writes a PE subsystem version Windows 7 rejects, so the go1.20.14
# toolchain is pinned (downloaded automatically on first run).
set -euo pipefail

cd "$(dirname "$0")"

export GOOS=windows
export GOARCH=386
export CGO_ENABLED=0
export GOTOOLCHAIN=go1.20.14
export GOSUMDB=sum.golang.org

go version
go mod download

mkdir -p ../dist/win
go build -trimpath -buildvcs=false -ldflags="-s -w -H windowsgui" -o ../dist/win/DADU.exe ./cmd/teacher
go build -trimpath -buildvcs=false -ldflags="-s -w -H windowsgui" -o ../dist/win/DADU-Student.exe ./cmd/student

ls -lh ../dist/win/DADU.exe ../dist/win/DADU-Student.exe
echo "OK: Windows teacher and student executables written to ../dist/win/"
