#!/usr/bin/env bash
# Disposable checks without host networking, privileges or TUN.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
version=$(tr -d '\r\n' < "$root/internal/app/VERSION")
for image in debian:12-slim ubuntu:22.04; do
  docker run --rm --memory=400m --cpus=1 -e CLASHTX_VERSION="$version" -v "$root/dist:/artifacts:ro" "$image" sh -ec '
    apt-get update -qq
    apt-get install -y --no-install-recommends ca-certificates util-linux >/dev/null
    test ! -x /usr/bin/python3
    dpkg -i /artifacts/clashtx_${CLASHTX_VERSION}_amd64.deb >/dev/null
    clashtx version
    clashtx start
    clashtx status | grep '"'"'"active": true'"'"'
    clashtx mode system
    . /root/.clashtx/config/proxy.env
    test "$http_proxy" = http://127.0.0.1:7897
    if clashtx mode tun; then exit 1; fi
    clashtx logs clean
    clashtx restart
    clashtx stop
    dpkg --purge clashtx >/dev/null
    test -f /root/.clashtx/config/config.json
  '
done
