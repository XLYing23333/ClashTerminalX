#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
version=$(tr -d '\r\n' < internal/app/VERSION)
evidence=${CLASHTX_EVIDENCE_DIR:-build/evidence}
# Require the acceptance manifest before exporting artifacts.
python3 - "$evidence/acceptance.json" "$version" <<'CHECK'
import json,sys
r=json.load(open(sys.argv[1]))
assert r['version']==sys.argv[2], 'Acceptance version mismatch'
required={'unit','race','vet','deb-install','portable','direct-reload','core-update','wget-204'}
assert required <= {k for k,v in r['checks'].items() if v is True}, 'Acceptance checks incomplete'
CHECK
for arch in amd64 arm64; do
  test -f "dist/clashtx_${version}_${arch}.deb"
  test -f "dist/clashtx_${version}_linux_${arch}.tar.gz"
done
# An explicit source list excludes runtime data and test evidence.
tar --sort=name --mtime="@${SOURCE_DATE_EPOCH:-0}" --owner=0 --group=0 --numeric-owner --exclude='__pycache__' -czf "dist/clashtx_${version}_source.tar.gz" .dockerignore .gitignore cmd internal go.mod go.sum examples/direct.txt examples/global_script.js packaging scripts/go scripts/install.sh scripts/clashtx-entry.sh scripts/clashtx-shell.sh scripts/fetch-geodata.sh clashtx.sh docs/RELEASING.md docs/PYTHON-LEGACY.md docs/PYTHON-LEGACY-CN.md README.md README-CN.md LICENSE asset/LOGO.png asset/Bar.png asset/img-webui-go-dashboard.png asset/img-webui-go.png vendor/geodata
python3 - "$version" <<'CLEAN'
import pathlib,shutil,sys
v=sys.argv[1]; root=pathlib.Path('dist')
keep={f'clashtx_{v}_{a}.deb' for a in ['amd64','arm64']}|{f'clashtx_{v}_linux_{a}.tar.gz' for a in ['amd64','arm64']}|{f'clashtx_{v}_source.tar.gz','SHA256SUMS'}
for p in root.iterdir():
 if p.name not in keep:
  if p.is_dir() and not p.is_symlink(): shutil.rmtree(p)
  else: p.unlink()
CLEAN
(cd dist; sha256sum "clashtx_${version}_amd64.deb" "clashtx_${version}_arm64.deb" "clashtx_${version}_linux_amd64.tar.gz" "clashtx_${version}_linux_arm64.tar.gz" "clashtx_${version}_source.tar.gz" > SHA256SUMS)
printf 'Release assets ready in dist/\n'
