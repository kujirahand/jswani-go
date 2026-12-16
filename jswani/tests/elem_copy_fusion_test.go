package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestElemCopyFusion checks the semantics of the elemCopy fusion
// (`dst[d] = src[s]` as a statement). Every non-plain case must deoptimise
// to the generic sequence and keep its evaluation order. Every body runs
// inside a function so the variables are real locals.
func TestElemCopyFusion(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"copyLoop", "var a=[1,2,3,4], b=[0,0,0,0], i; for(i=0;i<4;i++){ b[i]=a[i] } return b.join()", "1,2,3,4"},
		{"copyLoopConstIndexSrc", "var a=[1,2,3,4], b=[0,0,0,0], i; for(i=0;i<4;i++){ b[i]=a[2] } return b.join()", "3,3,3,3"},
		// The destination receiver holds a number and the index variable
		// holds an array: swapping the fused operands would wrongly store
		// into the index array. The generic path is a sloppy no-op here.
		{"dstOperandsNotSwapped", "var n=1, arr=[10,20,30], s=[99], j=0; n[arr]=s[j]; return arr.join()", "10,20,30"},
		{"rotate", "var a=[1,2,3,4,5], i, n=4; for(i=0;i<n;i++){ a[i]=a[i+1] } return a.join()", "2,3,4,5,5"},
		{"reverseHalf", "var a=[1,2,3,4,5], i, k=4; for(i=0;i<5;i++){ a[i]=a[k-i] } return a.join()", "5,4,3,4,5"},
		{"strictCopy", "'use strict'; var a=[1,2,3], b=[0,0,0], i; for(i=0;i<3;i++){ b[i]=a[i] } return b.join()", "1,2,3"},
		{"paramOperands", "function g(a,b,i){ b[i]=a[i]; b[i+1]=a[i+1] } var x=[5,6,7], y=[0,0,0]; g(x,y,1); return y.join()", "0,6,7"},
		{"thisOperand", "var o={a:[1,2],d:[0,0],m:function(i){ var d=this.d; d[i]=this.a[i]; return d.join() }}; return o.m(1)", "0,2"},

		// The source getter reassigns the destination index: the store must
		// use the index from before the getter ran.
		{"srcGetterChangesIndex", "var b=[0,0], i=0; var src={get 1(){ i=1; return 9 }}; b[i]=src[1]; return b.join()", "9,0"},
		{"srcProxyChangesIndex", "var b=[0,0], i=0; var s=new Proxy([0,0],{get:function(t,p){ i=1; return 9 }}); b[i]=s[0]; return b.join()", "9,0"},
		{"srcGetterChangesReceiver", "var b=[0,0], c=[7,7], i=0, orig=b; var src={get 1(){ b=c; return 9 }}; b[i]=src[1]; return orig.join()+'/'+c.join()", "9,0/7,7"},

		// Non-array destinations.
		{"dstSetter", "var got=[], d={set 0(v){ got.push(v) }}, s=[42,43], i=0, j=1; d[i]=s[j]; return got.join()", "43"},
		{"dstProxy", "var log=[], d=new Proxy([0,0],{set:function(t,p,v){ log.push(p+'='+v); t[p]=v; return true }}); var s=[5,6], i=1, j=0; d[i]=s[j]; return log.join()+'/'+d[1]", "1=5/5"},
		{"dstPlainObject", "var d={}, s=[5,6], i='k', j=1; d[i]=s[j]; return String(d.k)", "6"},
		{"dstExtendsLength", "var d=[1], s=[7,8], i=3, j=1; d[i]=s[j]; return d.length+','+d[3]", "4,8"},

		// Source holes and out-of-range reads.
		{"srcHole", "var s=[1,,3], d=[9,9,9], i=1; d[i]=s[i]; return String(d[1])+','+(1 in d)", "undefined,true"},
		{"srcOutOfRange", "var s=[1], d=[9,9], i=0, j=5; d[i]=s[j]; return String(d[0])", "undefined"},
		{"srcProtoElement", "Array.prototype[1]='P'; var s=[1,,3], d=[0,0,0], i=1; d[i]=s[i]; delete Array.prototype[1]; return d[1]", "P"},

		// Frozen / non-writable destination.
		{"frozenSloppy", "var d=[1,2,3], s=[7,8,9], i=1; Object.freeze(d); d[i]=s[i]; return d.join()", "1,2,3"},
		{"frozenStrict", `'use strict'; var d=[1,2,3], s=[7,8,9], i=1; Object.freeze(d);
			try { d[i]=s[i]; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : String(e) }`, "TypeError"},

		// TDZ.
		{"tdzDestination", "var s=[1], j=0; try { d[j]=s[j]; let d=[0] } catch (e) { return e instanceof ReferenceError ? 'RE' : String(e) } return 'none'", "RE"},
		{"tdzSource", "var d=[0], j=0; try { d[j]=s[j]; let s=[1] } catch (e) { return e instanceof ReferenceError ? 'RE' : String(e) } return 'none'", "RE"},
		{"tdzSourceIndex", "var d=[0], s=[1]; try { d[0]=s[j]; let j=0 } catch (e) { return e instanceof ReferenceError ? 'RE' : String(e) } return 'none'", "RE"},

		// Null / primitive receivers.
		{"nullDestination", "var d=null, s=[1], i=0; try { d[i]=s[i] } catch (e) { return e instanceof TypeError ? 'TE' : 'other' } return 'none'", "TE"},
		{"nullSource", "var d=[0], s=null, i=0; try { d[i]=s[i] } catch (e) { return e instanceof TypeError ? 'TE' : 'other' } return 'none'", "TE"},
		{"stringSource", "var d=[0,0], s='ab', i=1; d[i]=s[i]; return d.join()", "0,b"},

		// Expression forms keep the generic sequence.
		{"expressionForm", "var a=[1,2], b=[0,0], i=1, j=0; var x=(b[i]=a[j]); return x+','+b.join()", "1,0,1"},
		{"chainedAssign", "var a=[1,2], b=[0,0], c=[0,0], i=0; c[i]=b[i]=a[i]; return b.join()+'/'+c.join()", "1,0/1,0"},
		{"conditionalBranch", "var a=[1,2], b=[0,0], i=0, f=true; if (f) b[i]=a[i]; else b[i]=a[1]; return b.join()", "1,0"},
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

// TestElemCopyFusionTDZStackPosition pins the source position of a TDZ
// ReferenceError thrown while reading the source of a fused copy: the
// fused instruction advances to the source slot before the lexical read,
// so the stack must point at the `s[j]` line (line 4), not at the
// destination line (line 3), exactly as the generic sequence does.
func TestElemCopyFusionTDZStackPosition(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString("(function(){\n" +
		"var d=[0], j=0;\n" +
		"try { d[j] =\n" +
		"s[j]; let s=[1]; } catch (e) { return e.stack; }\n" +
		"})()")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(v.String(), ":4:") {
		t.Fatalf("stack does not point at the source line 4: %q", v.String())
	}
}
