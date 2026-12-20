#!/bin/sh
# Puts the repositories that scripts/packages.sh built in bin/repo online, in
# the R2 bucket atoll-releases behind releases.atoll.land. Packages go first and
# the signed indexes last, so that an index never names a file not there yet;
# a client updating within the minute it takes may still see the new Packages
# with the old Release, and succeeds when it tries again. Nothing is deleted.
#
# Needs wrangler signed in, with CLOUDFLARE_ACCOUNT_ID set to the account of the
# bucket. --local writes to wrangler's local storage instead, to try it out.
set -eu
cd "$(dirname "$0")/.."

: "${CLOUDFLARE_ACCOUNT_ID:?set it to the account of the atoll-releases bucket}"
out=${OUT:-bin/repo}
where=--remote
[ "${1:-}" = --local ] && where=--local

put() {
	echo "$1"
	wrangler r2 object put "atoll-releases/$1" --file "$1" $where \
		--content-type "$2" --cache-control "$3" >/dev/null
}
forever="public, max-age=31536000, immutable"

cd "$out"
for f in apt/pool/main/a/atoll/*.deb; do put "$f" application/vnd.debian.binary-package "$forever"; done
for f in rpm/packages/*.rpm; do put "$f" application/x-rpm "$forever"; done
# createrepo_c names these after their hashes.
for f in rpm/repodata/*.xml.gz; do put "$f" application/gzip "$forever"; done
for f in apt/dists/stable/main/binary-*/Packages; do
	put "$f" text/plain no-cache
	put "$f.gz" application/gzip no-cache
done
put apt/dists/stable/Release text/plain no-cache
put apt/dists/stable/Release.gpg application/pgp-signature no-cache
put apt/dists/stable/InRelease text/plain no-cache
put rpm/repodata/repomd.xml application/xml no-cache
put rpm/repodata/repomd.xml.asc application/pgp-signature no-cache
put atoll.asc application/pgp-keys no-cache
put rpm/atoll.repo text/plain no-cache
