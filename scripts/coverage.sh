#!/usr/bin/env bash
# Runs all offline tests (unit + BDD) with coverage across every package and
# fails unless every statement is covered. Usage: scripts/coverage.sh [min%]
set -euo pipefail
min="${1:-100}"
go test -count=1 -coverpkg=./... -coverprofile=coverage.out ./...
# A block appears once per test package; it is covered if any package hit it.
awk -v min="$min" '
  NR == 1 { next }
  {
    blk = $1; stmts[blk] = $2
    if (!(blk in hits) || $3 > hits[blk]) hits[blk] = $3
  }
  END {
    for (b in stmts) { total += stmts[b]; if (hits[b] > 0) covered += stmts[b]; else missed[b] = 1 }
    pct = total ? 100 * covered / total : 0
    printf "coverage: %.1f%% of statements (%d/%d)\n", pct, covered, total
    for (b in missed) print "  not covered: " b
    if (pct + 1e-9 < min) { printf "coverage below %s%%\n", min; exit 1 }
  }' coverage.out
