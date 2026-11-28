#!/usr/bin/env bash
# Redis 源码编译安装脚本
# 参数：$1=版本  $2=安装目录  $3=源码包路径
set -euo pipefail

VERSION="$1"
INSTALL_DIR="$2"
ARTIFACT="$3"

echo "[mwdeploy] start install redis ${VERSION} -> ${INSTALL_DIR}"

if [[ -x "${INSTALL_DIR}/bin/redis-server" ]]; then
    if "${INSTALL_DIR}/bin/redis-server" --version | grep -q "v=${VERSION}"; then
        echo "[mwdeploy] redis ${VERSION} already installed, skip"
        exit 0
    fi
    echo "[mwdeploy] existing redis version mismatch, reinstall"
fi

if [[ ! -f "${ARTIFACT}" ]]; then
    echo "[mwdeploy] artifact not found: ${ARTIFACT}" >&2
    exit 1
fi

WORK_DIR="$(mktemp -d /tmp/mwdeploy-redis.XXXXXX)"
cleanup() { rm -rf "${WORK_DIR}"; }
trap cleanup EXIT

echo "[mwdeploy] extracting ${ARTIFACT}"
tar -xzf "${ARTIFACT}" -C "${WORK_DIR}" --strip-components=1

echo "[mwdeploy] building (jobs=$(nproc))"
make -C "${WORK_DIR}" -j"$(nproc)" MALLOC=libc

echo "[mwdeploy] installing to ${INSTALL_DIR}"
make -C "${WORK_DIR}" PREFIX="${INSTALL_DIR}" install

mkdir -p "${INSTALL_DIR}/etc"
echo "[mwdeploy] done"
