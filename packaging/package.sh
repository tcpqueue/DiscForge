#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=1.1.2
for arch in amd64 arm64;do
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
chmod 755 "$root"
install -d "$root"/{DEBIAN,usr/bin,usr/share/{applications,pixmaps,doc/discforge}}
install -m755 dist/discforge-"$arch" "$root/usr/bin/discforge"
	install -d "$root/usr/lib/discforge"
	GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$root/usr/lib/discforge/udfmount" ./cmd/udfmount
install -m644 packaging/discforge.desktop "$root/usr/share/applications/"
go run packaging/menuicons.go "$root/usr/share"
install -m644 "$root/usr/share/icons/hicolor/256x256/apps/discforge.png" "$root/usr/share/pixmaps/discforge.png"
install -m644 README.md TESTS.md WINDOWS-LEGACY.md LICENSE NOTICE "$root/usr/share/doc/discforge/"
install -Dm644 packaging/io.github.tcpqueue.discforge.policy "$root/usr/share/polkit-1/actions/io.github.tcpqueue.discforge.policy"
cat NOTICE LICENSE >"$root/usr/share/doc/discforge/copyright"
for script in postinst postrm; do
cat >"$root/DEBIAN/$script" <<'SCRIPT'
#!/bin/sh
set -e
case "$1" in
  configure|remove|purge)
    if command -v update-desktop-database >/dev/null; then
      update-desktop-database -q /usr/share/applications || true
    fi
    if command -v gtk-update-icon-cache >/dev/null && [ -e /usr/share/icons/hicolor/index.theme ]; then
      gtk-update-icon-cache -q -t /usr/share/icons/hicolor || true
    fi ;;
esac
exit 0
SCRIPT
chmod 755 "$root/DEBIAN/$script"
done
cat >"$root/DEBIAN/control" <<CONTROL
Package: discforge
Version: $version
Section: utils
Priority: optional
Architecture: $arch
Maintainer: DiscForge Project <tcpqueue@users.noreply.github.com>
Homepage: https://github.com/tcpqueue/DiscForge
Recommends: policykit-1, udisks2, fonts-noto-cjk
Depends: libgtk-3-0, libx11-6, libglib2.0-0, libc6
Description: DiscForge - ISO9660 and UDF desktop image editor and optical writer
 Native GTK desktop with offline image editing and direct MMC recording.
CONTROL
dpkg-deb -Zxz --root-owner-group --build "$root" "dist/discforge_${version}_$arch.deb"
rm -rf -- "$root";trap - EXIT
done
