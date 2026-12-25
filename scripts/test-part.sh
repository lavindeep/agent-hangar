#!/usr/bin/env bash
# Run one job's share of the slow Git tests. Deal them out in discovery order by
# repeating the list of parts, so each top-level test runs once with all its
# subtests, even when platforms list different tests. A part named twice in the
# list gets twice the share.
# Usage: test-part.sh <part> <number of jobs> <parts...>
set -euo pipefail
part=$1 jobs=$2
shift 2
# A part without a job would silently drop its tests. The "other" job always runs,
# even when it takes none of these.
named=$(printf '%s\n' other "$@" | sort -u | wc -l)
test "$named" -eq "$jobs" || { echo "The parts need $named jobs, but $jobs run." >&2; exit 1; }
tests=$(go test -count=1 -list '^(Test|Fuzz|Example)' ./internal/hangar |
  awk -v part="$part" -v deal="$*" 'BEGIN {total = split(deal, parts, " ")}
    /^(Test|Fuzz|Example)/ && parts[n++ % total + 1] == part {print $1}' |
  paste -sd '|' -)
test -n "$tests"
go test -count=1 -timeout 30m -run "^($tests)$" ./internal/hangar
