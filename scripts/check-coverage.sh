#!/bin/sh
# NFR-10: line coverage of at least 90% for the domain and service packages.
set -eu
minimum=90
for dir in internal/domain internal/service; do
	if [ ! -d "$dir" ]; then
		echo "skip $dir: not created yet"
		continue
	fi
	profile=$(mktemp)
	go test -coverprofile="$profile" "./$dir/..."
	total=$(go tool cover -func="$profile" | awk '/^total:/ { sub("%", "", $3); print $3 }')
	rm -f "$profile"
	echo "$dir: $total%"
	awk -v t="$total" -v m="$minimum" 'BEGIN { exit !(t >= m) }' || {
		echo "coverage of $dir is below $minimum%" >&2
		exit 1
	}
done
