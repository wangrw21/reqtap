#!/usr/bin/env bash
set -euo pipefail

# 进入脚本所在目录，确保在项目根目录执行构建
cd "$(dirname "$0")"

echo "==> 编译 Linux 版本 (reqtap) ..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o reqtap .

echo "==> 编译 Windows 版本 (ReqTap.exe) ..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o ReqTap.exe .

echo ""
echo "✅ 编译完成："
ls -lh reqtap ReqTap.exe
