#!/usr/bin/env python3
"""Compare a process-level optimisation switch with alternating process order."""
import argparse
import csv
import os
import pathlib
import re
import statistics
import subprocess

p = argparse.ArgumentParser()
p.add_argument("binary")
p.add_argument("output")
p.add_argument("--flag", action="append")
p.add_argument("--baseline-binary")
p.add_argument("--engines")
p.add_argument("--bench", default="^Benchmark(Mandelbrot|NBody|PartialSums|SpectralNorm)$")
p.add_argument("--rounds", type=int, default=5)
p.add_argument("--benchtime", default="3x")
a = p.parse_args()
flags = a.flag or ["JSWANI_NUMERIC_BLOCKS"]
engine_list = a.engines or ("jswani,quickjs" if a.baseline_binary else "jswani")
out = pathlib.Path(a.output).resolve()
out.mkdir(parents=True, exist_ok=True)
cwd = pathlib.Path(__file__).resolve().parents[2] / "compare"
env = dict(os.environ, GOMAXPROCS="1", JSWANI_STAGE_E="0")
samples = {}
for i in range(1, a.rounds + 1):
    for mode in ([0, 1] if i % 2 else [1, 0]):
        name = f"pair-{i}-{'on' if mode else 'off'}.txt"
        print(name, flush=True)
        binary = a.baseline_binary if mode == 0 and a.baseline_binary else a.binary
        engines = engine_list.split(",")
        if i % 2 == 0:
            engines.reverse()
        result = subprocess.run([binary, "-test.run=^$", f"-test.bench={a.bench}",
                                 f"-test.benchtime={a.benchtime}", "-test.benchmem",
                                 "-test.timeout=30m", "-bench-engines=" + ",".join(engines)],
                                cwd=cwd, env=dict(env, **{flag: str(mode) for flag in flags}),
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        (out / name).write_text(result.stdout)
        result.check_returncode()
        for n, ns, size, allocs in re.findall(r"^(Benchmark\S+)\s+\d+\s+([\d.]+) ns/op\s+(\d+) B/op\s+(\d+) allocs/op", result.stdout, re.M):
            samples[n, i, mode] = (float(ns), int(size), int(allocs))
with (out / "summary.csv").open("w") as f:
    w = csv.writer(f, lineterminator="\n")
    w.writerow(["benchmark", "off_ms", "on_ms", "paired_percent", "faster_pairs", "off_bytes", "on_bytes", "off_allocs", "on_allocs"])
    for name in sorted({k[0] for k in samples}):
        off = [samples[name, i, 0] for i in range(1, a.rounds+1)]
        on = [samples[name, i, 1] for i in range(1, a.rounds+1)]
        differences = [(y[0]/x[0]-1)*100 for x, y in zip(off, on)]
        row = [name, statistics.median(x[0] for x in off)/1e6,
               statistics.median(x[0] for x in on)/1e6, statistics.median(differences),
               sum(x < 0 for x in differences)]
        row.extend(statistics.median(x[index] for x in side) for index in [1, 2] for side in [off, on])
        w.writerow(row)
        print(row, flush=True)
