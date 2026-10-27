#!/usr/bin/env bash
# Source the installed Go Shell integration. No Python environment is needed.
if [[ -f /usr/share/clashtx/clashtx-shell.sh ]]; then
  . /usr/share/clashtx/clashtx-shell.sh
else
  echo 'Install the ClashTerminalX Go deb before enabling Shell integration.' >&2
  return 1 2>/dev/null || exit 1
fi
