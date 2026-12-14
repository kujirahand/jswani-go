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
	GOMAXPROCS=1 "$1" -test.run '^$' -test.bench "$regex" -test.benchtime 1x -test.count 1 > "$2"
}

# ns/op per benchmark from one run's output: "BenchmarkX-1  1  12345 ns/op"
ns_of() { # $1 = out-file, $2 = benchmark name
	awk -v name="$2" '$1 == name { for (i = 2; i < NF; i++) if ($i == "ns/op") print $(i-1) }' "$1"
}

bench_names() { # $1 = out-file
	awk '$1 ~ /^Benchmark/ && $0 ~ /ns\/op/ { print $1 }' "$1" | sort -u
}

export LC_ALL=C
[[ $rounds =~ ^[1-9][0-9]*$ ]] || { echo "Expected positive rounds" >&2; exit 1; }
for ((r = 0; r < rounds; r++)); do
	if ((r % 2 == 0)); then order="base new"; else order="new base"; fi
	for side in $order; do
		run_one "$tmp/$side.test" "$tmp/$side.$r.out"
	done
	bench_names "$tmp/base.$r.out" > "$tmp/names.$r"
	bench_names "$tmp/new.$r.out" > "$tmp/new.names"
	if [[ ! -s "$tmp/names.0" ]] || ! cmp -s "$tmp/names.0" "$tmp/names.$r" || ! cmp -s "$tmp/names.0" "$tmp/new.names"; then
		echo "Empty or inconsistent benchmark selection" >&2
		exit 1
	fi
	while IFS= read -r name; do
		b=$(ns_of "$tmp/base.$r.out" "$name")
		n=$(ns_of "$tmp/new.$r.out" "$name")
		awk -v name="$name" -v b="$b" -v n="$n" 'BEGIN {
			if (b+0 <= 0 || n+0 <= 0) exit 1
			printf "%s %.17g\n", name, n / b
		}' >> "$tmp/ratios"
	done < "$tmp/names.0"
	echo "round $((r + 1))/$rounds done" >&2
done

echo "# A/B rounds: base=$base_dir new=$new_dir regex=$regex rounds=$rounds"
echo "# ratio = new/base per round; <1 means the new tree is faster"
while IFS= read -r name; do
	awk -v name="$name" '$1 == name {print $2}' "$tmp/ratios" | sort -g | awk -v name="$name" '
		{ v[NR] = $1 }
		END {
			m = (v[int((NR+1)/2)] + v[int((NR+2)/2)]) / 2
			printf "%-40s median %.4f  min %.4f  max %.4f  (n=%d)\n", name, m, v[1], v[NR], NR
		}'
done < "$tmp/names.0"
