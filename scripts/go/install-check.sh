#!/usr/bin/env bash
# Exercise release selection and checksum failures without installing packages.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
version=$(tr -d '\r\n' < "$root/internal/app/VERSION")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/assets"
for arch in amd64 arm64; do printf 'fixture-%s\n' "$arch" > "$tmp/assets/clashtx_${version}_${arch}.deb"; done
(cd "$tmp/assets" && sha256sum ./*.deb | sed 's#  \./#  #' > SHA256SUMS)
cp "$tmp/assets/SHA256SUMS" "$tmp/valid-sums"
cat > "$tmp/bin/dpkg" <<'MOCK'
#!/usr/bin/env bash
[[ "$*" == --print-architecture ]] || exit 1
printf '%s\n' "$TEST_FAKE_ARCH"
MOCK
cat > "$tmp/bin/curl" <<'MOCK'
#!/usr/bin/env bash
[[ "${TEST_CURL_FAIL:-}" != 1 ]] || exit 1
url='' output=''
while (( $# )); do
  case "$1" in -o) output=$2; shift 2;; https://*) url=$1; shift;; *) shift;; esac
done
[[ "$url" == https://github.com/XLYing23333/ClashTerminalX/releases/latest/download/* && -n "$output" ]] || exit 1
cp "$TEST_FIXTURE_DIR/${url##*/}" "$output"
MOCK
cat > "$tmp/bin/apt-get" <<'MOCK'
#!/usr/bin/env bash
[[ "$1" == install && "$2" == -y && $# == 3 ]] || exit 1
cp "$3" "$TEST_INSTALL_COPY"
MOCK
cat > "$tmp/bin/sudo" <<'MOCK'
#!/usr/bin/env bash
exec "$@"
MOCK
cat > "$tmp/bin/clashtx" <<'MOCK'
#!/usr/bin/env bash
[[ "$*" == 'direct init' && -f "$TEST_INSTALL_COPY" ]] || exit 1
touch "$TEST_DIRECT_FILE"
printf '%s\n' "$TEST_DIRECT_FILE"
MOCK
chmod +x "$tmp/bin/"*
export PATH="$tmp/bin:$PATH" TEST_FIXTURE_DIR="$tmp/assets" TEST_INSTALL_COPY="$tmp/installed"
export TEST_DIRECT_FILE="$tmp/direct.txt"
for TEST_FAKE_ARCH in amd64 arm64; do
  export TEST_FAKE_ARCH
  rm -f "$TEST_INSTALL_COPY" "$TEST_DIRECT_FILE"
  result=$(bash < "$root/scripts/install.sh")
  cmp "$TEST_INSTALL_COPY" "$tmp/assets/clashtx_${version}_${TEST_FAKE_ARCH}.deb"
  [[ -f "$TEST_DIRECT_FILE" && "$result" == *"$TEST_DIRECT_FILE"* ]]
done
rm -f "$TEST_INSTALL_COPY"
printf '%064d  clashtx_%s_%s.deb\n' 0 "$version" "$TEST_FAKE_ARCH" > "$tmp/assets/SHA256SUMS"
if bash < "$root/scripts/install.sh" >/dev/null 2>&1; then echo 'Accepted a bad checksum' >&2; exit 1; fi
[[ ! -e "$TEST_INSTALL_COPY" ]]
cp "$tmp/valid-sums" "$tmp/assets/SHA256SUMS"
cat "$tmp/valid-sums" >> "$tmp/assets/SHA256SUMS"
if bash < "$root/scripts/install.sh" >/dev/null 2>&1; then echo 'Accepted ambiguous checksums' >&2; exit 1; fi
[[ ! -e "$TEST_INSTALL_COPY" ]]
export TEST_FAKE_ARCH=unsupported
if bash < "$root/scripts/install.sh" >/dev/null 2>&1; then echo 'Accepted an unsupported architecture' >&2; exit 1; fi
export TEST_FAKE_ARCH=amd64 TEST_CURL_FAIL=1
if bash < "$root/scripts/install.sh" >/dev/null 2>&1; then echo 'Accepted a failed download' >&2; exit 1; fi
[[ ! -e "$TEST_INSTALL_COPY" ]]
bash "$root/scripts/install.sh" "$tmp/assets/clashtx_${version}_amd64.deb" >/dev/null
cmp "$TEST_INSTALL_COPY" "$tmp/assets/clashtx_${version}_amd64.deb"
echo 'PASS: release selection, checksum validation and local installation'
