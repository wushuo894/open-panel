#!/bin/sh

# 版本设置脚本
# 用法: ./new_version.sh <new_version>

set -e

if [ $# -ne 1 ]; then
    echo "错误: 请指定版本号参数"
    echo "用法: $0 <new_version>"
    echo "示例: $0 2.0.0"
    exit 1
fi

VERSION="$1"

if ! echo "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9_-]+)?$'; then
    echo "错误: 版本号格式无效 '$VERSION'"
    echo "期望格式: 主版本号.次版本号.修订号[-限定符]"
    exit 1
fi

printf '%s\n' "$VERSION" > VERSION
echo "✅ 版本已成功更新为: $VERSION"
