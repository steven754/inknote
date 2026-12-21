#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
dest="${OUT:-$PWD/build}"
mkdir -p "$dest"
dest=$(cd "$dest" && pwd)
mkdir -p "$dest/docker/bin"
cp -R packaging/docker/. "$dest/docker/"
cp README.md THIRD_PARTY.txt "$dest/docker/"
mkdir -p "$dest/docker/docs"
cp docs/*.png "$dest/docker/docs/"
npm ci --no-audit --no-fund
npm run build
go test ./server
go vet ./server
go build -o "$dest/inknote" ./server
if [[ "${TEST_BROWSER:-0}" == 1 ]];then INKNOTE_BIN="$dest/inknote" npm test;fi
for arch in amd64 arm64;do
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o "$dest/docker/bin/inknote-$arch" ./server
done
if [[ -n "${FNPACK:-}" ]];then
  ./packaging/package.sh "$dest/docker" "$dest"
fi
