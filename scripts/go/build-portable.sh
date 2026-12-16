#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/package-common.sh" "$@"
name="clashtx_${version}_linux_${arch}"
package="build/portable-$arch/$name"
rm -rf "build/portable-$arch"
mkdir -p "$package/lib" "$package/geodata" "$package/examples" "$package/licenses"
install -m 755 "build/bin-$arch/clashtx" "$package/clashtx"
gzip -dc "build/assets/$asset" > "$package/lib/mihomo"
chmod 755 "$package/lib/mihomo"
install -m 644 vendor/geodata/geoip.metadb vendor/geodata/geosite.dat "$package/geodata/"
install -m 644 examples/direct.txt examples/global_script.js "$package/examples/"
install -m 644 LICENSE README.md README-CN.md "$package/"
install -m 644 packaging/assets.sha256 "$package/"
# Include dependency notices shared with the deb.
if [[ -d build/deb-$arch/usr/share/doc/clashtx/licenses ]]; then
  cp -a "build/deb-$arch/usr/share/doc/clashtx/licenses/." "$package/licenses/"
else
  go list -mod=readonly -m -f '{{.Path}}|{{.Dir}}' all | while IFS='|' read -r module directory; do
    [[ -n "$directory" ]] || continue
    name=${module//\//_}
    for license in LICENSE LICENSE.md LICENSE.txt COPYING; do
      if [[ -f "$directory/$license" ]]; then install -m 644 "$directory/$license" "$package/licenses/$name.txt"; break; fi
    done
  done
fi
cat > "$package/START.txt" <<'START'
ClashTerminalX Portable (User Mode — No sudo Required)
======================================================
1. Launch TUI:             ./clashtx
2. Add subscription:       ./clashtx subscriptions add NAME URL
3. Activate subscription:  ./clashtx subscriptions activate NAME
4. Enable LAN+CN direct:   ./clashtx direct preset cn
5. Enable AI proxy rules:  ./clashtx proxy preset ai
6. Start user daemon:      ./clashtx start
7. Load shell proxy:       source ~/.clashtx/config/proxy.env
   (or add permanently:    ./clashtx shell-init >> ~/.zshrc)
8. Probe OpenAI/Codex:     ./clashtx check-ai

User data defaults to ~/.clashtx. Use --home PATH for an isolated instance.
Only TUN mode (./clashtx mode tun) requires sudo.
See README.md or README-CN.md for full documentation.
START
tar --sort=name --mtime="@${SOURCE_DATE_EPOCH:-0}" --owner=0 --group=0 --numeric-owner -czf "dist/$name.tar.gz" -C "build/portable-$arch" "$name"
