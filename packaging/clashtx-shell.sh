# Optional Bash/Zsh integration. Add to ~/.bashrc or ~/.zshrc:
# source /usr/share/clashtx/clashtx-shell.sh
clashtx() {
  case "${1:-}" in
    source) eval "$(/usr/bin/clashtx source)" ;;
    start|restart)
      if sudo /usr/bin/clashtx "$@"; then
        if [ -f "${CLASHTX_CONFIG_DIR:-${CLASHTX_HOME:-$HOME/.clashtx}/config}/proxy.env" ]; then
          . "${CLASHTX_CONFIG_DIR:-${CLASHTX_HOME:-$HOME/.clashtx}/config}/proxy.env"
        fi
      else
        return $?
      fi ;;
    *) sudo /usr/bin/clashtx "$@" ;;
  esac
}
