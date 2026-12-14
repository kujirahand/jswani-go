#!/usr/bin/env bash
# ab-rounds.sh — alternating-rounds A/B benchmark for the benchmarks package.
#
# A single `go test -bench` run on a shared or virtualised machine can be
# off by a factor of two or more (see docs/benchmark-method.md). This
# script builds the benchmark test binary from two source trees first,
# then runs them in alternating rounds with the order rotating every
# round, and reports the median of the per-round ratios per benchmark.
#
# Usage:
#   ab-rounds.sh <base-dir> <new-dir> <bench-regex> [rounds]
#
# Example:
#   ab-rounds.sh ~/jswani-base ~/jswani-new 'BenchmarkNSieve|BenchmarkFannkuch' 9
#
# Passing the same directory twice measures the noise floor: the median
# ratio should come out at ~1.00, and its spread tells you how large a
# real effect must be before this machine can see it.
#
# Each run uses -benchtime 1x and GOMAXPROCS=1 so a round is one whole
# benchmark programme execution, matching the opcount build's unit.
set -euo pipefail

base_dir=${1:?usage: ab-rounds.sh <base-dir> <new-dir> <bench-regex> [rounds]}
new_dir=${2:?usage: ab-rounds.sh <base-dir> <new-dir> <bench-regex> [rounds]}
regex=${3:?usage: ab-rounds.sh <base-dir> <new-dir> <bench-regex> [rounds]}
rounds=${4:-9}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

(cd "$base_dir" && go test -c -o "$tmp/base.test" ./benchmarks)
(cd "$new_dir" && go test -c -o "$tmp/new.test" ./benchmarks)

run_one() { # $1 = binary, $2 = out-file
	GOMAXPROCS=1 "$1" -test.run '^$' -test.bench "$regex" -test.benchtime 1x -test.count 1 > "$2" 2>/dev/null
}

# ns/op per benchmark from one run's output: "BenchmarkX-1  1  12345 ns/op"
ns_of() { # $1 = out-file, $2 = benchmark name
	awk -v name="$2" '$1 == name { for (i = 2; i < NF; i++) if ($i == "ns/op") print $(i-1) }' "$1"
}

bench_names() { # $1 = out-file
	awk '$1 ~ /^Benchmark/ && $0 ~ /ns\/op/ { print $1 }' "$1" | sort -u
}

declare -A ratios
for ((r = 0; r < rounds; r++)); do
	if ((r % 2 == 0)); then order="base new"; else order="new base"; fi
	for side in $order; do
		run_one "$tmp/$side.test" "$tmp/$side.$r.out"
	done
	for name in $(bench_names "$tmp/base.$r.out"); do
		b=$(ns_of "$tmp/base.$r.out" "$name")
		n=$(ns_of "$tmp/new.$r.out" "$name")
		if [[ -n "$b" && -n "$n" && "$b" != 0 ]]; then
			ratio=$(awk -v b="$b" -v n="$n" 'BEGIN { printf "%.4f", n / b }')
			ratios[$name]="${ratios[$name]:-} $ratio"
		fi
	done
	echo "round $((r + 1))/$rounds done" >&2
done

echo "# A/B rounds: base=$base_dir new=$new_dir regex=$regex rounds=$rounds"
echo "# ratio = new/base per round; <1 means the new tree is faster"
for name in "${!ratios[@]}"; do
	read -ra vals <<< "${ratios[$name]}"
	sorted=$(printf '%s\n' "${vals[@]}" | sort -n)
	count=${#vals[@]}
	median=$(echo "$sorted" | awk -v c="$count" 'NR == int((c + 1) / 2) { print }')
	min=$(echo "$sorted" | head -1)
	max=$(echo "$sorted" | tail -1)
	printf '%-40s median %s  min %s  max %s  (n=%d)\n' "$name" "$median" "$min" "$max" "$count"
done | sort
