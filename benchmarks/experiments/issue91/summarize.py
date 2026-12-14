#!/usr/bin/env python3
"""Summarize Go benchmark logs; retain all samples and median/range statistics."""
import argparse
import csv
import json
import math
import pathlib
import re
import statistics as s

p = argparse.ArgumentParser()
p.add_argument("directory")
a = p.parse_args()
directory = pathlib.Path(a.directory)
pattern = re.compile(r"^(Benchmark\S+?)(?:-\d+)?\s+\d+\s+([\d.]+) ns/op\s+(\d+) B/op\s+(\d+) allocs/op", re.M)
samples = []
for path in sorted(directory.glob("*.txt")):
    if not path.read_text().rstrip().endswith("PASS"):
        continue
    for name, ns, size, allocs in pattern.findall(path.read_text()):
        samples.append(dict(file=path.name, benchmark=name, ns=float(ns), bytes=int(size), allocs=int(allocs)))
with (directory / "samples.csv").open("w") as f:
    w = csv.DictWriter(f, fieldnames=["file", "benchmark", "ns", "bytes", "allocs"], lineterminator="\n")
    w.writeheader()
    w.writerows(samples)
groups = {}
for row in samples:
    match = re.match(r"round-\d+-stage-(\d).txt", row["file"])
    group = "stage-" + match[1] if match else re.sub(r"-\d+\.txt$", "", row["file"])
    groups.setdefault((group, row["benchmark"]), []).append(row)
rows = []
for (group, name), values in sorted(groups.items()):
    times = [x["ns"] / 1e6 for x in values]
    rows.append(dict(group=group, benchmark=name, n=len(values), ms=s.median(times),
                     min_ms=min(times), max_ms=max(times),
                     bytes=s.median(x["bytes"] for x in values), allocs=s.median(x["allocs"] for x in values)))
with (directory / "medians.csv").open("w") as f:
    w = csv.DictWriter(f, fieldnames=list(rows[0]), lineterminator="\n")
    w.writeheader()
    w.writerows(rows)
base = {r["benchmark"]: r for r in rows if r["group"] == "stage-0"}
on = {r["benchmark"]: r for r in rows if r["group"] == "stage-1"}
names = [name.removesuffix("/jswani") for name in base if name.endswith("/jswani")]
if names:
    sums = {e: sum(base[n + "/" + e]["ms"] for n in names) for e in ["jswani", "goja", "quickjs"]}
    print(json.dumps(dict(sums_ms=sums, ratio=sums["jswani"] / sums["quickjs"],
                          geometric_ratio=math.exp(s.mean(math.log(base[n+"/jswani"]["ms"] / base[n+"/quickjs"]["ms"]) for n in names))), indent=2))
    print("| Benchmark | jswani ms | goja ms | go-quickjs ms | jswani / quickjs | gap ms | Stage E paired median % |")
    print("|---|---:|---:|---:|---:|---:|---:|")
    for n in sorted(names, key=lambda n: base[n+"/jswani"]["ms"] - base[n+"/quickjs"]["ms"], reverse=True):
        j, g, q = (base[n+"/"+e]["ms"] for e in ["jswani", "goja", "quickjs"])
        pairs = []
        for i in range(1, 100):
            pair = [next((r["ns"] for r in samples if r["file"] == f"round-{i}-stage-{m}.txt" and r["benchmark"] == n+"/jswani"), None) for m in [0, 1]]
            if all(x is not None for x in pair):
                pairs.append((pair[1]/pair[0]-1)*100)
        delta = f"{s.median(pairs):+.2f}" if pairs else ""
        print(f'| {n.removeprefix("Benchmark")} | {j:.2f} | {g:.2f} | {q:.2f} | {j/q:.2f} | {j-q:.2f} | {delta} |')
