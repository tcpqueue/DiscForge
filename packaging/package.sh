#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=0.1.0
for arch in amd64 arm64;do
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
chmod 755 "$root"
install -d "$root"/{DEBIAN,usr/bin,usr/share/{applications,icons/hicolor/256x256/apps,doc/discforge}}
install -m755 dist/discforge-"$arch" "$root/usr/bin/discforge"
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
Description: DiscForge - ISO9660 and UDF desktop image editor and experimental DVD+R writer
 Native GTK desktop, offline use. Test media only.
CONTROL
dpkg-deb -Zxz --root-owner-group --build "$root" "dist/discforge_${version}_$arch.deb"
rm -rf -- "$root";trap - EXIT
done
