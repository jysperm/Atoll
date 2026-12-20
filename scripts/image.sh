#!/bin/sh
# Builds the Docker image of a release from the binaries that `make release`
# left in bin/release, for amd64 and arm64, and with --push publishes it to
# Docker Hub as jysperm/atoll, tagged with the version, its minor version and
# latest. Without --push it only builds, and loads the image for this machine
# as atoll:test. BINARIES and VERSION work as in scripts/packages.sh.
set -eu
cd "$(dirname "$0")/.."

binaries=${BINARIES:-bin/release}
version=$(BINARIES=$binaries scripts/release-version.sh)
build="docker buildx build --file packaging/Dockerfile --build-arg VERSION=$version"

if [ "${1:-}" = --push ]; then
	minor=${version%.*}
	# Docker's default builder cannot build for two platforms at once.
	docker buildx inspect atoll >/dev/null 2>&1 || docker buildx create --name atoll --driver docker-container >/dev/null
	# No provenance attestation, which Docker Hub lists as an unknown platform.
	$build --builder atoll --platform linux/amd64,linux/arm64 --provenance=false \
		--tag "jysperm/atoll:$version" --tag "jysperm/atoll:$minor" --tag jysperm/atoll:latest \
		--push "$binaries"
else
	$build --load --tag atoll:test "$binaries"
fi
