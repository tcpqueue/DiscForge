#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
if [ "$#" -gt 0 ]; then
    upstream=$1
else
    (cd "$work" && GOWORK=off go mod download github.com/gen2brain/iup-go/iup@v0.32.0)
    upstream="$(go env GOMODCACHE)/github.com/gen2brain/iup-go/iup@v0.32.0"
fi
test -f "$upstream/go.mod"
cp -R "$upstream" "$work/iup"
chmod -R u+w "$work/iup"
for change in patches/iup/*.patch; do
    patch -d "$work/iup" --batch --fuzz=0 -p1 <"$change"
done
diff -qr "$work/iup" third_party/iup
