#!/usr/bin/env bash
# XXL-JOB 数据库初始化脚本
# 参数：$1=mysql 客户端  $2=主机  $3=端口  $4=用户  $5=数据库名  $6=SQL 文件
# 密码从 MYSQL_PWD 环境变量读取，避免出现在命令行。
set -euo pipefail

MYSQL_BIN="$1"
DB_HOST="$2"
DB_PORT="$3"
DB_USER="$4"
DB_NAME="$5"
SQL_FILE="$6"

if ! [[ "$DB_NAME" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]; then
    echo "数据库名不合法: $DB_NAME" >&2
    exit 1
fi

RENDERED="$(mktemp /tmp/mwdeploy/xxl-job/tables.XXXXXX.sql)"
trap 'rm -f "$RENDERED"' EXIT

sed \
    -e "s/^CREATE database if NOT EXISTS \`xxl_job\`/CREATE database if NOT EXISTS \`$DB_NAME\`/" \
    -e "s/^use \`xxl_job\`;/use \`$DB_NAME\`;/" \
    "$SQL_FILE" > "$RENDERED"

# 表已存在时视为已初始化，避免重复导入。
if "$MYSQL_BIN" -h "$DB_HOST" -P "$DB_PORT" -u "$DB_USER" -N -e \
    "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='$DB_NAME' AND table_name='xxl_job_info'" \
    2>/dev/null | grep -q '^1$'; then
    echo "[mwdeploy] xxl-job schema already initialized"
    exit 0
fi

echo "[mwdeploy] initialize xxl-job schema in $DB_NAME"
"$MYSQL_BIN" -h "$DB_HOST" -P "$DB_PORT" -u "$DB_USER" --default-character-set=utf8mb4 < "$RENDERED"
