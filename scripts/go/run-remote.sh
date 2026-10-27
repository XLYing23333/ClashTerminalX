#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export GOFLAGS=-mod=readonly GOMAXPROCS=${GOMAXPROCS:-1} GOMEMLIMIT=${GOMEMLIMIT:-300MiB}
evidence=${CLASHTX_EVIDENCE_DIR:-build/evidence}
mkdir -p "$evidence"
go test -p 1 ./internal/... ./cmd/... 2>&1 | tee "$evidence/unit.log"
go test -race -p 1 ./internal/... ./cmd/... 2>&1 | tee "$evidence/race.log"
go vet ./internal/... ./cmd/... 2>&1 | tee "$evidence/vet.log"
for arch in amd64 arm64; do
  bash scripts/go/build-deb.sh "$arch"
  bash scripts/go/build-portable.sh "$arch"
done
