package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestElemLocalFusion checks the semantics of the fused local element
// access (a[i] with both a and i plain local variables compiles to a
// single getElemLocal / setElemLocal). The fast path covers existing plain
// array elements only; everything else (holes, accessors, non-writable
// elements, prototype properties, non-integer keys, primitives) must fall
// back to exactly the unfused behaviour. Every body runs inside a
// function so the variables are real locals.
func TestElemLocalFusion(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		// Fast path and basic reads/writes.
		{"loopWriteRead", "var a=[0,0,0,0], i; for(i=0;i<4;i++){a[i]=i*2} var s=0; for(i=0;i<4;i++){s+=a[i]} return String(s)", "12"},
		{"extendLength", "var a=[1], i=3; a[i]=9; return a.length+','+a[3]+','+a[1]", "4,9,undefined"},
		{"outOfBoundsRead", "var a=[1,2], i=5, j=-1; return String(a[i])+','+String(a[j])", "undefined,undefined"},
		{"sparseHole", "var a=[1,,3], i=1; var r=String(a[i]); a[i]=7; return r+','+a[1]+','+a.length", "undefined,7,3"},
		{"holeAfterLength", "var a=[1,2,3]; a.length=5; var i=4; a[i]=1; return a.join()", "1,2,3,,1"},
		{"writeValueUsed", "var a=[1,2], i=0, x; x = a[i] = 7; return x+','+a[0]", "7,7"},
		{"copyElement", "var a=[1,2,3], b=[0,0,0], i=1; b[i]=a[i]; return b.join()", "0,2,0"},
		{"nonExtensibleAdd", "var a=[1], i=3; Object.preventExtensions(a); a[i]=2; return a.length", "1"},
		{"nonExtensibleOverwrite", "var a=[1], i=0; Object.preventExtensions(a); a[i]=5; return a[0]", "5"},

		// Prototype chain.
		{"protoGetter", `var calls=[];
			Object.defineProperty(Array.prototype,'1',{get:function(){calls.push(this===a);return 'g'},configurable:true});
			var a=[1,,3], i=1; var r=a[i]; delete Array.prototype[1];
			return r+','+calls.join()`, "g,true"},
		{"protoSetter", `var got;
			Object.defineProperty(Array.prototype,'1',{set:function(v){got=[this===a,v]},configurable:true});
			var a=[1,,3], i=1; a[i]=5; delete Array.prototype[1];
			return got.join()+','+a.hasOwnProperty(1)`, "true,5,false"},
		{"protoDataShadowed", "Array.prototype[2]='P'; var a=[1,2,3], b=[1,2,,4], i=2, j=2; var r=a[i]+','+b[j]; delete Array.prototype[2]; return r", "3,P"},

		// Accessor / non-writable / frozen elements must not be bypassed.
		{"accessorElement", `var a=[1,2,3], i=1, log=[];
			Object.defineProperty(a,1,{get:function(){log.push('g');return 'G'},set:function(v){log.push('s'+v)},configurable:true});
			var r=a[i]; a[i]=8; return r+','+log.join()`, "G,g,s8"},
		{"nonWritableSloppy", "var a=[1,2,3], i=1; Object.defineProperty(a,1,{writable:false}); a[i]=9; return String(a[1])", "2"},
		{"nonWritableStrict", `'use strict'; var a=[1,2,3], i=1; Object.defineProperty(a,1,{writable:false});
			try { a[i]=9; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : String(e) }`, "TypeError"},
		{"frozenSloppy", "var a=[1,2,3], i=1; Object.freeze(a); a[i]=9; return String(a[1])", "2"},
		{"frozenStrict", `'use strict'; var a=[1,2,3], i=1; Object.freeze(a);
			try { a[i]=9; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : String(e) }`, "TypeError"},

		// Key conversion.
		{"stringIndex", "var a=[10,20,30], k='1'; var r=String(a[k]); a[k]=5; return r+','+a[1]", "20,5"},
		{"floatIndex", "var a=[10,20,30], k=1.5; a[k]='x'; return String(a[k])+','+a.length+','+a['1.5']", "x,3,x"},
		{"integralFloatIndex", "var a=[10,20], k=2/2; return String(a[k])", "20"},
		{"objectIndex", "var a=[10,20,30], o={valueOf:function(){return 2},toString:function(){return '1'}}; var r=String(a[o]); a[o]=0; return r+','+a.join()", "20,10,0,30"},
		{"stringPrimitive", "var s='abc', i=1, j=5; return s[i]+','+String(s[j])", "b,undefined"},
		{"nullReceiverRead", "var a=null, i=0; try { a[i] } catch (e) { return e instanceof TypeError ? 'TE' : 'other' } return 'none'", "TE"},
		{"undefinedReceiverRead", "var a, i=0; try { a[i] } catch (e) { return e instanceof TypeError ? 'TE' : 'other' } return 'none'", "TE"},
		{"nullReceiverWrite", "var a=null, i=0; try { a[i]=1 } catch (e) { return e instanceof TypeError ? 'TE' : 'other' } return 'none'", "TE"},

		// Arguments and parameters.
		{"argumentsRead", "function g(i){ return arguments[i] } return String(g(1,'x','y'))", "x"},
		{"argumentsWrite", "function g(i){ arguments[i]=5; return arguments[0] } return String(g(0))", "5"},
		{"paramReceiverAndIndex", "function g(a,i){ a[i]=a[i]+1; return a[i] } return String(g([1,2],1))", "3"},

		// Lexical bindings.
		{"letReceiverAndIndex", "let a=[1,2,3]; let i=1; a[i]=a[i]*5; return String(a[i])", "10"},
		{"letTDZ", "try { a[i]; let a=[1], i=0 } catch (e) { return e instanceof ReferenceError ? 'RE' : 'other' } return 'none'", "RE"},
		{"letLoopClosures", "var fs=[]; var a=[5,6,7]; for(let i=0;i<3;i++){ fs.push(function(){return a[i]}) } return fs.map(function(f){return f()}).join()", "5,6,7"},

		// Captured variables (stash).
		{"capturedIndexRead", "var a=[1,2,3], i=0; function inc(){ i++ } inc(); inc(); return String(a[i])", "3"},
		{"capturedWrite", "var a=[1,2,3], i=1; function w(){ a[i]=42 } w(); return a.join()", "1,42,3"},

		// Same variable as receiver and index.
		{"selfIndex", "var a=[0,1,2]; a[a]=5; return String(a[a])", "5"},

		// Forms that keep the unfused sequence.
		{"postIncrement", "var a=[1,2,3], i=1; a[i]++; return a.join()", "1,3,3"},
		{"compoundAssign", "var a=[1,2,3], i=1; a[i]+=2; return a.join()", "1,4,3"},
		{"deleteElement", "var a=[1,2,3], i=1; delete a[i]; return (1 in a)+','+a.length", "false,3"},
		{"methodCall", "var a=[function(){return this===a}], i=0; return String(a[i]())", "true"},

		// Mutated index and evaluation order.
		{"indexMutated", "var a=[1,2,3], i=0, s=''; s+=a[i]; i=2; s+=a[i]; i='1'; s+=a[i]; return s", "132"},
		{"valueCallChangesIndex", "var a=[0,0,0], i=0; function f(){ i=2; return 9 } a[i]=f(); return a.join()", "9,0,0"},
		{"valueAssignChangesIndex", "var a=[0,0,0], i=0; a[i]=(i=2); return a.join()", "2,0,0"},
		// Implicit user code in the value expression (Proxy trap, getter,
		// valueOf) runs after the unfused receiver/index reads, so these
		// must write to the slot that was current before the value ran.
		// They guard the fusionSafeValue restriction (Sol review).
		{"valueProxyTrapChangesIndex", "var target=[0,0], i=0; var a=new Proxy(target,{get:function(t,p){ i=1; return 9 }}); var b=[0,0]; b[i]=a[0]; return b.join()", "9,0"},
		{"valueProxyTrapSelfAssign", "var target=[0,0], i=0; var a=new Proxy(target,{get:function(t,p){ i=1; return 9 }}); a[i]=a[0]; return target.join()", "9,0"},
		{"valueGetterChangesIndex", "var a=[0,0], i=0; var o={get x(){ i=1; return 9 }}; a[i]=o.x; return a.join()", "9,0"},
		{"valueOfChangesIndex", "var a=[0,0], i=0; var o={valueOf:function(){ i=1; return 9 }}; a[i]=o+0; return a.join()", "9,0"},
		{"valueGetterChangesReceiver", "var a=[0,0], b=[7,7], i=0, orig=a; var o={get x(){ a=b; return 9 }}; a[i]=o.x; return orig.join()+'/'+b.join()", "9,0/7,7"},
		{"valueBracketReadChangesIndex", "var a=[0,0], i=0; var src={get 1(){ i=1; return 9 }}; a[i]=src[1]; return a.join()", "9,0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("function f(){" + tc.body + "} String(f());")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}
}
