#!/bin/sh
# Prints the version of the Linux binaries in $BINARIES (bin/release by
# default), refusing any that is not a release, such as a pseudo-version or one
# marked +dirty. $VERSION, when set, is printed instead, for trying the release
# scripts with other builds.
set -eu
cd "$(dirname "$0")/.."

if [ -n "${VERSION:-}" ]; then
	echo "$VERSION"
	exit 0
fi
binaries=${BINARIES:-bin/release}
version() { go version -m "$binaries/atoll-linux-$1" | awk '$1 == "mod" { print $3 }'; }
amd64=$(version amd64)
arm64=$(version arm64)
if [ "$amd64" != "$arm64" ]; then
	echo "the binaries differ in version: $amd64 and $arm64" >&2
	exit 1
fi
case ${amd64#v} in
	"" | *[!0-9.]* | .* | *. | *..*)
		echo "not a release: $amd64" >&2
		exit 1
		;;
esac
echo "${amd64#v}"
