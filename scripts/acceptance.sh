#!/usr/bin/env bash
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
log_dir="$(mktemp -d)"
trap 'rm -rf "$log_dir"' EXIT
results=()
failed=0

run_step() {
  local name="$1"
  shift
  local logfile="$log_dir/${name//[^a-zA-Z0-9]/_}.log"
  printf '\n==> %s\n' "$name"
  if (cd "$root" && "$@") >"$logfile" 2>&1; then
    printf 'PASS  %s\n' "$name"
    results+=("PASS  $name")
    cat "$logfile"
  else
    local status=$?
    printf 'FAIL  %s (exit %s)\n' "$name" "$status"
    results+=("FAIL  $name (exit $status)")
    cat "$logfile"
    failed=1
  fi
}

run_step 'go vet ./...' go vet ./...
run_step 'go test ./...' go test ./...
run_step 'npm test' npm --prefix web test
run_step 'npm run build' npm --prefix web run build
run_step 'Playwright E2E' npm --prefix web run test:e2e

printf '\n==> Performance benchmark (2 CPU workers, 1 GiB Go memory limit)\n'
perf_log="$log_dir/perf.log"
perf_report="$log_dir/perf-report.json"
if command -v taskset >/dev/null 2>&1; then
  printf '  CPU affinity: taskset -c 0,1\n'
  perf_cmd=(taskset -c 0,1 env GOMAXPROCS=2 GOMEMLIMIT=1GiB go run ./scripts/perf -output "$perf_report")
else
  printf '  CPU affinity: taskset unavailable; running without explicit CPU affinity\n'
  perf_cmd=(env GOMAXPROCS=2 GOMEMLIMIT=1GiB go run ./scripts/perf -output "$perf_report")
fi
if (cd "$root" && "${perf_cmd[@]}") >"$perf_log" 2>&1; then
  printf 'PASS  performance benchmark\n'
  results+=("PASS  performance benchmark")
  node - "$perf_report" <<'NODE'
const fs = require('node:fs')
const report = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'))
for (const [name, metric] of Object.entries(report.metrics)) {
  const value = metric.p95_ms === undefined ? `${metric.value_mib} MiB` : `${metric.p95_ms.toFixed(2)} ms P95`
  console.log(`  ${name}: ${value}; threshold ${metric.threshold} ${metric.unit}; errors ${metric.errors}`)
}
console.log(`  environment: ${report.cpu_affinity}; cgroup CPU ${report.cpu_quota}; memory limit ${report.memory_limit_mib} MiB`)
NODE
  cat "$perf_log"
else
  status=$?
  printf 'FAIL  performance benchmark (exit %s)\n' "$status"
  results+=("FAIL  performance benchmark (exit $status)")
  cat "$perf_log"
  failed=1
fi

printf '\nAcceptance summary\n'
for result in "${results[@]}"; do printf '%s\n' "$result"; done
if (( failed )); then
  printf 'Acceptance failed; see the first FAIL entry above.\n' >&2
  exit 1
fi
printf 'All local acceptance suites passed.\n'
