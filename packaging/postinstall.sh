#!/bin/sh
# A first install leaves the service off, since it needs a domain first, and
# says so. An upgrade restarts it if it is running, so the new version takes
# over. The first argument is "configure" for a .deb, with the old version
# after it on an upgrade, and the number of installed versions for an .rpm.
set -e
if { [ "$1" = configure ] && [ -z "$2" ]; } || [ "$1" = 1 ]; then
	cat <<'EOF'

Atoll is installed. Set your domain in /etc/default/atoll, then start it:
  sudo systemctl enable --now atoll
More on https://atoll.land/docs/getting-started

EOF
fi
[ -d /run/systemd/system ] || exit 0
systemctl daemon-reload
case "$1" in
	configure) [ -z "$2" ] || systemctl try-restart atoll.service ;;
	[2-9]) systemctl try-restart atoll.service ;;
esac
exit 0
