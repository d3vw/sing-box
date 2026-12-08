#!/usr/bin/env bash
# Deploy a local build to the executable used by sing-box.service.
set -euo pipefail

usage() {
    printf 'Usage: sudo %s [--check] [BINARY]\n' "$0"
    printf 'BINARY defaults to sing-box in the repository root. --check validates the build and config.\n'
}

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

check_only=false
case ${1:-} in
    -h|--help) usage; exit 0 ;;
    --check) check_only=true; shift ;;
esac
if [[ $# -gt 1 || ${1:-} == -* ]]; then
    usage >&2
    exit 2
fi
[[ $EUID == 0 ]] || fail 'Run this script with sudo.'

repo_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
source_binary=${1:-$repo_dir/sing-box}
[[ -f "$source_binary" && -x "$source_binary" ]] || fail "Build missing or not executable: $source_binary"

unit=sing-box.service
[[ $(systemctl show -p LoadState --value "$unit") == loaded ]] || fail "$unit is not loaded."
[[ $(systemctl show -p NeedDaemonReload --value "$unit") == no ]] || fail "Reload the systemd unit before running this script."

exec_start=$(systemctl show -p ExecStart --value "$unit")
# Accept the direct ExecStart layout used by the packaged and local units.
path_pattern='(/[a-zA-Z0-9_./-]+)'
exec_pattern="^\\{ path=(/usr/(local/)?bin/sing-box) ; argv\\[\\]=\\1 -D $path_pattern -C $path_pattern run ;"
[[ $exec_start =~ $exec_pattern ]] || fail "Unsupported ExecStart for $unit. Expected sing-box -D DIR -C DIR run."
target=${BASH_REMATCH[1]}
config_args=(-D "${BASH_REMATCH[3]}" -C "${BASH_REMATCH[4]}")
[[ -f "$target" && -x "$target" ]] || fail "Installed binary missing or not executable: $target"

service_user=$(systemctl show -p User --value "$unit")
service_group=$(systemctl show -p Group --value "$unit")
check_command=(env LD_BIND_NOW=1)
if [[ -n "$service_user" || -n "$service_group" ]]; then
    check_command=(runuser -u "${service_user:-root}")
    if [[ -n "$service_group" ]]; then
        check_command+=(-g "$service_group")
    fi
    check_command+=(-- env LD_BIND_NOW=1)
fi

exec 9>"${target}.deploy.lock"
flock -n 9 || fail 'Another sing-box deployment is running.'
work_dir=$(mktemp -d -- "${target}.deploy.XXXXXXXX")
backup="${target}.bak.$(date +%Y%m%d-%H%M%S).${work_dir##*.}"
replaced=false

restart_and_verify() {
    systemctl restart "$unit" || return 1
    service_pid=$(systemctl show -p MainPID --value "$unit") || return 1
    [[ $service_pid =~ ^[1-9][0-9]*$ ]] || return 1
    sleep 3
    [[ $(systemctl show -p MainPID --value "$unit") == "$service_pid" ]] &&
        systemctl is-active --quiet "$unit"
}

cleanup() {
    local status=$?
    trap '' HUP INT TERM
    if (( status != 0 )) && $replaced; then
        printf 'Deployment failed. Restoring %s\n' "$backup" >&2
        systemctl --no-pager --full status "$unit" >&2 || true
        if cp -a -- "$backup" "$work_dir/restore" && mv -Tf -- "$work_dir/restore" "$target"; then
            systemctl reset-failed "$unit" || true
            if ! restart_and_verify; then
                printf 'The old binary was restored. Check service status with systemctl status %s\n' "$unit" >&2
            fi
        else
            printf 'Automatic restore failed. Backup: %s\n' "$backup" >&2
        fi
    fi
    rm -rf -- "$work_dir"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

chmod 0755 -- "$work_dir"
candidate="$work_dir/sing-box"
install -o root -g root -m 0755 -- "$source_binary" "$candidate"
"${check_command[@]}" "$candidate" version
"${check_command[@]}" "$candidate" "${config_args[@]}" check
if $check_only; then
    printf 'Configuration check passed for %s.\n' "$unit"
    exit 0
fi

# Preserve the old inode (or symlink) and replace the installed path atomically.
ln -P -- "$target" "$backup"
replaced=true
mv -Tf -- "$candidate" "$target"
restart_and_verify || fail "$unit did not stay up after restart."
replaced=false
printf 'Restarted %s (PID %s). Backup: %s\n' "$unit" "$service_pid" "$backup"
