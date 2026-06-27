# 交叉编译 frp-monitor 到 linux/amd64 与 windows/amd64（纯 Go，无需 CGO）。
$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force dist | Out-Null
$env:CGO_ENABLED = "0"

$env:GOOS = "linux";   $env:GOARCH = "amd64"; go build -o dist/frp-monitor     ./cmd/frp-monitor
$env:GOOS = "windows"; $env:GOARCH = "amd64"; go build -o dist/frp-monitor.exe ./cmd/frp-monitor

Remove-Item Env:\GOOS, Env:\GOARCH -ErrorAction SilentlyContinue
Write-Host "built: dist/frp-monitor (linux/amd64), dist/frp-monitor.exe (windows/amd64)"
