$ErrorActionPreference = "Stop"
Set-Location (Split-Path -Parent $MyInvocation.MyCommand.Path)

$env:GOOS = "windows"
$env:GOARCH = "386"
$env:CGO_ENABLED = "0"
$env:GOTOOLCHAIN = "go1.20.14"

go version
go mod download

New-Item -ItemType Directory -Force -Path ..\dist\win | Out-Null
go build -trimpath -buildvcs=false -ldflags="-s -w -H windowsgui" -o ..\dist\win\DADU.exe .\cmd\teacher
go build -trimpath -buildvcs=false -ldflags="-s -w -H windowsgui" -o ..\dist\win\DADU-Student.exe .\cmd\student

Get-Item ..\dist\win\DADU.exe, ..\dist\win\DADU-Student.exe | Select-Object Name, Length, LastWriteTime
