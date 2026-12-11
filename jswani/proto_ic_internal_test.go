package jswani

import (
	"sync"
	"testing"
)

// icSitesNamed walks a program and its nested function programs and returns
// the read inline caches of all named property reads of the given name.
func icSitesNamed(prg *Program, name string) []*propIC {
	var res []*propIC
	seen := map[*Program]bool{}
	var walk func(p *Program)
	walk = func(p *Program) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		for _, ins := range p.code {
			switch i := ins.(type) {
			case *getProp:
				if string(i.name) == name {
					res = append(res, &i.propIC)
				}
			case *getPropCallee:
				if string(i.name) == name {
					res = append(res, &i.propIC)
				}
			case *getPropRecv:
				if string(i.name) == name {
					res = append(res, &i.propIC)
				}
			case *getPropRecvCallee:
				if string(i.name) == name {
					res = append(res, &i.propIC)
				}
			}
			if nf, ok := ins.(newFuncInstruction); ok {
				walk(nf.getPrg())
			}
		}
	}
	walk(prg)
	return res
}

// TestProtoICRegistered checks which entry a warmed read site holds: the
// prototype side entry with the right depth for chains up to
// icMaxProtoDepth, nothing for deeper chains, and no entry for accessors.
func TestProtoICRegistered(t *testing.T) {
	const warm = `for (var w = 0; w < 6; w++) read(o);`
	const read = `function read(o) { return o.x; }
`
	tests := []struct {
		name, script string
		wantEntry    bool
		wantDepth    int
	}{
		{"own", read + `var o = {x: 1};` + warm, true, 0},
		{"depth1", read + `function P() {} P.prototype.x = 1; var o = new P();` + warm, true, 1},
		{"depth2Class", read + `class A {} A.prototype.x = 1; class B extends A {} var o = new B();` + warm, true, 2},
		{"depth2ObjectCreate", read + `var p1 = {x: 1}, p2 = Object.create(p1), o = Object.create(p2);` + warm, true, 2},
		{"depth4", read + `var p0 = {x: 1}, p1 = Object.create(p0), p2 = Object.create(p1), p3 = Object.create(p2), o = Object.create(p3);` + warm, true, 4},
		{"depth2NilShapeLink", read + `var p1 = {x: 1}, mid = Object.create(p1), o = Object.create(mid);` + warm, true, 2},
		{"depth5NotRegistered", read + `var p0 = {x: 1}, p1 = Object.create(p0), p2 = Object.create(p1), p3 = Object.create(p2), p4 = Object.create(p3), o = Object.create(p4);` + warm, false, 0},
		{"inheritedAccessorNotRegistered", read + `var p = {get x() { return 1; }}, o = Object.create(p);` + warm, false, 0},
		{"missingNotRegistered", read + `var o = Object.create({});` + warm, false, 0},
		{"dictLinkNotRegistered", read + `var p = {x: 1}; for (var i = 0; i < 80; i++) p["k" + i] = i; var o = Object.create(p);` + warm, false, 0},
		{"proxyLinkNotRegistered", read + `var o = Object.create(new Proxy({x: 1}, {}));` + warm, false, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prg := MustCompile("proto_ic.js", tc.script, false)
			r := New()
			if _, err := r.RunProgram(prg); err != nil {
				t.Fatalf("run: %v", err)
			}
			sites := icSitesNamed(prg, "x")
			if len(sites) != 1 {
				t.Fatalf("found %d read sites of x, want 1", len(sites))
			}
			e := sites[0].cache.Load()
			if !tc.wantEntry {
				if e != nil {
					t.Fatalf("unexpected entry %+v", *e)
				}
				return
			}
			if e == nil {
				t.Fatal("no entry registered")
			}
			if e.depth != tc.wantDepth {
				t.Errorf("depth = %d, want %d", e.depth, tc.wantDepth)
			}
		})
	}
}

// TestProtoICChainMutationReregisters checks that after a chain change the
// site registers the new chain instead of keeping a stale entry alive.
func TestProtoICChainMutationReregisters(t *testing.T) {
	prg := MustCompile("proto_ic.js", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
for (var w = 0; w < 6; w++) read(o);
var before = read(o);
Object.setPrototypeOf(o, {y: 0, x: 2});
for (var w = 0; w < 3; w++) read(o);
var after = read(o);
before + "/" + after`, false)
	r := New()
	v, err := r.RunProgram(prg)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := v.String(); got != "1/2" {
		t.Errorf("got %q, want 1/2", got)
	}
	sites := icSitesNamed(prg, "x")
	if len(sites) != 1 {
		t.Fatalf("found %d read sites of x, want 1", len(sites))
	}
	e := sites[0].cache.Load()
	if e == nil || e.depth != 1 {
		t.Fatalf("entry = %+v, want depth 1", e)
	}
}

// TestProtoICNilShapeLinkEntry pins the recorded shapes for a chain whose
// middle link is the empty (nil) shape: protos[0] must be nil while the entry
// is still a valid depth 2 registration.
func TestProtoICNilShapeLinkEntry(t *testing.T) {
	prg := MustCompile("proto_ic.js", `
function read(o) { return o.x; }
var p1 = {x: 1}, mid = Object.create(p1), o = Object.create(mid);
for (var w = 0; w < 6; w++) read(o);
read(o)`, false)
	r := New()
	if _, err := r.RunProgram(prg); err != nil {
		t.Fatalf("run: %v", err)
	}
	sites := icSitesNamed(prg, "x")
	if len(sites) != 1 {
		t.Fatalf("found %d read sites of x, want 1", len(sites))
	}
	e := sites[0].cache.Load()
	if e == nil || e.depth != 2 {
		t.Fatalf("entry = %+v, want depth 2", e)
	}
	if e.protos[0] != nil {
		t.Errorf("protos[0] = %v, want nil (empty shape link)", e.protos[0])
	}
	if e.protos[1] == nil {
		t.Error("protos[1] is nil, want the holder shape")
	}
}

// TestProtoICConcurrentRuntimes runs one compiled program in several
// Runtimes at once. The read site is shared, the shapes are not, so the
// runtimes keep missing and re-registering competing entries; run with
// -race this pins the atomic publication of icEntry.
func TestProtoICConcurrentRuntimes(t *testing.T) {
	prg := MustCompile("proto_ic.js", `
function read(o) { return o.x; }
function P() {} P.prototype.x = 7;
var o = new P();
var s = 0;
for (var i = 0; i < 200; i++) s += read(o);
s`, false)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 5; n++ {
				r := New()
				v, err := r.RunProgram(prg)
				if err != nil {
					t.Errorf("run: %v", err)
					return
				}
				if got := v.String(); got != "1400" {
					t.Errorf("got %q, want 1400", got)
					return
				}
			}
		}()
	}
	wg.Wait()
}
