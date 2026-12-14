#!/usr/bin/env python3
"""Build and run Issue 91 decomposition, P0, and isolated historical controls."""
import argparse
import difflib
import hashlib
import io
import json
import os
import pathlib
import subprocess
import tarfile
import tempfile
import time

p = argparse.ArgumentParser()
p.add_argument("output")
p.add_argument("--wait-baseline", action="store_true")
p.add_argument("--p0-only", action="store_true")
a = p.parse_args()
root = pathlib.Path(__file__).resolve().parents[3]
out = pathlib.Path(a.output).resolve()
out.mkdir(parents=True, exist_ok=True)
if a.wait_baseline:
    final = out / "round-5-stage-1.txt"
    print("Waiting for baseline measurements", flush=True)
    while not final.exists() or not final.read_text().rstrip().endswith("PASS"):
        time.sleep(1)
env = dict(os.environ, GOMAXPROCS="1", JSWANI_STAGE_E="0")
tmp = pathlib.Path(tempfile.mkdtemp(prefix="jswani-91-"))

def command(args, cwd=root, output=None, extra=None):
    print(" ".join(map(str,args)), flush=True)
    if output:
        with (out/output).open("w") as f:
            subprocess.run(list(map(str,args)), cwd=cwd, env=dict(env, **(extra or {})),
                           stdout=f, stderr=subprocess.STDOUT, check=True)
    else:
        subprocess.run(list(map(str,args)), cwd=cwd, env=env, check=True)

compare, p0 = tmp/"compare.test", tmp/"p0.test"
if a.p0_only:
    command(["go","test","-c","-o",p0,"./jswani"])
    (out/"p0-environment.json").write_text(json.dumps(dict(binary_sha256=hashlib.sha256(p0.read_bytes()).hexdigest(), array_policy="newArrayOfLength", GOMAXPROCS=1, JSWANI_STAGE_E=0),indent=2)+"\n")
    command([p0,"-test.run=^TestIssue91P0","-test.v"],root/"jswani",output="p0-validation.txt")
    for i in range(1,6):
        for mode in (["Current","Value","Raw"] if i%2 else ["Raw","Value","Current"]):
            command([p0,"-test.run=^$",f"-test.bench=^BenchmarkIssue91P0$/.*/^{mode}$","-test.benchtime=3x","-test.benchmem"],root/"jswani",output=f"p0-{mode}-{i}.txt")
    raise SystemExit(0)
command(["go","test","-c","-o",compare,"."],root/"benchmarks/compare")
command(["go","test","-c","-o",p0,"./jswani"])
metadata = dict(commit=subprocess.check_output(["git","rev-parse","HEAD"],cwd=root,text=True).strip(),
                go=subprocess.check_output(["go","version"],text=True).strip(),
                platform=dict(system=os.uname().sysname,release=os.uname().release,machine=os.uname().machine),
                GOMAXPROCS=1, stage_e_default=0, temporary_directory=str(tmp),
                compare_sha256=hashlib.sha256(compare.read_bytes()).hexdigest())
(out/"environment.json").write_text(json.dumps(metadata,indent=2)+"\n")
for mode in [0,1]:
    command([compare,"-test.run=^Test(Issue91|CompareProgramsRun)","-test.v"],root/"benchmarks/compare",
            f"validation-stage-{mode}.txt",dict(JSWANI_STAGE_E=str(mode)))
command([p0,"-test.run=^TestIssue91P0","-test.v"],root/"jswani",output="p0-validation.txt")
for i in range(1,6):
    order="jswani,goja,quickjs" if i%2 else "quickjs,goja,jswani"
    command([compare,"-test.run=^$","-test.bench=^BenchmarkIssue91Tree$","-test.benchtime=3x","-test.benchmem",f"-bench-engines={order}"],root/"benchmarks/compare",f"tree-{i}.txt")
    for mode in ([0,1] if i%2 else [1,0]):
        command([compare,"-test.run=^$","-test.bench=^BenchmarkIssue91Compile$","-test.benchtime=3x","-test.benchmem",f"-bench-engines={order if mode==0 else 'jswani'}"],root/"benchmarks/compare",f"compile-stage-{mode}-{i}.txt",dict(JSWANI_STAGE_E=str(mode)))
    for mode in (["Current","Value","Raw"] if i%2 else ["Raw","Value","Current"]):
        command([p0,"-test.run=^$",f"-test.bench=^BenchmarkIssue91P0$/.*/^{mode}$","-test.benchtime=3x","-test.benchmem"],root/"jswani",output=f"p0-{mode}-{i}.txt")

