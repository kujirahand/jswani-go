package jswani

import (
	"runtime"
	"sync"
	"testing"
	"weak"
)

//go:noinline
func propertyAddWeakRuntime(t *testing.T, p *Program) weak.Pointer[Runtime] {
	t.Helper()
	r := New()
	if _, err := r.RunProgram(p); err != nil {
		t.Fatal(err)
	}
	return weak.Make(r)
}

func TestPropertyAddDoesNotRetainRuntime(t *testing.T) {
	old := enablePropertyAdds
	enablePropertyAdds = true
	t.Cleanup(func() { enablePropertyAdds = old })
	p := MustCompile("adds.js", `function C(){this.x=1;this.y=2}for(var i=0;i<20;i++)new C()`, false)
	ref := propertyAddWeakRuntime(t, p)
	runtime.GC()
	runtime.GC()
	if ref.Value() != nil {
		t.Fatal("addition cache retains the Runtime")
	}
	runtime.KeepAlive(p)
}

func TestPropertyAddCache(t *testing.T) {
	old := enablePropertyAdds
	enablePropertyAdds = true
	t.Cleanup(func() { enablePropertyAdds = old })
	p := MustCompile("adds.js", `function C(x){this.x=x;this.y=x+1}for(var i=0;i<20;i++)new C(i)`, false)
	r := New()
	if _, err := r.RunProgram(p); err != nil {
		t.Fatal(err)
	}
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if s, ok := ins.(*setPropP); ok && s.addCache.Load() != nil {
				n++
				if s.name == "x" {
					proto, _ := asObject(r.Get("C").ToObject(r).Get("prototype"))
					fresh := r.newBaseObject(proto, classObject)
					if !s.store(valObj(fresh.val), intToValue(7)) || !fresh.ownProp("x").StrictEquals(intToValue(7)) {
						t.Error("cached addition did not execute")
					}
				}
			}
		}
	})
	if n != 2 {
		t.Fatalf("cached %d additions, want 2", n)
	}
}

func TestPropertyAddDifferential(t *testing.T) {
	old := enablePropertyAdds
	t.Cleanup(func() { enablePropertyAdds = old })
	cases := []string{
		`function C(x){this.x=x;this.y=x+1}for(var i=0;i<20;i++)new C(i);JSON.stringify(new C(4))`,
		`var hits=0;function C(){this.x=1}for(var i=0;i<10;i++)new C();Object.defineProperty(C.prototype,'x',{set(v){hits+=v}});var o=new C;[hits,o.hasOwnProperty('x')].join('|')`,
		`var hits=0;function C(){this.x=1}for(var i=0;i<10;i++)new C();Object.defineProperty(Object.prototype,'x',{set(v){hits+=v},configurable:true});var o=new C;[hits,o.hasOwnProperty('x')].join('|')`,
		`function C(){'use strict';this.x=1}for(var i=0;i<10;i++)new C();Object.defineProperty(Object.prototype,'x',{value:2,writable:false,configurable:true});try{new C}catch(e){e.name}`,
		`function put(o){'use strict';o.x=1}for(var i=0;i<10;i++)put({});var o=Object.preventExtensions({});try{put(o)}catch(e){e.name}`,
		`function put(o){o.x=1}for(var i=0;i<10;i++)put({});var o=Object.preventExtensions({});put(o);String(o.x)`,
		`function put(o){o.x=1}for(var i=0;i<10;i++)put({});var o=Object.freeze({x:2});put(o);o.x`,
		`var hits=0;function C(){this.x=1}for(var i=0;i<10;i++)new C();C.prototype=new Proxy({}, {set(o,k,v,r){hits++;return true}});new C;hits`,
		`var hits=0;function C(){this.x=1}for(var i=0;i<10;i++)new C();Object.setPrototypeOf(C.prototype,{set x(v){hits++}});new C;hits`,
		`function put(o){o.x=1}for(var i=0;i<10;i++)put(Object.create(null));var o=Object.create(null);put(o);Object.keys(o).join(',')`,
		`function put(o){o.x=1}for(var i=0;i<10;i++)put({});var o={};Object.defineProperty(o,'x',{get(){return 3},set(v){}});put(o);o.x`,
		`function put(o){o.__proto__={x:7}}for(var i=0;i<10;i++)put({});var o={};put(o);[o.x,o.hasOwnProperty('__proto__')].join('|')`,
		`function put(o){o.x=1}for(var i=0;i<10;i++)put({});var p={};for(var i=0;i<10;i++)p=Object.create(p);var o=Object.create(p);put(o);o.x`,
		`var hits=0;function put(o){o.x=1}for(var i=0;i<10;i++)put({});Object.defineProperty(Object.prototype,'x',{set(){hits++},configurable:true});put({});delete Object.prototype.x;var o={};put(o);[hits,o.x].join('|')`,
	}
	for i, src := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			p := MustCompile("adds.js", src, false)
			var want string
			for _, on := range []bool{false, true} {
				enablePropertyAdds = on
				v, err := New().RunProgram(p)
				if err != nil {
					t.Fatal(err)
				}
				if on {
					if v.String() != want {
						t.Fatalf("off %s on %s", want, v)
					}
				} else {
					want = v.String()
				}
			}
		})
	}
}

func TestPropertyAddSharedProgram(t *testing.T) {
	old := enablePropertyAdds
	enablePropertyAdds = true
	t.Cleanup(func() { enablePropertyAdds = old })
	p := MustCompile("adds.js", `function put(o){o.x=1;o.y=2;return o}var last;for(var i=0;i<20;i++)last=put(Object.create(null));last.x+last.y`, false)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				r := New()
				v, err := r.RunProgram(p)
				if err != nil || v.String() != "3" {
					t.Errorf("%v %v", v, err)
					return
				}
				o, _ := asObject(r.Get("last"))
				b := o.self.(*baseObject)
				root := b.shape
				for root.parent != nil {
					root = root.parent
				}
				if root != r.shapes.empty {
					t.Error("shape adopted from another Runtime")
					return
				}
			}
		}()
	}
	wg.Wait()
}
