#!/bin/sh
# Builds the .deb and .rpm packages of a release from the binaries that
# `make release` left in bin/release, and the apt and dnf repositories serving
# them together with every release published before, into bin/repo.
# scripts/upload-repo.sh puts that online.
#
# ATOLL_SIGNING_KEY changes the signing key, which stays in the local GnuPG
# keyring. BINARIES, VERSION, OUT and REPO_URL change where the binaries are
# read, their version, where the result goes and the address the repositories
# are served at, for trying this out with builds that are not releases.
# Needs Docker, for apt-ftparchive and createrepo_c.
set -eu
cd "$(dirname "$0")/.."

key=${ATOLL_SIGNING_KEY:-DC35C3B1C2419FBA0AD4CDFB86B5E4AA487C8DF3}
binaries=${BINARIES:-bin/release}
out=${OUT:-bin/repo}
url=${REPO_URL:-https://releases.atoll.land}
version=$(BINARIES=$binaries scripts/release-version.sh)
nfpm="go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
chmod 700 "$tmp"
gpg --export "$key" >"$tmp/public.gpg"
# nfpm signs the .rpm packages itself, from a file.
gpg --armor --export-secret-keys "$key" >"$tmp/key.asc"
sign() { gpg --batch --yes --local-user "$key" --digest-algo SHA512 "$@"; }
fail() {
	echo "$*" >&2
	exit 1
}

rm -rf "$out"
mkdir -p "$out/apt/pool/main/a/atoll" "$out/rpm/packages" "$out/published/rpm/repodata"

# The indexes published so far, checked against the signing key, so that the
# new ones keep listing earlier releases and nothing slipped into the bucket
# gets signed. The packages themselves stay in the bucket.
fetch() {
	status=$(curl -sS -o "$2" -w '%{http_code}' "$url/$1") || fail "could not read $url/$1"
	[ "$status" = 200 ] || [ "${3:-}" = optional ] || fail "could not read $url/$1: $status"
}
sha256() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
fetch apt/dists/stable/Release "$tmp/Release" optional
if [ "$status" = 200 ]; then
	fetch apt/dists/stable/Release.gpg "$tmp/Release.gpg"
	gpgv --keyring "$tmp/public.gpg" "$tmp/Release.gpg" "$tmp/Release" 2>/dev/null ||
		fail "$url/apt is not signed by $key"
	for arch in amd64 arm64; do
		file=$out/published/Packages-$arch
		fetch "apt/dists/stable/main/binary-$arch/Packages" "$file"
		want=$(awk -v f="main/binary-$arch/Packages" '/^SHA256:/ { s = 1; next } /^[^ ]/ { s = 0 } s && $3 == f { print $1 }' "$tmp/Release")
		[ -n "$want" ] && [ "$want" = "$(sha256 "$file")" ] || fail "$url/apt: Packages for $arch does not match Release"
		! grep -qx "Version: $version" "$file" || fail "$version is published already"
	done

	repodata=$out/published/rpm/repodata
	fetch rpm/repodata/repomd.xml "$repodata/repomd.xml"
	fetch rpm/repodata/repomd.xml.asc "$tmp/repomd.xml.asc"
	gpgv --keyring "$tmp/public.gpg" "$tmp/repomd.xml.asc" "$repodata/repomd.xml" 2>/dev/null ||
		fail "$url/rpm is not signed by $key"
	for type in primary filelists other; do
		# The <checksum> and <location> of each <data> in repomd.xml, as
		# createrepo_c writes it: one element per line.
		set -- $(awk -v t="$type" '
			/<data type="/ { split($0, a, "\""); data = a[2] }
			data == t && /<checksum / { sub(/.*<checksum[^>]*>/, ""); sub(/<.*/, ""); sum = $0 }
			data == t && /<location / { sub(/.*href="/, ""); sub(/".*/, ""); href = $0 }
			END { print sum, href }' "$repodata/repomd.xml")
		[ $# = 2 ] || fail "$url/rpm: no $type in repomd.xml"
		fetch "rpm/$2" "$out/published/rpm/$2"
		[ "$1" = "$(sha256 "$out/published/rpm/$2")" ] || fail "$url/rpm: $2 does not match repomd.xml"
	done
else
	[ "$status" = 404 ] || fail "could not read $url/apt/dists/stable/Release: $status"
	echo "Nothing published at $url yet: the repositories will hold $version alone."
	rm -rf "$out/published/rpm"
fi

for arch in amd64 arm64; do
	# nfpm expands variables in some fields only.
	sed -e "s|\${ARCH}|$arch|g" -e "s|\${VERSION}|$version|g" -e "s|\${BINARIES}|$binaries|g" \
		-e "s|\${RPM_KEY_FILE}|$tmp/key.asc|g" -e "s|\${SERVICE}|$tmp/atoll.service|g" packaging/nfpm.yaml >"$tmp/nfpm.yaml"
	sed "s|\${MANAGED_BY}|apt|" packaging/atoll.service >"$tmp/atoll.service"
	$nfpm package --config "$tmp/nfpm.yaml" --packager deb --target "$out/apt/pool/main/a/atoll/"
	sed "s|\${MANAGED_BY}|dnf|" packaging/atoll.service >"$tmp/atoll.service"
	$nfpm package --config "$tmp/nfpm.yaml" --packager rpm --target "$out/rpm/packages/"
done

# gzip-compressed metadata, since createrepo_c's default zstd is newer than
# the dnf of RHEL 8 and its rebuilds.
docker run --rm -v "$(cd "$out" && pwd):/repo" debian:trixie-slim sh -euc '
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq
	apt-get install -qq -y --no-install-recommends apt-utils createrepo-c rpm-common >/dev/null
	cd /repo/apt
	for arch in amd64 arm64; do
		mkdir -p dists/stable/main/binary-$arch
		{
			[ ! -f /repo/published/Packages-$arch ] || cat /repo/published/Packages-$arch
			apt-ftparchive --arch $arch packages pool
		} >dists/stable/main/binary-$arch/Packages
		gzip -9kn dists/stable/main/binary-$arch/Packages
	done
	apt-ftparchive \
		-o APT::FTPArchive::Release::Origin=Atoll \
		-o APT::FTPArchive::Release::Label=Atoll \
		-o APT::FTPArchive::Release::Suite=stable \
		-o APT::FTPArchive::Release::Codename=stable \
		-o "APT::FTPArchive::Release::Architectures=amd64 arm64" \
		-o APT::FTPArchive::Release::Components=main \
		release dists/stable >/tmp/Release
	mv /tmp/Release dists/stable/Release
	createrepo_c --quiet --no-database --general-compress-type=gz /repo/rpm
	if [ -d /repo/published/rpm ]; then
		mergerepo_c --all --omit-baseurl --no-database --compress-type=gz \
			--repo /repo/published/rpm --repo /repo/rpm --outputdir /tmp/merged >/dev/null
		rm -rf /repo/rpm/repodata
		mv /tmp/merged/repodata /repo/rpm/repodata
	fi
'
rm -rf "$out/published"

sign --clearsign --output "$out/apt/dists/stable/InRelease" "$out/apt/dists/stable/Release"
sign --detach-sign --armor --output "$out/apt/dists/stable/Release.gpg" "$out/apt/dists/stable/Release"
sign --detach-sign --armor --output "$out/rpm/repodata/repomd.xml.asc" "$out/rpm/repodata/repomd.xml"
gpg --armor --export-options export-minimal --export "$key" >"$out/atoll.asc"

# Getting Started gives the apt source as a line to write; the dnf one is a
# file to download, the same for dnf 4 and 5.
cat >"$out/rpm/atoll.repo" <<EOF
[atoll]
name=Atoll
baseurl=$url/rpm
gpgcheck=1
repo_gpgcheck=1
gpgkey=$url/atoll.asc
EOF

echo "Atoll $version: packages and repositories in $out"
