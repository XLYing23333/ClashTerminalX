#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
version=$(tr -d '\r\n' < internal/app/VERSION)
mkdir -p build/evidence
docker build -t "clashtx-browser:$version" -f scripts/go/browser.Dockerfile .
docker run --rm --memory=600m --memory-swap=1g --cpus=1 -v "$root:/work" "clashtx-browser:$version" python3 scripts/go/browser-check.py | tee build/evidence/browser.log
docker run --rm --memory=300m --cpus=1 -v "$root:/work" "clashtx-browser:$version" python3 scripts/go/gnome-check.py | tee build/evidence/gnome.log
