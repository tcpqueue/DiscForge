#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat internal/buildinfo/VERSION)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
sed "s/@VERSION@/$version/g" packaging/discforge.manifest >"$work/app.manifest"
sed "s/@VERSION@/$version/g;s/@NUMERIC@/${version//./,}/g" packaging/app.rc >"$work/app.rc"
"${WINDRES:-x86_64-w64-mingw32-windres}" --preprocessor="${WINCC:-x86_64-w64-mingw32-gcc}" --preprocessor-arg=-E --preprocessor-arg=-xc -I "$work" -I . -i "$work/app.rc" -O coff -o "$work/app.syso"
cp "$work/app.syso" app_windows_amd64.syso
