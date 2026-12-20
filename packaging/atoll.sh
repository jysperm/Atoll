#!/bin/sh
# The atoll command of the packages. The commands an owner runs on the server,
# such as `sudo atoll setup-link`, run as the service does: with its settings
# from /etc/default/atoll, its data in /var/lib/atoll, and as its user, so that
# what they write stays the service's.
binary=/usr/lib/atoll/atoll
case ${1:-} in
	setup-link | rotate-key | mcp)
		if [ "$(id -u)" = 0 ] && [ -d /run/systemd/system ]; then
			exec systemd-run --quiet --wait --pipe --collect \
				--property=User=atoll --property=DynamicUser=yes --property=StateDirectory=atoll \
				--setenv=ATOLL_DATA=/var/lib/atoll --property=EnvironmentFile=/etc/default/atoll \
				"$binary" "$@"
		fi
		;;
esac
exec "$binary" "$@"
