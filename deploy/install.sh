#!/usr/bin/env bash
# MWDeploy Linux 一键安装/升级脚本（离线包 / 发布包通用）
# 用法：sudo ./install.sh [--prefix /opt/mwdeploy] [--skip-service]
# 说明：从脚本所在目录（解压后的发布包根目录）安装二进制、插件、配置与 systemd 单元。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 脚本位于发布包的 deploy/ 子目录，包根目录为其上一级；也兼容脚本直接放在包根目录
if [[ -f "$SCRIPT_DIR/../mwdeploy" ]]; then
    ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
else
    ROOT="$SCRIPT_DIR"
fi
PREFIX="${MWDEPLOY_PREFIX:-/opt/mwdeploy}"
CONFIG_DIR="${MWDEPLOY_CONFIG_DIR:-/etc/mwdeploy}"
STATE_DIR="${MWDEPLOY_STATE_DIR:-/var/lib/mwdeploy}"
BIN_NAME="mwdeploy"
UNIT_NAME="mwdeploy.service"
UNIT_SRC="$ROOT/deploy/$UNIT_NAME"
UNIT_DST="/etc/systemd/system/$UNIT_NAME"
SKIP_SERVICE=0

while [[ $# -gt 0 ]]; do
    case "$1" in
        --prefix) PREFIX="$2"; shift 2 ;;
        --skip-service) SKIP_SERVICE=1; shift ;;
        *) echo "未知参数: $1" >&2; exit 1 ;;
    esac
done

if [[ $EUID -ne 0 ]]; then
    echo "请以 root 运行: sudo $0" >&2
    exit 1
fi

for f in "$ROOT/$BIN_NAME" "$ROOT/config.example.yaml"; do
    if [[ ! -e "$f" ]]; then
        echo "缺少安装文件: $f（请在解压后的发布包根目录执行）" >&2
        exit 1
    fi
done

echo "==> 创建系统用户与目录"
if ! id -u mwdeploy >/dev/null 2>&1; then
    useradd -r -s /sbin/nologin mwdeploy
fi
install -d -o mwdeploy -g mwdeploy -m 0750 "$STATE_DIR"
install -d -o mwdeploy -g mwdeploy -m 0750 "$STATE_DIR/plugins"
install -d -o mwdeploy -g mwdeploy -m 0750 "$STATE_DIR/artifacts"
install -d -o root -g mwdeploy -m 0750 "$CONFIG_DIR"

echo "==> 安装二进制与随包插件到 $PREFIX"
install -d -o root -g root -m 0755 "$PREFIX"
install -m 0755 "$ROOT/$BIN_NAME" "$PREFIX/$BIN_NAME"
if [[ -d "$ROOT/plugins" ]]; then
    rm -rf "$PREFIX/plugins"
    cp -r "$ROOT/plugins" "$PREFIX/plugins"
    echo "   已安装 plugins/（含安装包缓存）"
else
    echo "   发布包不含 plugins/，将使用 $CONFIG_DIR/config.yaml 中 plugins.dir 指定的外部插件目录"
fi
chown -R root:root "$PREFIX"
install -d -m 0755 /usr/local/bin
ln -sf "$PREFIX/$BIN_NAME" /usr/local/bin/mwdeploy

echo "==> 安装配置"
if [[ ! -f "$CONFIG_DIR/config.yaml" ]]; then
    # 将示例配置中的相对 ./data 路径改写为服务可写的 STATE_DIR 绝对路径
    # （systemd 单元启用 ProtectSystem=strict，仅 ReadWritePaths=/var/lib/mwdeploy 可写）
    sed -e "s#\"./data/mwdeploy.db\"#\"$STATE_DIR/mwdeploy.db\"#" \
        -e "s#\"./data/plugins\"#\"$STATE_DIR/plugins\"#" \
        -e "s#\"./data/master.key\"#\"$STATE_DIR/master.key\"#" \
        "$ROOT/config.example.yaml" > "$CONFIG_DIR/config.yaml"
    chown root:mwdeploy "$CONFIG_DIR/config.yaml"
    chmod 0640 "$CONFIG_DIR/config.yaml"
    echo "   已生成 $CONFIG_DIR/config.yaml（数据路径指向 $STATE_DIR），请按需修改"
else
    echo "   已存在 $CONFIG_DIR/config.yaml，保留不覆盖"
fi

if [[ -f "$UNIT_SRC" ]]; then
    echo "==> 安装 systemd 单元"
    # 单元中的路径与默认 PREFIX / CONFIG_DIR / STATE_DIR 一致；自定义路径需自行调整单元
    if [[ "$PREFIX" != "/opt/mwdeploy" || "$CONFIG_DIR" != "/etc/mwdeploy" || "$STATE_DIR" != "/var/lib/mwdeploy" ]]; then
        echo "   注意：自定义 --prefix/--config-dir/--state-dir 时需同步修改 $UNIT_NAME 中的 ExecStart、WorkingDirectory 与 ReadWritePaths" >&2
    fi
    install -m 0644 "$UNIT_SRC" "$UNIT_DST"
    if [[ "$SKIP_SERVICE" -eq 0 ]] && command -v systemctl >/dev/null 2>&1; then
        systemctl daemon-reload
        systemctl enable --now mwdeploy
        echo "==> 服务已启动，首次启动从日志获取 admin 初始密码："
        echo "    journalctl -u mwdeploy -f"
    else
        echo "==> 已安装单元但未启动服务（--skip-service 或环境无 systemctl）"
    fi
fi

echo "==> 完成：$PREFIX/$BIN_NAME"
