#!/usr/bin/env bash
# 交叉编译 frp-monitor 到 linux/amd64 与 windows/amd64（纯 Go，无需 CGO）。
set -euo pipefail
mkdir -p dist
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -o dist/frp-monitor     ./cmd/frp-monitor
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o dist/frp-monitor.exe ./cmd/frp-monitor
echo "built: dist/frp-monitor (linux/amd64), dist/frp-monitor.exe (windows/amd64)"
