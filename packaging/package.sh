#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(cat internal/buildinfo/VERSION)
if [ "$#" -eq 0 ];then set -- amd64 arm64;fi
for arch in "$@";do
case "$arch" in amd64|arm64) ;; *) echo "Unknown architecture $arch" >&2; exit 2;; esac
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
chmod 755 "$root"
install -d "$root"/{DEBIAN,usr/bin,usr/share/{applications,pixmaps,doc/discforge}}
install -m755 dist/discforge-"$arch" "$root/usr/bin/discforge"
	install -d "$root/usr/lib/discforge"
	GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -buildmode=pie -trimpath -ldflags="-s -w -X discforge/internal/buildinfo.Version=$version" -o "$root/usr/lib/discforge/udfmount" ./cmd/udfmount
install -m644 packaging/discforge.desktop "$root/usr/share/applications/"
go run packaging/menuicons.go "$root/usr/share"
install -m644 "$root/usr/share/icons/hicolor/256x256/apps/discforge.png" "$root/usr/share/pixmaps/discforge.png"
install -m644 README.md GUIDE.md CHANGELOG.md TESTS.md WINDOWS-LEGACY.md LICENSE NOTICE "$root/usr/share/doc/discforge/"
install -Dm644 packaging/io.github.tcpqueue.discforge.policy "$root/usr/share/polkit-1/actions/io.github.tcpqueue.discforge.policy"
doc="$root/usr/share/doc/discforge"
install -Dm644 docs/desktop.png "$doc/docs/desktop.png"
install -Dm644 packaging/discforge.png "$doc/packaging/discforge.png"
{
 echo "DiscForge contributors, licensed under GPL-3.0."
 echo "See /usr/share/common-licenses/GPL-3 for the full license text."
 cat NOTICE
} >"$doc/copyright"
install -d "$root/usr/share/man/man1"
gzip -9nc packaging/discforge.1 >"$root/usr/share/man/man1/discforge.1.gz"
stamp=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct 2>/dev/null || date +%s)}
{
 printf 'discforge (%s) unstable; urgency=medium\n\n' "$version"
 echo "  * Update the optical recording engine, desktop and image tools."
 printf '\n -- DiscForge Project <tcpqueue@users.noreply.github.com>  %s\n' "$(LC_ALL=C date -Ru -d "@$stamp")"
} |gzip -9nc >"$doc/changelog.gz"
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
Recommends: pkexec | policykit-1, udisks2, fonts-noto-cjk
Depends: libgtk-3-0, libx11-6, libglib2.0-0, libc6
Description: ISO9660 and UDF desktop image editor and optical writer
 Native GTK desktop with offline image editing and direct MMC recording.
CONTROL
dpkg-deb -Zxz --root-owner-group --build "$root" "dist/discforge_${version}_$arch.deb"
rm -rf -- "$root";trap - EXIT
done
