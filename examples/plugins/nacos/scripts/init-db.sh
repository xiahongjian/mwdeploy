#!/usr/bin/env bash
# Nacos 数据库初始化脚本
# 参数：$1=mysql 客户端  $2=主机  $3=端口  $4=用户  $5=数据库名  $6=mysql-schema.sql
# 密码从 MYSQL_PWD 环境变量读取，避免出现在命令行。
set -euo pipefail

MYSQL_BIN="$1"
DB_HOST="$2"
DB_PORT="$3"
DB_USER="$4"
DB_NAME="$5"
SCHEMA_FILE="$6"

if ! [[ "$DB_NAME" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]; then
    echo "数据库名不合法: $DB_NAME" >&2
    exit 1
fi

if [ ! -f "$SCHEMA_FILE" ]; then
    echo "建表脚本不存在: $SCHEMA_FILE" >&2
    exit 1
fi

MYSQL=("$MYSQL_BIN" -h "$DB_HOST" -P "$DB_PORT" -u "$DB_USER")

# 表已存在时视为已初始化，避免重复导入。
if "${MYSQL[@]}" -N -B -e \
    "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='$DB_NAME' AND table_name='config_info'" \
    2>/dev/null | grep -q '^1$'; then
    echo "[mwdeploy] nacos schema already initialized"
    exit 0
fi

DB_EXISTS="$("${MYSQL[@]}" -N -B -e \
    "SELECT COUNT(*) FROM information_schema.schemata WHERE schema_name='$DB_NAME'" 2>/dev/null || echo 0)"
if [ "$DB_EXISTS" = "0" ]; then
    echo "[mwdeploy] create database $DB_NAME"
    "${MYSQL[@]}" -e "CREATE DATABASE \`$DB_NAME\` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"
fi

echo "[mwdeploy] initialize nacos schema in $DB_NAME"
"${MYSQL[@]}" --default-character-set=utf8mb4 "$DB_NAME" < "$SCHEMA_FILE"

echo "[mwdeploy] nacos schema initialized"
