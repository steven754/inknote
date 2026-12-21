#!/bin/bash
set -euo pipefail
src=$(cd "$(dirname "$0")" && pwd)
bin=$(cd "$1" && pwd)
out=$(cd "$2" && pwd)
work=$(mktemp -d "$out/stage.XXXXXXXX")
for platform in x86 arm;do
 arch=amd64
 if [[ $platform == arm ]];then arch=arm64;fi
 mkdir -p "$work/$platform"
 cp -R "$src/inknote" "$work/$platform/inknote"
 (
 cd "$work/$platform"
 sed "s/^platform=.*/platform=$platform/" "$src/inknote/manifest" > inknote/manifest
 cp "$bin/bin/inknote-$arch" inknote/app/inknote
 cp "$src/../THIRD_PARTY.txt" inknote/app/THIRD_PARTY.txt
 chmod 755 inknote/cmd/* inknote/app/inknote
 "${FNPACK:-fnpack}" build --nosign -d inknote
 mv inknote.fpk "$out/inknote-0.1.0-$arch-local.fpk"
 )
done
