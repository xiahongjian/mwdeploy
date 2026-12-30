#!/usr/bin/env bash
# MWDeploy 卸载脚本（默认保留配置、数据库与插件，仅停止并移除程序与 systemd 单元）
# 用法：sudo ./uninstall.sh [--purge]；--purge 同时删除 /etc/mwdeploy 与 /var/lib/mwdeploy
set -euo pipefail

PREFIX="${MWDEPLOY_PREFIX:-/opt/mwdeploy}"
UNIT_NAME="mwdeploy.service"
UNIT_DST="/etc/systemd/system/$UNIT_NAME"
PURGE=0

while [[ $# -gt 0 ]]; do
    case "$1" in
        --purge) PURGE=1; shift ;;
        *) echo "未知参数: $1" >&2; exit 1 ;;
    esac
done

if [[ $EUID -ne 0 ]]; then
    echo "请以 root 运行: sudo $0" >&2
    exit 1
fi

echo "==> 停止并移除服务"
if command -v systemctl >/dev/null 2>&1; then
    systemctl disable --now mwdeploy >/dev/null 2>&1 || true
fi
rm -f "$UNIT_DST"
if command -v systemctl >/dev/null 2>&1; then
    systemctl daemon-reload
fi

echo "==> 移除程序与软链"
rm -rf "$PREFIX"
rm -f /usr/local/bin/mwdeploy

if [[ "$PURGE" -eq 1 ]]; then
    echo "==> 清理配置与数据"
    rm -rf /etc/mwdeploy /var/lib/mwdeploy
fi

echo "==> 卸载完成"
