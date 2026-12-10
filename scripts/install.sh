#!/usr/bin/env bash
# Install a local package or the latest GitHub Release.
set -euo pipefail

if (( $# > 1 )); then
  echo 'Usage: install.sh [package.deb]' >&2
  exit 1
fi
arch=$(dpkg --print-architecture)
case "$arch" in amd64|arm64) ;; *) echo "Unsupported architecture: $arch" >&2; exit 1;; esac

package=${1:-}
if [[ -z "$package" && -f "${BASH_SOURCE[0]:-}" ]]; then
  root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
  if [[ -f "$root/internal/app/VERSION" ]]; then
    version=$(tr -d '\r\n' < "$root/internal/app/VERSION")
    candidate="$root/dist/clashtx_${version}_${arch}.deb"
    if [[ -f "$candidate" ]]; then package=$candidate; fi
  fi
fi

if [[ -z "$package" ]]; then
  command -v curl >/dev/null || { echo 'curl is required to download the release.' >&2; exit 1; }
  command -v sha256sum >/dev/null || { echo 'sha256sum is required to verify the release.' >&2; exit 1; }
  download_dir=$(mktemp -d)
  trap 'rm -rf "$download_dir"' EXIT
  release='https://github.com/XLYing23333/ClashTerminalX/releases/latest/download'
  curl -fsSL --connect-timeout 10 --max-time 90 --max-filesize 1048576 "$release/SHA256SUMS" -o "$download_dir/SHA256SUMS"
  checksum=''
  filename=''
  while read -r hash name extra; do
    name=${name#\*}
    if [[ "$hash" =~ ^[0-9a-fA-F]{64}$ && "$name" =~ ^clashtx_[0-9]+\.[0-9]+\.[0-9]+_${arch}\.deb$ && -z "${extra:-}" ]]; then
      if [[ -n "$filename" ]]; then echo 'Ambiguous release checksum list.' >&2; exit 1; fi
      checksum=$hash
      filename=$name
    fi
  done < "$download_dir/SHA256SUMS"
  [[ -n "$filename" ]] || { echo 'Matching package not found in release checksums.' >&2; exit 1; }
  curl -fsSL --connect-timeout 10 --max-time 300 --max-filesize 104857600 "$release/$filename" -o "$download_dir/$filename"
  (cd "$download_dir" && printf '%s  %s\n' "$checksum" "$filename" | sha256sum -c -)
  package="$download_dir/$filename"
fi

if [[ ! -f "$package" ]]; then echo "Package not found: $package" >&2; exit 1; fi
package="$(cd "$(dirname "$package")" && pwd)/$(basename "$package")"
if [[ $EUID == 0 ]]; then apt-get install -y "$package"; else sudo apt-get install -y "$package"; fi

if direct_file=$(clashtx direct init); then
  printf 'Edit %s to add DIRECT entries and exclude domains from Fake-IP.\n' "$direct_file"
else
  echo 'Package installed. Run clashtx direct init to prepare the DIRECT list.' >&2
fi
