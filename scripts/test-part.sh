#!/usr/bin/env bash
# Distribute the slow Git tests in discovery order. Include each top-level
# test once, with all its subtests, even when platforms list different tests.
set -euo pipefail
tests=$(go test -count=1 -list '^(Test|Fuzz|Example)' ./internal/hangar |
  awk -v part="$1" -v total="$2" '/^(Test|Fuzz|Example)/ && n++ % total == part {print $1}' |
  paste -sd '|' -)
test -n "$tests"
go test -count=1 -timeout 30m -run "^($tests)$" ./internal/hangar
