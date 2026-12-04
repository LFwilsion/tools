#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p secrets data
chmod 700 secrets
if [ -f secrets/master.key ]; then
  printf '%s\n' '已保留现有加密主密钥。'
  exit 0
fi
# Stage complete files behind a private directory; publish without overwriting.
stage=$(mktemp -d secrets/.init.XXXXXX)
trap 'rm -rf "$stage"' EXIT
openssl rand -base64 32 > "$stage/master.key"
chmod 444 "$stage/master.key"
ln "$stage/master.key" secrets/master.key
printf '%s\n' '加密主密钥初始化完成。'
