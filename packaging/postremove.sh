#!/bin/sh
# The data in /var/lib/atoll stays, even on a purge: it is the owner's identity
# and everything they published.
set -e
[ -d /run/systemd/system ] || exit 0
case "$1" in
	remove | purge | 0) systemctl daemon-reload ;;
esac
exit 0
