#!/usr/bin/env python3
"""Verify production optimisations, then measure them without concurrent tests."""
import argparse
import collections
import hashlib
import json
import os
import pathlib
import subprocess
import tempfile

p=argparse.ArgumentParser()
p.add_argument("binary")
p.add_argument("baseline")
p.add_argument("output")
p.add_argument("--resume-validation",action="store_true")
a=p.parse_args()
root=pathlib.Path(__file__).resolve().parents[3]
out=pathlib.Path(a.output).resolve();out.mkdir(parents=True,exist_ok=True)
env=dict(os.environ,GOMAXPROCS="1",JSWANI_STAGE_E="0",JSWANI_NUMERIC_BLOCKS="1",JSWANI_PROPERTY_ADDS="1")

def command(args,name,cwd=root,extra=None):
    print(name,flush=True)
    with (out/name).open("w") as f:
        subprocess.run(args,cwd=cwd,env=dict(env,**(extra or {})),stdout=f,stderr=subprocess.STDOUT,check=True)

if not a.resume_validation:
    print("all-tests-json",flush=True)
    counts=collections.Counter();packages={}
    with tempfile.TemporaryFile(mode="w+") as f:
        run=subprocess.run(["go","test","-json","-count=1","-timeout","30m","./..."],cwd=root,env=env,stdout=f,stderr=subprocess.STDOUT)
        f.seek(0)
        failures=[]
        for line in f:
            try:event=json.loads(line)
            except json.JSONDecodeError:
                failures.append(line);continue
            test=event.get("Test","");action=event.get("Action")
            if not test and action in ["pass","fail","skip"]:packages[event["Package"]]=action
            if test.startswith("TestTC39/tc39/") and action in ["pass","fail","skip"]:counts[action]+=1
            if action=="fail" or (action=="output" and ("FAIL" in event.get("Output","") or "panic:" in event.get("Output",""))):failures.append(line)
        (out/"all-tests-summary.json").write_text(json.dumps(dict(returncode=run.returncode,packages=packages,test262_including_parent_subtests=dict(counts),failures=failures),indent=2)+"\n")
        if run.returncode:raise SystemExit("Full tests failed; inspect all-tests-summary.json")
    command(["go","test","-short","-race","-count=1","-timeout","30m","./..."],"race-short.txt")
else:
    assert json.loads((out/"all-tests-summary.json").read_text())["returncode"]==0
    assert (out/"race-short.txt").exists() and "FAIL" not in (out/"race-short.txt").read_text()
    command(["go","test","-count=1","-timeout","30m","./jswani","./jswani/tests"],"refined-core-tests.txt")
    command(["go","test","-race","-count=1","./jswani","-run","^Test(NumericBlock|PropertyAdd)"],"refined-race-tests.txt")
command(["go","vet","./..."],"vet-root.txt")
command(["go","vet","./..."],"vet-compare.txt",root/"benchmarks/compare")
command(["go","test","-short","-count=1","./..."],"stage-e-short.txt",extra=dict(JSWANI_STAGE_E="1"))
command(["go","test","-tags","jswani_opcount","-short","-count=1","./jswani","./jswani/tests"],"opcount-tests.txt")
command(["go","test","-tags","jswani_opcount","-run","^TestNumericBlockCounts$","-v","-count=1","./jswani"],"numeric-counts.txt")
command(["go","test","-c","-o",a.binary,"."],"build-compare.txt",root/"benchmarks/compare")
for mode in [0,1]:
    command([a.binary,"-test.run=^Test(CompareProgramsRun|Issue91)","-test.v"],f"compare-stage-{mode}.txt",root/"benchmarks/compare",dict(JSWANI_STAGE_E=str(mode)))
(out/"environment.json").write_text(json.dumps(dict(base="99668dab83c1c77f04a4735db1cf7ddf9b2819bb",go=subprocess.check_output(["go","version"],text=True).strip(),GOMAXPROCS=1,baseline_sha256=hashlib.sha256(pathlib.Path(a.baseline).read_bytes()).hexdigest(),optimised_sha256=hashlib.sha256(pathlib.Path(a.binary).read_bytes()).hexdigest()),indent=2)+"\n")
names="BinaryTrees FannkuchRedux Mandelbrot NBody NSieve PartialSums Recursive SpectralNorm StringConcat StringOps StringRegexp ObjectAccess Sorting ArrayOps StringLarge JSON Closure MapSet AsyncPromise".split()
print("19-program paired measurements",flush=True)
subprocess.run(["python3",str(root/"benchmarks/experiments/issue91/ab.py"),a.binary,str(out/"all19"),"--baseline-binary",a.baseline,"--engines","jswani,quickjs","--flag","JSWANI_NUMERIC_BLOCKS","--flag","JSWANI_PROPERTY_ADDS","--bench","^Benchmark("+"|".join(names)+")$"],cwd=root,env=env,check=True)
subprocess.run(["python3",str(root/"benchmarks/experiments/issue91/ab.py"),a.binary,str(out/"compile"),"--flag","JSWANI_NUMERIC_BLOCKS","--bench","^BenchmarkIssue91Compile$","--benchtime","100x"],cwd=root,env=env,check=True)
print("Finished",flush=True)
