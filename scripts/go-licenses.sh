#!/bin/sh
set -eu

go_root=$(go env GOROOT)
go_license=$go_root/LICENSE
if [ ! -f "$go_license" ]; then
	go_license=$go_root/../LICENSE
fi

dependencies=$(go list -buildvcs=false -deps -f '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}}{{"\t"}}{{.Module.Version}}{{"\t"}}{{.Module.Dir}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/atoll)

printf '# Atoll, Go and bundled backend licenses\n\n## Atoll\n\n'
printf 'Atoll is licensed under the MPL-2.0.\n'
printf 'Source code: https://github.com/jysperm/Atoll\n\n'
cat LICENSE
printf '\n## Go %s\n\n' "$(go env GOVERSION)"
cat "$go_license"
printf '\n## rembed (modified by Atoll)\n\n'
cat internal/rembed/LICENSE

directories=$(printf '%s\n' "$dependencies" | awk -F '\t' 'NF == 4 {
	module = $1 " " $2
	root = $3
	dir = $4
	print module "\t" root
	while (index(dir, root "/") == 1) {
		print module substr(dir, length(root) + 1) "\t" dir
		sub("/[^/]+$", "", dir)
	}
}')
printf '%s\n' "$directories" | LC_ALL=C sort -u | while IFS="$(printf '\t')" read -r component directory; do
	for notice in "$directory"/LICENSE* "$directory"/LICENCE* "$directory"/COPYING* "$directory"/NOTICE*; do
		if [ -f "$notice" ]; then
			printf '\n## %s (%s)\n\n' "$component" "${notice##*/}"
			cat "$notice"
			printf '\n'
		fi
	done
done

psl=$(go list -buildvcs=false -deps -f '{{if eq .ImportPath "golang.org/x/net/publicsuffix"}}{{.Dir}}{{end}}' ./cmd/atoll | awk 'NF')
if [ -n "$psl" ]; then
	revision=$(sed -n 's/^const version = ".*git revision \([0-9a-f]\{40\}\) .*/\1/p' "$psl/table.go")
	if [ -z "$revision" ]; then
		printf 'Could not identify the Public Suffix List revision.\n' >&2
		exit 1
	fi
	printf '\n## Public Suffix List\n\n'
	printf 'The data embedded by golang.org/x/net/publicsuffix is licensed under the MPL-2.0.\n'
	printf 'License: https://www.mozilla.org/MPL/2.0/\n'
	printf 'Corresponding source data: https://raw.githubusercontent.com/publicsuffix/list/%s/public_suffix_list.dat\n' "$revision"
fi
