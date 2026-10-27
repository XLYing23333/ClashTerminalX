#!/usr/bin/env bash
# Shared metadata and assets for both package formats.
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
cd "$root"
version=$(tr -d '\r\n' < internal/app/VERSION)
core_version=$(tr -d '\r\n' < packaging/mihomo-version)
arch=${1:?Usage: package-script amd64|arm64}
case "$arch" in amd64|arm64) ;; *) echo 'Unsupported architecture' >&2; exit 2;; esac
mkdir -p dist build/assets
asset="mihomo-linux-${arch}-${core_version}.gz"
if [[ $arch == amd64 ]]; then asset="mihomo-linux-amd64-compatible-${core_version}.gz"; fi
checksum=$(awk -v name="$asset" '$2 == name { print $1 }' packaging/assets.sha256)
[[ ${#checksum} == 64 ]] || { echo "Missing locked checksum: $asset" >&2; exit 1; }
if [[ ! -f build/assets/$asset ]]; then
  candidate=$(mktemp "build/assets/.download.XXXXXX")
  trap 'rm -f "$candidate"' EXIT
  curl -fsSL --http1.1 --connect-timeout 10 --max-time 240 --max-filesize 67108864 --retry 3 --retry-all-errors "https://github.com/MetaCubeX/mihomo/releases/download/$core_version/$asset" -o "$candidate"
  printf '%s  %s\n' "$checksum" "$candidate" | sha256sum -c -
  mv "$candidate" "build/assets/$asset"
  trap - EXIT
fi
(cd build/assets; printf '%s  %s\n' "$checksum" "$asset" | sha256sum -c -)
mkdir -p "build/bin-$arch"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" GOAMD64=v1 GOMAXPROCS=${GOMAXPROCS:-1} go build -mod=readonly -p 1 -trimpath -ldflags='-s -w' -o "build/bin-$arch/clashtx" ./cmd/clashtx
