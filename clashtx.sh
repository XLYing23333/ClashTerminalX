#!/usr/bin/env bash
# Compatibility launcher. Safe to source in Bash or Zsh. Runs in user mode without sudo by default.
_clashtx_is_sourced() {
  if [[ -n "${ZSH_VERSION:-}" ]]; then [[ "${ZSH_EVAL_CONTEXT:-}" == *:file* ]];
  else [[ "${BASH_SOURCE[0]}" != "$0" ]]; fi
}
_clashtx_go_main() {
  local self_dir
  if [[ -n "${ZSH_VERSION:-}" ]]; then
    self_dir="$(cd "$(dirname "$0")" && pwd)"
  else
    self_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
  fi
  local binary="${CLASHTX_BIN:-}"
  if [[ -z "$binary" ]]; then
    if [[ -x "${self_dir}/clashtx" ]]; then
      binary="${self_dir}/clashtx"
    else
      binary="/usr/bin/clashtx"
    fi
  fi
  if [[ ! -x "$binary" ]]; then
    echo 'ClashTerminalX binary not found. Extract the portable package or set CLASHTX_BIN.' >&2
    return 1
  fi
  if [[ "${1:-}" == source ]] && _clashtx_is_sourced; then
    local command
    command=$("$binary" source) || return
    eval "$command"
    return
  fi
  if _clashtx_is_sourced && [[ "${1:-}" == start || "${1:-}" == restart ]]; then
    "$binary" "$@" || return
    local env_file="${CLASHTX_CONFIG_DIR:-${CLASHTX_HOME:-$HOME/.clashtx}/config}/proxy.env"
    if [[ -f "$env_file" ]]; then . "$env_file"; fi
    return
  fi
  "$binary" "$@"
}
if _clashtx_go_main "$@"; then _clashtx_result=0; else _clashtx_result=$?; fi
if _clashtx_is_sourced; then return "$_clashtx_result"; fi
exit "$_clashtx_result"
