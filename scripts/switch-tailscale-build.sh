#!/usr/bin/env bash
set -euo pipefail

usage() {
    echo "Usage: $0 install BINARY | rollback"
}
case ${1:-} in
    install) [[ $# == 2 ]] || { usage >&2; exit 2; } ;;
    rollback) [[ $# == 1 ]] || { usage >&2; exit 2; } ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
esac
[[ $EUID == 0 ]] || { echo 'Run with sudo.' >&2; exit 1; }

dir=/usr/local/lib/sing-box-tailscale-dev
entry=/usr/local/bin/sing-box
unit=sing-box.service
exec 9>"$dir/.switch.lock"
flock 9
[[ -L $entry ]] || { echo "Expected a symlink at $entry" >&2; exit 1; }
old=$(realpath -e -- "$entry")
work=$(mktemp -d -- "${entry%/*}/.sing-box-switch.XXXXXX")
trap 'rm -rf -- "$work"' EXIT
switch_to() {
    ln -s -- "$1" "$work/link"
    mv -Tf -- "$work/link" "$entry"
}

if [[ $1 == install ]]; then
    new=$(mktemp -- "$dir/sing-box.XXXXXXXX")
    if ! install -m 0755 -- "$2" "$new" || ! "$new" -D /var/lib/sing-box -C /etc/sing-box check; then
        rm -f -- "$new"
        exit 1
    fi
    ln -s -- "$old" "$dir/.previous.$$"
    mv -Tf -- "$dir/.previous.$$" "$dir/previous"
else
    new=$(realpath -e -- "$dir/previous") || { echo 'No saved version for rollback.' >&2; exit 1; }
    "$new" -D /var/lib/sing-box -C /etc/sing-box check
fi
switch_to "$new"
if systemctl restart "$unit" && sleep 2 && systemctl is-active --quiet "$unit"; then
    "$entry" version
else
    echo "Service startup failed. Restoring $old" >&2
    switch_to "$old"
    systemctl restart "$unit"
    exit 1
fi
