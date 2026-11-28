#!/usr/bin/env bash
# Nginx 源码编译安装
# 参数：$1=安装目录  $2=源码包
set -euo pipefail

INSTALL_DIR="$1"
ARTIFACT="$2"

echo "[mwdeploy] install nginx to ${INSTALL_DIR}"

if [[ -x "${INSTALL_DIR}/sbin/nginx" ]]; then
    echo "[mwdeploy] nginx already present, skip"
    exit 0
fi

WORK_DIR="$(mktemp -d /tmp/mwdeploy-nginx.XXXXXX)"
cleanup() { rm -rf "${WORK_DIR}"; }
trap cleanup EXIT

tar -xzf "${ARTIFACT}" -C "${WORK_DIR}" --strip-components=1

cd "${WORK_DIR}"
./configure \
    --prefix="${INSTALL_DIR}" \
    --user=nginx \
    --group=nginx \
    --with-http_ssl_module \
    --with-http_v2_module \
    --with-http_realip_module \
    --with-http_stub_status_module \
    --with-http_gzip_static_module \
    --with-threads \
    --with-file-aio

make -j"$(nproc)"
make install

mkdir -p /var/log/nginx /var/cache/nginx
chown -R nginx:nginx /var/log/nginx /var/cache/nginx

echo "[mwdeploy] nginx installed"
