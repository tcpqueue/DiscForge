#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=0.5.0
for arch in amd64 arm64;do
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
chmod 755 "$root"
install -d "$root"/{DEBIAN,usr/bin,usr/share/{applications,icons/hicolor/256x256/apps,doc/discforge}}
install -m755 dist/discforge-"$arch" "$root/usr/bin/discforge"
	install -d "$root/usr/lib/discforge"
	GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$root/usr/lib/discforge/udfmount" ./cmd/udfmount
install -m644 packaging/discforge.desktop "$root/usr/share/applications/"
install -m644 packaging/discforge.png "$root/usr/share/icons/hicolor/256x256/apps/"
install -m644 README.md LICENSE NOTICE "$root/usr/share/doc/discforge/"
cat >"$root/DEBIAN/control" <<CONTROL
Package: discforge
Version: $version
Section: utils
Priority: optional
Architecture: $arch
Maintainer: DiscForge <discforge@localhost>
Depends: libgtk-3-0, libx11-6, libglib2.0-0, libc6
Description: DiscForge - ISO9660 and UDF desktop image editor and experimental optical writer
 Native GTK desktop, offline use. Test media only.
CONTROL
dpkg-deb -Zxz --root-owner-group --build "$root" "dist/discforge_${version}_$arch.deb"
rm -rf -- "$root";trap - EXIT
done
