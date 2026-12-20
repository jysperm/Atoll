#!/bin/sh
# Stops the service when the package is removed, not when it is upgraded.
set -e
[ -d /run/systemd/system ] || exit 0
case "$1" in
	remove | 0) systemctl disable --now atoll.service || true ;;
esac
exit 0
