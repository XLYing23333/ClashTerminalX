#!/usr/bin/env bash
# Optional full-system VM checks need KVM and the validation image.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
version=$(tr -d '\r\n' < internal/app/VERSION)
mkdir -p build/evidence
docker build -t "clashtx-validation:$version" -f scripts/go/validation.Dockerfile .
docker run --rm --device /dev/kvm --memory=800m --memory-swap=1200m --cpus=1 -v "$root:/work" "clashtx-validation:$version" python3 scripts/go/vm-matrix.py "$@"
bash scripts/go/container-check.sh | tee build/evidence/container.log
