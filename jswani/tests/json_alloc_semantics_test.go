package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestJSONAllocSemantics pins the JSON.parse / JSON.stringify semantics
// that the allocation reductions in issue #5 candidate 3 must preserve:
// key order (including integer-like keys and duplicate keys), circular
// detection, toJSON, replacer/reviver, deep nesting, large arrays and
// objects, string escaping and number formatting.
func TestJSONAllocSemantics(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"keyOrder", `return JSON.stringify({b:1,a:2,c:3})`, `{"b":1,"a":2,"c":3}`},
		{"intLikeKeyOrder", `return JSON.stringify({"2":1,"1":2,"10":3,x:4})`, `{"1":2,"2":1,"10":3,"x":4}`},
		{"dupKeysParse", `var o=JSON.parse('{"a":1,"b":2,"a":3}'); return JSON.stringify(o)`, `{"a":3,"b":2}`},
		{"nestedOrder", `return JSON.stringify({z:{y:1,x:2},a:[{q:1,p:2}]})`, `{"z":{"y":1,"x":2},"a":[{"q":1,"p":2}]}`},
		{"arrayOrder", `return JSON.stringify([3,1,2])`, `[3,1,2]`},
		{"emptyContainers", `return JSON.stringify({a:{},b:[],c:[[]]})`, `{"a":{},"b":[],"c":[[]]}`},
		{"escapes", `return JSON.stringify("a\"b\\c\bd\te\nf\fg\rhi")`, `"a\"b\\c\bd\te\nf\fg\rh\u0001i"`},
		{"unicodeValue", `return JSON.stringify({s:"héllo→"})`, `{"s":"héllo→"}`},
		{"unicodeKeyParse", `var o=JSON.parse('{"\\u00e9":1}'); return Object.keys(o)[0] + ':' + o['é']`, `é:1`},
		{"surrogatePair", `return JSON.parse('"\\ud83d\\ude00"').length + ':' + JSON.stringify("😀")`, `2:"😀"`},
		{"loneSurrogate", `return JSON.stringify("\ud800")`, `"\ud800"`},
		{"numbers", `return JSON.stringify([0,-0,1.5,1e21,123456789,0.1,-42])`, `[0,0,1.5,1e+21,123456789,0.1,-42]`},
		{"nonFinite", `return JSON.stringify([NaN,Infinity,-Infinity])`, `[null,null,null]`},
		{"parseNumbers", `var a=JSON.parse('[1,-2.5,3e2,0]'); return a.join(',')`, `1,-2.5,300,0`},
		{"toJSON", `var o={a:1,toJSON:function(k){return {key:k,inner:2}}}; return JSON.stringify({wrap:o})`, `{"wrap":{"key":"wrap","inner":2}}`},
		{"toJSONDate", `return JSON.stringify(new Date(0))`, `"1970-01-01T00:00:00.000Z"`},
		{"replacerFn", `return JSON.stringify({a:1,b:2},function(k,v){return typeof v==='number'?v*10:v})`, `{"a":10,"b":20}`},
		{"replacerArray", `return JSON.stringify({a:1,b:2,c:3},['c','a'])`, `{"c":3,"a":1}`},
		{"replacerArrayDup", `return JSON.stringify({a:1,b:2},['a','a','b'])`, `{"a":1,"b":2}`},
		{"reviver", `var o=JSON.parse('{"a":{"b":2}}',function(k,v){return typeof v==='number'?v+1:v}); return o.a.b`, `3`},
		{"reviverDelete", `var o=JSON.parse('{"a":1,"b":2}',function(k,v){return k==='a'?undefined:v}); return JSON.stringify(o)`, `{"b":2}`},
		{"gapNumber", `return JSON.stringify({a:[1]},null,2)`, "{\n  \"a\": [\n    1\n  ]\n}"},
		{"gapString", `return JSON.stringify({a:1},null,'--')`, "{\n--\"a\": 1\n}"},
		{"undefinedSkipped", `return JSON.stringify({a:undefined,b:function(){},c:Symbol(),d:1})`, `{"d":1}`},
		{"undefinedInArray", `return JSON.stringify([undefined,function(){},Symbol()])`, `[null,null,null]`},
		{"nestedArrays", `return JSON.stringify([[1,[2,[3]]],[]])`, `[[1,[2,[3]]],[]]`},
		{"parseWhitespace", `var o=JSON.parse('  {  "a" : [ 1 , 2 ] }  '); return JSON.stringify(o)`, `{"a":[1,2]}`},
		{"parseScalars", `return [JSON.parse('true'),JSON.parse('null'),JSON.parse('"x"'),JSON.parse('-7')].join(',')`, `true,,x,-7`},
		{"stringObjectBoxed", `return JSON.stringify([new String('s'),new Number(4),new Boolean(false)])`, `["s",4,false]`},
		{"deepNest", `var s='{"a":'.repeat(200)+'1'+'}'.repeat(200); var o=JSON.parse(s); var d=0; while(o&&typeof o==='object'){d++; o=o.a} return d+':'+JSON.stringify(JSON.parse(s)).length`, `200:` + "1201"},
		{"largeArray", `var a=[]; for(var i=0;i<5000;i++)a.push(i); var t=JSON.stringify(a); var b=JSON.parse(t); return b.length+':'+b[4999]+':'+t.length`, `5000:4999:23891`},
		{"largeObject", `var o={}; for(var i=0;i<2000;i++)o['k'+i]=i; var t=JSON.stringify(o); var p=JSON.parse(t); return Object.keys(p).length+':'+p.k1999+':'+Object.keys(p)[0]`, `2000:1999:k0`},
		{"manySmallArrays", `var a=[]; for(var i=0;i<100;i++)a.push([i,i+1]); return JSON.stringify(JSON.parse(JSON.stringify(a)))===JSON.stringify(a)`, `true`},
		{"gettersDuringStringify", `var o={get a(){return 5},b:2}; return JSON.stringify(o)`, `{"a":5,"b":2}`},
		{"nonEnumerableSkipped", `var o={a:1}; Object.defineProperty(o,'hidden',{value:9,enumerable:false}); return JSON.stringify(o)`, `{"a":1}`},
		{"keyMutationDuringStringify", `var o={a:1,b:2}; var s=JSON.stringify(o,function(k,v){if(k==='a'){o.c=3} return v}); return s`, `{"a":1,"b":2}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("function main(){" + tc.body + "}")
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			_ = v
			out, err := r.RunString("main()")
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			if got := out.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestJSONAllocSemanticsErrors checks error behaviour is unchanged.
func TestJSONAllocSemanticsErrors(t *testing.T) {
	tests := []struct{ name, body string }{
		{"circularObject", `var o={}; o.self=o; JSON.stringify(o)`},
		{"circularArray", `var a=[]; a.push(a); JSON.stringify(a)`},
		{"circularDeep", `var o={a:{b:{}}}; o.a.b.root=o; JSON.stringify(o)`},
		{"bigint", `JSON.stringify(10n)`},
		{"parseTrailing", `JSON.parse('{"a":1} x')`},
		{"parseBadToken", `JSON.parse('{oops}')`},
		{"parseUnterminated", `JSON.parse('[1,2')`},
		{"parseEmpty", `JSON.parse('')`},
		{"parseSingleQuote", `JSON.parse("{'a':1}")`},
		{"parseTrailingComma", `JSON.parse('[1,]')`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			_, err := r.RunString(tc.body)
			if err == nil {
				t.Fatalf("expected error, got none")
			}
			if !strings.Contains(err.Error(), "SyntaxError") && !strings.Contains(err.Error(), "TypeError") {
				t.Errorf("unexpected error type: %v", err)
			}
		})
	}
}

// TestJSONSharedButNotCircular: the same object referenced twice (not a
// cycle) must stringify fully at both positions — this exercises the
// per-depth key-slice reuse in jo().
func TestJSONSharedButNotCircular(t *testing.T) {
	r := jswani.New()
	out, err := r.RunString(`
		var shared = {x: 1, y: 2};
		var root = {a: shared, b: {c: shared, d: [shared]}};
		JSON.stringify(root)`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":{"x":1,"y":2},"b":{"c":{"x":1,"y":2},"d":[{"x":1,"y":2}]}}`
	if got := out.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
