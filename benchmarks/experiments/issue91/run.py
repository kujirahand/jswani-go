#!/usr/bin/env python3
"""Run the pinned comparison binary serially with alternating engine/mode order."""
import argparse
import os
import pathlib
import subprocess

p = argparse.ArgumentParser()
p.add_argument("binary")
p.add_argument("output")
p.add_argument("--rounds", type=int, default=5)
p.add_argument("--benchtime", default="3x")
a = p.parse_args()
out = pathlib.Path(a.output)
out.mkdir(parents=True, exist_ok=True)
cwd = pathlib.Path(__file__).resolve().parents[2] / "compare"
env = dict(os.environ, GOMAXPROCS="1", JSWANI_STAGE_E="0")
names = "BinaryTrees FannkuchRedux Mandelbrot NBody NSieve PartialSums Recursive SpectralNorm StringConcat StringOps StringRegexp ObjectAccess Sorting ArrayOps StringLarge JSON Closure MapSet AsyncPromise".split()
bench = "^Benchmark(" + "|".join(names) + ")$"
with (out / "smoke.txt").open("w") as f:
    subprocess.run([a.binary, "-test.run=^TestCompareProgramsRun$", "-test.v"],
                   cwd=cwd, env=env, stdout=f, stderr=subprocess.STDOUT, check=True)
for i in range(a.rounds):
    for mode in ([0, 1] if i % 2 == 0 else [1, 0]):
        engines = ("jswani,goja,quickjs" if i % 2 == 0 else "quickjs,goja,jswani") if mode == 0 else "jswani"
        name = f"round-{i+1}-stage-{mode}.txt"
        print(name, engines, flush=True)
        with (out / name).open("w") as f:
            subprocess.run([a.binary, "-test.run=^$", f"-test.bench={bench}",
                            f"-test.benchtime={a.benchtime}", "-test.benchmem",
                            "-test.timeout=30m", f"-bench-engines={engines}"],
                           cwd=cwd, env=dict(env, JSWANI_STAGE_E=str(mode)),
                           stdout=f, stderr=subprocess.STDOUT, check=True)