def archive(ref, name):
    dest=tmp/name
    dest.mkdir()
    data=subprocess.check_output(["git","archive",ref],cwd=root)
    with tarfile.open(fileobj=io.BytesIO(data)) as t:
        t.extractall(dest,filter="data")
    return dest

before=archive("d8266e0","before111")
before_binary=tmp/"before111.test"
command(["go","test","-c","-o",before_binary,"."],before/"benchmarks/compare")
oldreg=archive(metadata["commit"],"without103")
path=oldreg/"jswani/compiler_regops.go"
oldsrc=subprocess.check_output(["git","show","8abdb32^:jswani/compiler_regops.go"],cwd=root,text=True)
start="func (s *regSrc) get(vm *vm) (Value, bool) {"
end="\n// regDst"
oldfunc=oldsrc[oldsrc.index(start):oldsrc.index(end)]
src=path.read_text()
path.write_text(src[:src.index(start)]+oldfunc+src[src.index(end):])
(out/"without103.patch").write_text("".join(difflib.unified_diff(src.splitlines(True),path.read_text().splitlines(True),fromfile="a/jswani/compiler_regops.go",tofile="b/jswani/compiler_regops.go",n=0)))
oldreg_binary=tmp/"without103.test"
command(["go","test","-c","-o",oldreg_binary,"."],oldreg/"benchmarks/compare")
for i in range(1,6):
    for name,binary in ([("before111",before_binary),("main111",compare)] if i%2 else [("main111",compare),("before111",before_binary)]):
        command([binary,"-test.run=^$","-test.bench=^Benchmark(ObjectAccess|BinaryTrees)$","-test.benchtime=3x","-test.benchmem","-bench-engines=jswani"],root/"benchmarks/compare",f"{name}-{i}.txt")
    for name,binary in ([("without103",oldreg_binary),("main103",compare)] if i%2 else [("main103",compare),("without103",oldreg_binary)]):
        command([binary,"-test.run=^$","-test.bench=^Benchmark(FannkuchRedux|Mandelbrot|NBody|NSieve|PartialSums|SpectralNorm)$","-test.benchtime=3x","-test.benchmem","-bench-engines=jswani"],root/"benchmarks/compare",f"{name}-{i}.txt")
for name in ["BinaryTrees","MapSet","StringConcat"]:
    command([compare,"-test.run=^$",f"-test.bench=^Benchmark{name}$/^jswani$","-test.benchtime=10x","-bench-engines=jswani",f"-test.cpuprofile={out/name}.cpu",f"-test.memprofile={out/name}.mem"],root/"benchmarks/compare",f"profile-{name}.txt")
    for kind,flag in [("cpu",[]),("mem",["-alloc_space"])]:
        command(["go","tool","pprof","-top","-nodecount=25",*flag,compare,out/f"{name}.{kind}"],output=f"profile-{name}-{kind}.txt")
    command(["go","tool","pprof","-top","-cum","-nodecount=25","-relative_percentages","-focus=jswani.*vm.*run",compare,out/f"{name}.cpu"],output=f"profile-{name}-cpu-vm.txt")
command(["go","test","-short","-count=1","./..."],output="tests-short.txt")
command(["go","test","-short","-race","-count=1","./..."],output="tests-race.txt")
command(["go","test","-short","-count=1","./..."],output="tests-stage-e.txt",extra=dict(JSWANI_STAGE_E="1"))
command(["go","test","-tags","jswani_opcount","-run","^TestIssue91P0Counts$","-v","./jswani"],output="p0-counts.txt")
print("Finished",flush=True)
