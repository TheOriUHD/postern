#!/bin/sh
# nfpm preremove for the postern-hub .deb/.rpm.
#   deb: $1 = "remove" | "upgrade" | "deconfigure" | "failed-upgrade"
#   rpm: $1 = instances left after the operation (0 = removal, 1+ = upgrade)
set -eu

removing=0
case "${1:-}" in
  remove|deconfigure|0) removing=1 ;;
esac

if [ "$removing" -eq 1 ] && [ -d /run/systemd/system ]; then
  systemctl stop postern-hub.service >/dev/null 2>&1 || true
  systemctl disable postern-hub.service >/dev/null 2>&1 || true
fi
exit 0
