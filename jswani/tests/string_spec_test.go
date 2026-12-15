package tests

import (
	"sync"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringMethodSpecSemantics pins the semantics that the
// method-specialised string call instructions (Issue #158) must
// preserve. The specialised path fires only when the receiver is a
// primitive string, the callee resolved at run time is the standard
// method object for the specialised kind, and the argument shapes
// are side-effect free; every other shape must behave exactly like
// the generic call. The dangerous cases are the ones where user
// code runs after a check and changes the premises: a prototype
// method swapped, deleted or turned into a getter between calls at
// the same site, an argument conversion with side effects, or the
// receiver changing type. Every body runs inside a function so the
// variables are real locals and the fused/specialised shapes form,
// and most bodies call the site more than once so the site is warm
// (memoised) before the premises change.
func TestStringMethodSpecSemantics(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		// charCodeAt: warm site, then premises change.
		{"charCodeWarmSwapToCharAt", "var s='abc', i=1, out=''; out+=s.charCodeAt(i); var orig=String.prototype.charCodeAt; String.prototype.charCodeAt=String.prototype.charAt; out+='|'+s.charCodeAt(i); String.prototype.charCodeAt=orig; out+='|'+s.charCodeAt(i); return out", "98|b|98"},
		{"charCodeWarmReplaceUser", "var s='abc', i=1, out=''; out+=s.charCodeAt(i); var orig=String.prototype.charCodeAt; String.prototype.charCodeAt=function(x){return 42}; out+='|'+s.charCodeAt(i); String.prototype.charCodeAt=orig; out+='|'+s.charCodeAt(i); return out", "98|42|98"},
		{"charCodeWarmGetter", "var s='abc', i=1, out=''; out+=s.charCodeAt(i); Object.defineProperty(String.prototype, 'charCodeAt', {get: function(){ return function(x){ return 43 }; }, configurable: true}); out+='|'+s.charCodeAt(i); delete String.prototype.charCodeAt; return out", "98|43"},
		{"charCodeWarmDelete", "var s='abc', i=1, out=''; out+=s.charCodeAt(i); delete String.prototype.charCodeAt; try { s.charCodeAt(i); out+='|no' } catch (e) { out+='|'+(e instanceof TypeError ? 'TypeError' : 'other') } return out", "98|TypeError"},
		{"charCodeFloatArg", "var s='abc', i=1.9; return String(s.charCodeAt(i))", "98"},
		{"charCodeHugeArg", "var s='abc', i=2147483648; return String(s.charCodeAt(i))", "NaN"},
		{"charCodeStringArg", "var s='abc', i='1'; return String(s.charCodeAt(i))", "98"},
		{"charCodeObjectArgOnce", "var s='abc', n=0, o={valueOf:function(){ n++; return 2 }}; var r=s.charCodeAt(o); return String(r)+':'+n", "99:1"},
		{"charCodeArgTDZ", "var s='abc'; try { s.charCodeAt(x); let x=1; return 'no' } catch (e) { return e instanceof ReferenceError ? 'RE' : 'other' }", "RE"},
		{"charCodeExtraArgTDZ", "var s='abc', out=''; function g(){ return s.charCodeAt(0, x); let x=1; } try { g(); out+='a' } catch (e) { out+='A' } try { out+=g() } catch (e) { out+=(e instanceof ReferenceError ? 'R' : 'o') } return out", "AR"},
		{"startsWithExtraArgTDZ", "var s='abc', out=''; function g(){ return s.startsWith('a', 0, x); let x=1; } try { g(); out+='a' } catch (e) { out+='A' } try { out+=g() } catch (e) { out+=(e instanceof ReferenceError ? 'R' : 'o') } return out", "AR"},
		{"charCodeSurrogates", "var s='a\\u{1F600}b', i=1, j=2; return String(s.charCodeAt(i))+':'+String(s.charCodeAt(j))", "55357:56832"},
		{"charCodeRopeReceiver", "var a='ab', b='cd', i=3; return String((a+b).charCodeAt(i))", "100"},
		{"charCodeReceiverBecomesObject", "var s='abc', i=1, out=''; out+=s.charCodeAt(i); s=new String('xyz'); out+='|'+s.charCodeAt(i); return out", "98|121"},
		{"charCodeReceiverBecomesNumber", "var s='abc', i=0, out=''; out+=s.charCodeAt(i); s=123; try { s.charCodeAt(i); out+='|no' } catch (e) { out+='|'+(e instanceof TypeError ? 'TypeError' : 'other') } return out", "97|TypeError"},

		// startsWith / endsWith: warm site, then premises change.
		{"startsWithWarmSwapToEndsWith", "var s='hello', out=''; out+=s.startsWith('he'); var orig=String.prototype.startsWith; String.prototype.startsWith=String.prototype.endsWith; out+='|'+s.startsWith('lo'); String.prototype.startsWith=orig; out+='|'+s.startsWith('he'); return out", "true|true|true"},
		{"startsWithWarmReplaceUser", "var s='hello', out=''; out+=s.startsWith('he'); var orig=String.prototype.startsWith; String.prototype.startsWith=function(q){return 'U'}; out+='|'+s.startsWith('he'); String.prototype.startsWith=orig; return out", "true|U"},
		{"endsWithWarmDelete", "var s='hello', out=''; out+=s.endsWith('lo'); delete String.prototype.endsWith; try { s.endsWith('lo'); out+='|no' } catch (e) { out+='|'+(e instanceof TypeError ? 'TypeError' : 'other') } return out", "true|TypeError"},
		{"startsWithPos", "var s='hello', q='ll', p=2; return String(s.startsWith(q, p))", "true"},
		{"endsWithPos", "var s='hello', q='ell', p=4; return String(s.endsWith(q, p))", "true"},
		{"startsWithPosObject", "var s='hello', n=0, o={valueOf:function(){ n++; return 2 }}; var r=s.startsWith('ll', o); return String(r)+':'+n", "true:1"},
		{"startsWithSearchObject", "var s='hello', o={toString:function(){return 'el'}}; return String(s.startsWith(o, 1))", "true"},
		{"startsWithRegExpThrows", "var s='hello', q=/l/; try { s.startsWith(q); return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"endsWithRegExpThrows", "var s='hello', q=/l/; try { s.endsWith(q); return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"startsWithSurrogatePair", "var s='a\\u{1F600}b', q='\\u{1F600}'; return String(s.startsWith(q, 1))", "true"},
		{"endsWithLoneSurrogate", "var s='a\\u{1F600}b'; return String(s.endsWith('\\uDE00b'))", "true"},
		{"startsWithUnicodeReceiverASCII", "var s='\\u00e9\\u00e9ab', q='\\u00e9'; return String(s.startsWith(q))", "true"},
		{"startsWithEmpty", "var s='hello'; return String(s.startsWith(''))+':'+String(s.endsWith(''))", "true:true"},
		{"startsWithLongerSearch", "var s='hi', q='hello'; return String(s.startsWith(q))+':'+String(s.endsWith(q))", "false:false"},
		{"endsWithPosZero", "var s='hello', p=0; return String(s.endsWith('', p))+':'+String(s.endsWith('h', p))", "true:false"},
		{"startsWithElemReceiver", "var a=['word1Alpha','xbeta'], i=0, j=1; return String(a[i].startsWith('word1'))+':'+String(a[j].endsWith('beta'))", "true:true"},
		{"startsWithFloatPos", "var s='hello', p=1.9; return String(s.startsWith('el', p))", "true"},

		// Looped sites: the string IC records on the first call, so
		// only a repeated call at the same site takes the specialised
		// path. These pin the specialised bodies themselves (the
		// ASCII payload comparison, the slice/substring conversions
		// and the trim byte scan), not just the fallback discipline.
		{"startsWithLoopASCII", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.startsWith('he')+',' } return out", "true,true,true,"},
		{"startsWithLoopASCIIFalse", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.startsWith('lo')+',' } return out", "false,false,false,"},
		{"endsWithLoopASCII", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.endsWith('lo')+',' } return out", "true,true,true,"},
		{"endsWithLoopASCIIFalse", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.endsWith('he')+',' } return out", "false,false,false,"},
		{"startsWithLoopPos", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.startsWith('ll', 2)+',' } return out", "true,true,true,"},
		{"endsWithLoopPos", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.endsWith('ell', 4)+',' } return out", "true,true,true,"},
		{"charCodeLoopBoundary", "var s='abc', i, sum=0; for(i=0;i<3;i++){ sum+=s.charCodeAt(i) } return String(sum)", "294"},
		{"sliceLoop", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.slice(1, 3)+',' } return out", "el,el,el,"},
		{"substringLoop", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.substring(4, 1)+',' } return out", "ell,ell,ell,"},
		{"trimLoop", "var s='  hi  ', i, out=''; for(i=0;i<3;i++){ out+=s.trim()+',' } return out", "hi,hi,hi,"},
		{"trimStartEndLoop", "var s='  hi  ', i, out=''; for(i=0;i<3;i++){ out+=s.trimStart()+'/'+s.trimEnd()+',' } return out", "hi  /  hi,hi  /  hi,hi  /  hi,"},

		// Looped edge arguments (PR #159 review): the one-shot cases
		// above never reach the specialised bodies, so the boundary
		// conversions of the bodies themselves are pinned here at
		// warm sites. Expected values match the generic path.
		{"charCodeLoopEdges", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=String(s.charCodeAt(-1))+','+String(s.charCodeAt(5))+','+String(s.charCodeAt(NaN))+';' } return out", "NaN,NaN,104;NaN,NaN,104;NaN,NaN,104;"},
		{"startsWithLoopNonASCII", "var s='\\u00e9\\u00e9ab', i, out=''; for(i=0;i<3;i++){ out+=s.startsWith('\\u00e9')+','+s.endsWith('ab')+','+s.startsWith('ab', 2)+';' } return out", "true,true,true;true,true,true;true,true,true;"},
		{"startsWithLoopNonASCIISearch", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.startsWith('\\u00e9')+','+s.endsWith('\\u00e9')+';' } return out", "false,false;false,false;false,false;"},
		{"sliceLoopEdges", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.slice(-2)+'|'+s.slice(1, undefined)+'|'+s.slice(NaN)+'|'+s.slice(0, Infinity)+'|'+s.slice(-Infinity)+';' } return out", "lo|ello|hello|hello|hello;lo|ello|hello|hello|hello;lo|ello|hello|hello|hello;"},
		{"substringLoopEdges", "var s='hello', i, out=''; for(i=0;i<3;i++){ out+=s.substring(NaN, 2)+'|'+s.substring(2, Infinity)+'|'+'['+s.substring(Infinity)+']'+';' } return out", "he|llo|[];he|llo|[];he|llo|[];"},
		{"trimLeftRightLoop", "var s='  hi  ', i, out=''; for(i=0;i<3;i++){ out+='['+s.trimLeft()+']'+'['+s.trimRight()+']'+',' } return out", "[hi  ][  hi],[hi  ][  hi],[hi  ][  hi],"},
		{"trimLeftWarmSwapToTrimEnd", "var s='  hi  ', out=''; out+='['+s.trimLeft()+']'; var orig=String.prototype.trimLeft; String.prototype.trimLeft=String.prototype.trimEnd; out+='|'+'['+s.trimLeft()+']'; String.prototype.trimLeft=orig; out+='|'+'['+s.trimLeft()+']'; return out", "[hi  ]|[  hi]|[hi  ]"},

		// slice / substring: argument conversion order and swaps.
		{"sliceWarmSwapToSubstring", "var s='hello', out=''; out+=s.slice(-1); var orig=String.prototype.slice; String.prototype.slice=String.prototype.substring; out+='|'+s.slice(-1); String.prototype.slice=orig; out+='|'+s.slice(-1); return out", "o|hello|o"},
		{"sliceObjectArgsOrder", "var s='hello', log='', o={valueOf:function(){ log+='a'; return 1 }}, p={valueOf:function(){ log+='b'; return 4 }}; var r=s.slice(o, p); return r+':'+log", "ell:ab"},
		{"sliceArgReplacesMethod", "var s='hello', orig=String.prototype.slice, o={valueOf:function(){ String.prototype.slice=function(a,b){return 'Z'}; return 1 }}; var r1=s.slice(o, 4); var r2=s.slice(1, 4); String.prototype.slice=orig; return r1+'|'+r2", "ell|Z"},
		{"substringSwapArgs", "var s='hello', a=4, b=1; return s.substring(a, b)", "ell"},
		{"sliceFloatArgs", "var s='hello', a=1.5, b=3.9; return s.slice(a, b)", "el"},
		{"sliceHugeArgs", "var s='hello', a=-2147483649, b=2147483648; return s.slice(a, b)", "hello"},

		// trim family: warm site, then premises change; rope and
		// non-ASCII receivers.
		{"trimWarmReplaceUser", "var s='  hi  ', out=''; out+=s.trim(); var orig=String.prototype.trim; String.prototype.trim=function(){return 'X'}; out+='|'+s.trim(); String.prototype.trim=orig; out+='|'+s.trim(); return out", "hi|X|hi"},
		{"trimWarmGetter", "var s='  hi  ', out=''; out+=s.trim(); Object.defineProperty(String.prototype, 'trim', {get: function(){ return function(){ return 'G' }; }, configurable: true}); out+='|'+s.trim(); delete String.prototype.trim; return out", "hi|G"},
		{"trimNonASCIIWhitespace", "var s='\\u00A0x\\u2003'; return s.trim()", "x"},
		{"trimRopeReceiver", "var a='  ab', b='cd  '; return (a+b).trim()", "abcd"},
		{"trimStartEndWarm", "var s='  hi  ', out=''; out+=s.trimStart()+'/'+s.trimEnd(); var orig=String.prototype.trimStart; String.prototype.trimStart=function(){return 'S'}; out+='|'+s.trimStart(); String.prototype.trimStart=orig; return out", "hi  /  hi|S"},
		{"trimConcatReceiver", "var w='word', padded='   '+w+'  \\t\\n'; return padded.trim()", "word"},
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

// TestStringSpecConcurrentRuntimes runs one compiled program whose
// startsWith call site is specialised (Issue #158) in several
// Runtimes at once. Half of the Runtimes swap
// String.prototype.startsWith for endsWith before running, so the
// shared site resolves a callee whose kind differs from the
// specialised kind and must fall back to the generic path with the
// swapped semantics. The specialised instruction adds no mutable
// state of its own (the kind is fixed at fuse time and resolution
// reuses the atomic memo of stackStrCall); run with -race this
// pins that property.
func TestStringSpecConcurrentRuntimes(t *testing.T) {
	prg, err := jswani.Compile("strspec-shared", `
function f() {
	var s = "hello", out = "", i;
	for (i = 0; i < 5; i++) { out += s.startsWith("he"); out += ","; }
	return out;
}
f();
`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	const (
		wantPlain   = "true,true,true,true,true,"
		wantSwapped = "false,false,false,false,false,"
	)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		swapped := g%2 == 1
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for n := 0; n < 20; n++ {
				r := jswani.New()
				if swapped {
					if _, err := r.RunString(`String.prototype.startsWith = String.prototype.endsWith;`); err != nil {
						t.Errorf("swap: %v", err)
						return
					}
				}
				v, err := r.RunProgram(prg)
				if err != nil {
					t.Errorf("run: %v", err)
					return
				}
				want := wantPlain
				if swapped {
					want = wantSwapped
				}
				if got := v.String(); got != want {
					t.Errorf("swapped=%v: got %q, want %q", swapped, got, want)
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
}
