#!/usr/bin/env bash
# Compatibility launcher. Safe to source in Bash or Zsh.
_clashtx_is_sourced() {
  if [[ -n "${ZSH_VERSION:-}" ]]; then [[ "${ZSH_EVAL_CONTEXT:-}" == *:file* ]];
  else [[ "${BASH_SOURCE[0]}" != "$0" ]]; fi
}
_clashtx_go_main() {
  local binary="${CLASHTX_BIN:-/usr/bin/clashtx}"
  if [[ ! -x "$binary" ]]; then
    echo 'ClashTerminalX is not installed. Install the matching deb with scripts/install.sh.' >&2
    return 1
  fi
  if [[ "${1:-}" == source ]] && _clashtx_is_sourced; then
    local command
    command=$("$binary" source) || return
    eval "$command"
    return
  fi
  if _clashtx_is_sourced && [[ "${1:-}" == start || "${1:-}" == restart ]]; then
    if [[ $EUID == 0 ]]; then "$binary" "$@" || return
    else sudo "$binary" "$@" || return; fi
    local env_file="${CLASHTX_CONFIG_DIR:-${CLASHTX_HOME:-$HOME/.clashtx}/config}/proxy.env"
    if [[ -f "$env_file" ]]; then . "$env_file"; fi
    return
  fi
  "$binary" "$@"
}
if _clashtx_go_main "$@"; then _clashtx_result=0; else _clashtx_result=$?; fi
if _clashtx_is_sourced; then return "$_clashtx_result"; fi
exit "$_clashtx_result"
