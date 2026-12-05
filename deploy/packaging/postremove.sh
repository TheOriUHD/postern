#!/bin/sh
# nfpm postremove for the postern-hub .deb/.rpm.
#   deb: $1 = "remove" | "purge" | "upgrade" | "failed-upgrade" | "abort-install" | ...
#   rpm: $1 = instances left after the operation (0 = removal, 1+ = upgrade)
#
# Mail data and the master key are NEVER deleted automatically, not even on purge.
set -eu

if [ -d /run/systemd/system ]; then
  systemctl daemon-reload >/dev/null 2>&1 || true
fi

case "${1:-}" in
  remove|purge|0)
    cat <<'EOF'

Postern Hub was removed. Your data was kept:
  /var/lib/postern        database, encrypted mail cache, backups
  /var/lib/postern-key    master key (needed to read the data)
Delete both directories (and the "postern" user) yourself if you no longer need them.

EOF
    ;;
esac
exit 0
