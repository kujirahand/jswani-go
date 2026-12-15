package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringMethodFastPath checks the semantics of the fused string
// method call (stackStrCall, Issue #150). When the receiver is a
// string primitive and the callee resolved through the string IC is
// the standard String.prototype method, the call runs directly; any
// other shape must fall back to exactly the generic behaviour. Every
// body runs inside a function so the variables are real locals and
// the fused shapes form.
func TestStringMethodFastPath(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		// Basic fused calls.
		{"charCodeAt", "var s='hello', i=1; return String(s.charCodeAt(i))", "101"},
		{"charCodeAtLoop", "var s='abc', i, sum=0; for(i=0;i<3;i++){ sum+=s.charCodeAt(i) } return String(sum)", "294"},
		{"charAt", "var s='hello', i=4; return s.charAt(i)", "o"},
		{"codePointAt", "var s='a\\u{1F600}b', i=1; return String(s.codePointAt(i))", "128512"},
		{"atNegative", "var s='abc', i=-1; return s.at(i)", "c"},
		{"atOutOfRange", "var s='abc', i=5; return String(s.at(i))", "undefined"},
		{"indexOf", "var s='hello world', q='o'; return String(s.indexOf(q))", "4"},
		{"indexOfPos", "var s='hello world', q='o', p=5; return String(s.indexOf(q, p))", "7"},
		{"lastIndexOf", "var s='hello world', q='o'; return String(s.lastIndexOf(q))", "7"},
		{"includes", "var s='hello', q='ell'; return String(s.includes(q))", "true"},
		{"includesPos", "var s='hello', q='ell', p=3; return String(s.includes(q, p))", "false"},
		{"startsWith", "var s='hello', q='he'; return String(s.startsWith(q))", "true"},
		{"startsWithPos", "var s='hello', q='ll', p=2; return String(s.startsWith(q, p))", "true"},
		{"endsWith", "var s='hello', q='lo'; return String(s.endsWith(q))", "true"},
		{"endsWithPos", "var s='hello', q='ell', p=4; return String(s.endsWith(q, p))", "true"},
		{"slice", "var s='hello world', a=6, b=11; return s.slice(a, b)", "world"},
		{"sliceNegative", "var s='hello', a=-3; return s.slice(a)", "llo"},
		{"sliceOneArg", "var s='hello', a=2; return s.slice(a)", "llo"},
		{"substring", "var s='hello world', a=6, b=11; return s.substring(a, b)", "world"},
		{"substringSwap", "var s='hello', a=4, b=1; return s.substring(a, b)", "ell"},
		{"trimBasic", "var s='  hi  '; return s.trim()", "hi"},
		{"trimStartEnd", "var s='  hi  '; return s.trimStart()+'|'+s.trimEnd()", "hi  |  hi"},
		{"trimLeftRightAlias", "var s='  hi  '; return s.trimLeft()+'|'+s.trimRight()", "hi  |  hi"},
		{"toUpper", "var s='aBc12'; return s.toUpperCase()", "ABC12"},
		{"toLower", "var s='AbC12'; return s.toLowerCase()", "abc12"},
		{"elemReceiver", "var a=['hello'], i=0; return String(a[i].charCodeAt(1))", "101"},
		{"elemArg", "var s='hello world', a=['o w'], i=0; return String(s.indexOf(a[i]))", "4"},
		{"chainedCall", "var s='hello'; return String(s.slice(1).charCodeAt(0))", "101"},
		{"unicodeReceiver", "var s='\\u00e9\\u00e8', i=1; return String(s.charCodeAt(i))", "232"},
		{"concatReceiver", "var a='he', b='llo', i=4; return String((a+b).charCodeAt(i))", "111"},

		// Argument conversion edges: shapes outside the pure subset
		// must fall back and convert exactly like the generic path.
		{"charCodeAtNoArg", "var s='abc'; return String(s.charCodeAt())", "97"},
		{"charCodeAtFloat", "var s='abc', i=1.9; return String(s.charCodeAt(i))", "98"},
		{"charCodeAtNegative", "var s='abc', i=-1; return String(s.charCodeAt(i))", "NaN"},
		{"charCodeAtAtLength", "var s='abc', i, sum=0; for(i=0;i<4;i++){ sum+=s.charCodeAt(i) } return String(sum)", "NaN"},
		{"charAtAtLength", "var s='abc', i, out=''; for(i=0;i<4;i++){ out+=s.charAt(i) } return out", "abc"},
		{"charCodeAtStringArg", "var s='abc', i='1'; return String(s.charCodeAt(i))", "98"},
		{"charCodeAtNullArg", "var s='abc', i=null; return String(s.charCodeAt(i))", "97"},
		{"charCodeAtObjectArg", "var s='abc', o={valueOf:function(){return 2}}; return String(s.charCodeAt(o))", "99"},
		{"indexOfObjectArg", "var s='aXb', o={toString:function(){return 'X'}}; return String(s.indexOf(o))", "1"},
		{"indexOfRegExpArg", "var s='abc', q=/b/; return String(s.indexOf(q))", "-1"},
		{"includesRegExpThrows", "var s='abc', q=/b/; try { s.includes(q); return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"sliceObjectArgs", "var s='hello', o={valueOf:function(){return 1}}, p={valueOf:function(){return 4}}; return s.slice(o, p)", "ell"},
		{"sliceUndefinedEnd", "var s='hello', a=1, b; return s.slice(a, b)", "ello"},

		// A replaced prototype method must be honoured: the callee
		// identity check fails and the generic path runs it.
		{"prototypeOverride", "var orig=String.prototype.charCodeAt; String.prototype.charCodeAt=function(i){return 42}; var s='abc', i=0, r=s.charCodeAt(i); String.prototype.charCodeAt=orig; return String(r)", "42"},
		{"prototypeOverrideTrim", "var orig=String.prototype.trim; String.prototype.trim=function(){return 'X'}; var s=' a ', r=s.trim(); String.prototype.trim=orig; return r", "X"},
		{"swapToOtherMethod", "String.prototype.charCodeAt = String.prototype.charAt; var s='abc', i=1; return s.charCodeAt(i)", "b"},
		{"deletePrototype", "var s='abc', i=0; delete String.prototype.charCodeAt; try { s.charCodeAt(i); return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"getterPrototype", "Object.defineProperty(String.prototype, 'charCodeAt', {get: function(){ return function(i){ return 42 }; }, configurable: true}); var s='abc', i=0; return String(s.charCodeAt(i))", "42"},
		{"ownPropertyOnWrapper", "var s=new String('abc'); return String(s.charCodeAt(1))", "98"},
		{"callOnNumber", "var f=String.prototype.charCodeAt, n=123; try { return String(f.call(n, 0)) } catch (e) { return 'err' }", "49"},
		{"extractedMethod", "var s='abc', f=s.charCodeAt; try { f(0); return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},

		// TDZ receiver must throw, not fall through silently.
		{"tdzReceiver", "try { s.charCodeAt(0); let s='abc'; return 'no' } catch (e) { return e instanceof ReferenceError ? 'RE' : 'other' }", "RE"},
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

// TestTrimASCIIWhitespace guards the ASCII byte-scan trim (Issue
// #150): every ASCII whitespace byte must trim, and non-ASCII
// whitespace must keep working through the general path.
func TestTrimASCIIWhitespace(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"allASCIIWhitespace", "var s='\\t\\n\\v\\f\\r x \\t\\n\\v\\f\\r '; return s.trim()", "x"},
		{"carriageReturn", "var s='\\r\\n x \\r'; return s.trim()", "x"},
		{"crOnlyStart", "var s='\\rx\\r'; return s.trimStart()", "x\r"},
		{"crOnlyEnd", "var s='\\rx\\r'; return s.trimEnd()", "\rx"},
		{"onlyWhitespace", "var s=' \\t\\r\\n '; return '['+s.trim()+']'", "[]"},
		{"emptyString", "var s=''; return '['+s.trim()+']'", "[]"},
		{"noWhitespace", "var s='abc'; return s.trim()", "abc"},
		{"innerKept", "var s=' a b '; return s.trim()", "a b"},
		{"nbspUnicode", "var s='\\u00a0x\\u00a0'; return s.trim()", "x"},
		{"emSpaceUnicode", "var s='\\u2003x\\u2003'; return s.trim()", "x"},
		{"bomUnicode", "var s='\\ufeffx'; return s.trim()", "x"},
		{"mixedASCIIAndNBSP", "var s=' \\u00a0x\\u00a0 '; return s.trim()", "x"},
		{"loopForm", "var a=['  a ','\\tb\\n','\\rc\\r'], i, out=''; for(i=0;i<3;i++){ out+=a[i].trim() } return out", "abc"},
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

// TestConcatChain3 checks the fused `a + b + c` string concatenation
// chain (Issue #150): three flat ASCII strings build in one
// allocation; anything else replays the original adds in order.
func TestConcatChain3(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"localsChain", "var x='mid'; return 'a'+x+'b'", "amidb"},
		{"constChain", "var x='m'; return 'pre-'+x+'-post'", "pre-m-post"},
		{"elemMiddle", "var a=['m'], i=0; return 'a'+a[i]+'b'", "amb"},
		{"numbersFirst", "var x='x'; return String(1+2+x)", "3x"},
		{"stringThenNumbers", "var x='x'; return x+1+2", "x12"},
		{"numberMiddle", "var n=5; return 'a'+n+'b'", "a5b"},
		{"unicodeOperands", "var x='\\u3042'; return 'a'+x+'b'", "a\u3042b"},
		{"objectMiddle", "var log=[]; var o={toString:function(){log.push('t'); return 'O'}}; var r='a'+o+'b'; return r+','+log.join()", "aOb,t"},
		{"objectFirst", "var o={toString:function(){return 'O'}}; return o+'a'+'b'", "Oab"},
		{"undefinedMiddle", "var u; return 'a'+u+'b'", "aundefinedb"},
		{"nullMiddle", "var n=null; return 'a'+n+'b'", "anullb"},
		{"boolMiddle", "var b=true; return 'a'+b+'b'", "atrueb"},
		{"ropeOperand", "var big='x'.repeat(50)+'y'; var r=big+'a'+'b'; return String(r.length)+','+r.charAt(50)", "53,y"},
		{"longerChain", "var x='m'; return 'a'+x+'b'+'c'", "ambc"},
		{"accessorMiddle", "var a=[]; Object.defineProperty(a,'0',{get:function(){return 'G'},configurable:true}); a.length=1; return 'a'+a[0]+'b'", "aGb"},
		{"loopChain", "var a=['x','y'], i, out=''; for(i=0;i<2;i++){ out+='['+a[i]+']' } return out", "[x][y]"},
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

// TestStreamingReplace checks the streaming global replace and the
// chunked match collection (Issue #150): patterns without capture
// groups and a '$'-free replacement build directly from the scan;
// group patterns fall back to the general path with identical
// results.
func TestStreamingReplace(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"basic", "var s='hello world'; return s.replace(/o/g, '0')", "hell0 w0rld"},
		{"manyMatchesChunked", "var s='a'.repeat(1000); var r=s.replace(/a/g,'b'); return String(r.length)+','+r.charAt(0)+','+r.charAt(999)", "1000,b,b"},
		{"matchManyChunked", "var s='a,'.repeat(500); return String(s.match(/a/g).length)", "500"},
		{"noMatch", "var s='abc'; return s.replace(/x/g, 'y')", "abc"},
		{"emptyMatch", "var s='abc'; return s.replace(/x*/g, '-')", "-a-b-c-"},
		{"emptyMatchAtEnd", "var s='ab'; return s.replace(/b*/g, '-')", "-a--"},
		{"groupPatternFallback", "var s='ab ab'; return s.replace(/(a)(b)/g, 'X')", "X X"},
		{"groupDollarGeneric", "var s='ab'; return s.replace(/(a)(b)/g, '$2$1')", "ba"},
		{"dollarAmpGeneric", "var s='aaa'; return s.replace(/a/g, '$&$&')", "aaaaaa"},
		{"stickyGlobal", "var s='aaab'; return s.replace(/a/gy, 'b')", "bbbb"},
		{"unicodeSubject", "var s='\\u3042a\\u3042a'; return s.replace(/a/g, 'X')", "\u3042X\u3042X"},
		{"surrogateSubject", "var s='\\u{1F600}a\\u{1F600}a'; return s.replace(/a/g, 'X')", "😀X😀X"},
		{"unicodeFlagPattern", "var s='a\\u{1F600}b\\u{1F600}'; return s.replace(/\\uD83D\\uDE00/gu, 'X')", "aXbX"},
		{"caseInsensitive", "var s='AaAa'; return s.replace(/a/gi, 'b')", "bbbb"},
		{"lastIndexReset", "var rx=/a/g; rx.lastIndex=2; var r='aaa'.replace(rx,'b'); return r+','+String(rx.lastIndex)", "bbb,0"},
		{"legacyProps", "var r='abc'.replace(/b/g,'X'); return r+','+RegExp['$&']+','+RegExp['$`']+','+RegExp[\"$'\"]", "aXc,b,a,c"},
		{"replacementLonger", "var s='aXaXa'; return s.replace(/X/g, 'XYZ')", "aXYZaXYZa"},
		{"nonGlobalUnchanged", "var s='aaa'; return s.replace(/a/, 'b')", "baa"},
		{"charClass", "var s='a1b2c3'; return s.replace(/[0-9]/g, '#')", "a#b#c#"},
		{"wordBoundary", "var s='the cat sat'; return s.replace(/\\b\\w{3}\\b/g, 'X')", "X X X"},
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
