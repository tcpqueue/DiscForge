#!/usr/bin/env bash
set -euo pipefail
cd "${1:-dist}"
export LC_ALL=C
# Never include acceptance-only executables or a previous checksum file.
find . -maxdepth 1 -type f \( -iname 'discforge-*.tar.gz' -o -name 'DiscForge*.zip' -o -name 'DiscForge.exe' -o -name 'discforge-cli*' -o -name 'discforge_*.deb' -o -name 'discforge-amd64' -o -name 'discforge-arm64' -o -name 'udfmount-*' \) -printf '%f\0' | sort -z | xargs -0 -r sha256sum > SHA256SUMS
test -s SHA256SUMS
sha256sum -c SHA256SUMS
