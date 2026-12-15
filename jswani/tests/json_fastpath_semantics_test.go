package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestJSONFastPathSemantics pins the JSON.parse / JSON.stringify semantics
// that the Issue #154 fast paths must preserve: direct slot iteration in
// stringify (shape-mode objects and dense arrays), one-shot object
// construction in the scanner, and the stringify buffer reuse. These cases
// are chosen to fall off the fast paths in specific ways (index-like keys,
// accessors, holes, prototype pollution, mutation during stringify,
// re-entrant stringify) and must behave exactly like the generic paths.
func TestJSONFastPathSemantics(t *testing.T) {
	tests := []struct{ name, body, want string }{
		// Object with integer-like keys: enumeration must put them first in
		// ascending numeric order (generic path), not insertion order.
		{"indexKeyOrder", `return JSON.stringify({"2":"b","1":"a","10":"c",z:1})`, `{"1":"a","2":"b","10":"c","z":1}`},
		{"mixedIndexKeys", `var o={}; o.b=1; o["3"]="c"; o.a=2; o["1"]="a"; return JSON.stringify(o)`, `{"1":"a","3":"c","b":1,"a":2}`},
		// Getter on an own property must be invoked.
		{"ownGetter", `var o={a:1}; Object.defineProperty(o,'g',{enumerable:true,get:function(){return 42}}); return JSON.stringify(o)`, `{"a":1,"g":42}`},
		// Non-enumerable own property stored with non-default attributes
		// must be skipped; a writable-but-not-configurable data property
		// must be included.
		{"nonEnumAndAttrs", `var o={a:1}; Object.defineProperty(o,'h',{value:9,enumerable:false,writable:true,configurable:true}); Object.defineProperty(o,'k',{value:5,enumerable:true,writable:true,configurable:false}); return JSON.stringify(o)`, `{"a":1,"k":5}`},
		// Getter returning undefined omits the property.
		{"getterUndefined", `var o={a:1}; Object.defineProperty(o,'g',{enumerable:true,get:function(){return undefined}}); return JSON.stringify(o)`, `{"a":1}`},
		// A toJSON on a child that deletes a later sibling key of the parent:
		// the deleted key must be omitted (the parent read must stay live).
		{"toJSONDeletesSibling", `var o={a:{toJSON:function(){delete o.c; return 1}}, b:2, c:3}; return JSON.stringify(o)`, `{"a":1,"b":2}`},
		// A toJSON on a child that adds a key to the parent: the new key is
		// not part of the enumeration and must not appear.
		{"toJSONAddsSibling", `var o={a:{toJSON:function(){o.z=9; return 1}}, b:2}; return JSON.stringify(o)`, `{"a":1,"b":2}`},
		// A toJSON that deletes the last sibling and adds a different key:
		// the added key reuses the vacated slot, so a stale slot read would
		// print the new value under the deleted key's name.
		{"toJSONDeletesLastAndAdds", `var o={a:{toJSON:function(){delete o.c; o.d=99; return 1}}, b:2, c:3}; return JSON.stringify(o)`, `{"a":1,"b":2}`},
		// Re-entrant stringify inside toJSON must not corrupt the outer
		// output (buffer reuse must be re-entrancy safe).
		{"reentrantStringify", `var inner={x:[1,2]}; var o={a:{toJSON:function(){return JSON.stringify(inner)}}, b:2}; return JSON.stringify(o)`, `{"a":"{\"x\":[1,2]}","b":2}`},
		// Sparse array: holes serialize as null.
		{"arrayHoles", `var a=[1,,3]; a.length=5; return JSON.stringify(a)`, `[1,null,3,null,null]`},
		// A hole must consult the prototype chain: Array.prototype index
		// property shows through.
		{"arrayHolePrototype", `Array.prototype[1]='P'; var a=[0,,2]; var s=JSON.stringify(a); delete Array.prototype[1]; return s`, `[0,"P",2]`},
		// Same, with the hole made by delete on a dense array (the hole
		// stays inside the dense storage, exercising the dense fast path's
		// hole check).
		{"arrayHolePrototypeDense", `Array.prototype[1]='P'; var a=[0,1,2]; delete a[1]; var s=JSON.stringify(a); delete Array.prototype[1]; return s`, `[0,"P",2]`},
		// Accessor element in an array must be invoked.
		{"arrayAccessorElement", `var a=[1,2]; Object.defineProperty(a,'0',{get:function(){return 7}}); return JSON.stringify(a)`, `[7,2]`},
		// Array element with non-default attributes is still a data value.
		{"arrayAttrElement", `var a=[1,2]; Object.defineProperty(a,'1',{value:8,enumerable:true,writable:false,configurable:false}); return JSON.stringify(a)`, `[1,8]`},
		// Extra named properties on an array are not serialized.
		{"arrayNamedProps", `var a=[1,2]; a.foo=3; return JSON.stringify(a)`, `[1,2]`},
		// Parse: duplicate keys keep first position, last value.
		{"parseDupKeys", `var o=JSON.parse('{"a":1,"b":2,"a":3,"c":4,"b":5}'); return JSON.stringify(o)`, `{"a":3,"b":5,"c":4}`},
		// Parse: object with integer-like keys only.
		{"parseIndexKeys", `var o=JSON.parse('{"2":"b","1":"a"}'); return JSON.stringify(o)`, `{"1":"a","2":"b"}`},
		// Parse: object with more than 64 keys (over the shape limit).
		{"parseManyKeys", `var s='{'; for(var i=0;i<100;i++){ if(i)s+=','; s+='"k'+i+'":'+i; } s+='}'; var o=JSON.parse(s); return Object.keys(o).length+':'+o.k0+':'+o.k99`, `100:0:99`},
		// Parse: object between 4 and 64 keys exercises the overflow slots.
		{"parseOverflowKeys", `var o=JSON.parse('{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8}'); return JSON.stringify(o)`, `{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8}`},
		// Parse: parsed object stays fully mutable and extensible.
		{"parseResultMutable", `var o=JSON.parse('{"a":1,"b":2,"c":3,"d":4,"e":5}'); o.f=6; delete o.b; o.a=10; return JSON.stringify(o)+':'+Object.keys(o).join(',')`, `{"a":10,"c":3,"d":4,"e":5,"f":6}:a,c,d,e,f`},
		// Parse: nested containers built from the shared scratch stack must
		// not alias each other.
		{"parseNestedNoAlias", `var o=JSON.parse('[[1,2],[3,4],{"x":[5]}]'); o[0][0]=99; return JSON.stringify(o)`, `[[99,2],[3,4],{"x":[5]}]`},
		// Parse: empty containers.
		{"parseEmpty", `return JSON.stringify(JSON.parse('{"a":[],"b":{},"c":[{}]}'))`, `{"a":[],"b":{},"c":[{}]}`},
		// Parse: large flat array round trip (scratch stack growth).
		{"parseLargeArray", `var s='['; for(var i=0;i<3000;i++){ if(i)s+=','; s+=i; } s+=']'; var a=JSON.parse(s); return a.length+':'+a[2999]`, `3000:2999`},
		// Stringify: object whose prototype has a getter for a missing key
		// must not be consulted for own keys.
		{"protoGetterNotConsulted", `function P(){}; Object.defineProperty(P.prototype,'b',{get:function(){return 1}}); var o=new P(); o.a=1; return JSON.stringify(o)`, `{"a":1}`},
		// Stringify: dictionary-mode object (many keys added dynamically).
		{"dictObject", `var o={}; for(var i=0;i<200;i++) o['k'+i]=i; return JSON.stringify(o).length+':'+o.k199`, `1981:199`},
		// Stringify with gap over the fast paths.
		{"gapFastPaths", `return JSON.stringify({a:[1,{b:2}]},null,1)`, "{\n \"a\": [\n  1,\n  {\n   \"b\": 2\n  }\n ]\n}"},
		// toJSON on Object.prototype applies to plain objects.
		{"protoToJSON", `Object.prototype.toJSON=function(k){return 'P'+k}; var s=JSON.stringify({a:{}}); delete Object.prototype.toJSON; return s`, `"P"`},
		{"protoToJSONNested", `Object.prototype.toJSON=function(k){return k==='a'?'hit':this}; var s=JSON.stringify({a:{}}); delete Object.prototype.toJSON; return s`, `{"a":"hit"}`},
		// toJSON on Array.prototype applies to arrays.
		{"arrayProtoToJSON", `Array.prototype.toJSON=function(k){return 'A'+k}; var s=JSON.stringify({a:[1]}); delete Array.prototype.toJSON; return s`, `{"a":"Aa"}`},
		// A toJSON that installs Object.prototype.toJSON while serializing:
		// later siblings must observe it (the lookup skip turns off once
		// user code has run).
		{"toJSONInstallsProtoToJSON", `var first={toJSON:function(){Object.prototype.toJSON=function(k){return 'L'+k}; return 1}}; var s=JSON.stringify({a:first,b:{}}); delete Object.prototype.toJSON; return s`, `{"a":1,"b":"Lb"}`},
		// A getter (not a toJSON) that installs Object.prototype.toJSON
		// while serializing: a later shape-bearing sibling must observe
		// it, so the toJSON lookup skip must re-examine the prototype
		// chain instead of trusting a snapshot from the start of the call.
		{"getterInstallsObjProtoToJSON", `var o={}; Object.defineProperty(o,'a',{enumerable:true,get:function(){Object.prototype.toJSON=function(k){return 'L'+k}; return 1}}); o.b={x:1}; var s=JSON.stringify(o); delete Object.prototype.toJSON; return s`, `{"a":1,"b":"Lb"}`},
		// Same, installing Array.prototype.toJSON with an array sibling.
		{"getterInstallsArrProtoToJSON", `var o={}; Object.defineProperty(o,'a',{enumerable:true,get:function(){Array.prototype.toJSON=function(k){return 'A'+k}; return 1}}); o.b=[1]; var s=JSON.stringify(o); delete Array.prototype.toJSON; return s`, `{"a":1,"b":"Ab"}`},
		// Object.prototype.toJSON also applies to array siblings, because
		// the array prototype chain includes Object.prototype.
		{"getterInstallsObjProtoToJSONArrSibling", `var o={}; Object.defineProperty(o,'a',{enumerable:true,get:function(){Object.prototype.toJSON=function(k){return 'L'+k}; return 1}}); o.b=[1]; var s=JSON.stringify(o); delete Object.prototype.toJSON; return s`, `{"a":1,"b":"Lb"}`},
		// An element's toJSON grows the array past the dense threshold,
		// migrating it to sparse storage, and writes a later element: the
		// dense fast path must notice the storage replacement and read
		// the new value, not the stale dense copy.
		{"denseToSparseMigrationWrite", `var a=[{toJSON:function(){a[10000]=1; a[2]='x'; return 0}},1,2]; return JSON.stringify(a)`, `[0,1,"x"]`},
		// Same migration, deleting a later element instead: it must
		// serialize as null, not as the stale dense value.
		{"denseToSparseMigrationDelete", `var a=[{toJSON:function(){a[10000]=1; delete a[2]; return 0}},1,2]; return JSON.stringify(a)`, `[0,1,null]`},
		// A stringify that throws (here from a toJSON) must leave the
		// runtime's buffer/depth state clean for the next call.
		{"stringifyAfterThrow", `var bad={toJSON:function(){throw new Error('x')}}; try{ JSON.stringify(bad); }catch(e){} return JSON.stringify({a:[1,2]})`, `{"a":[1,2]}`},
		// toJSON via a custom prototype (class instance) must be found.
		{"classProtoToJSON", `function C(){}; C.prototype.toJSON=function(k){return 'C'+k}; return JSON.stringify({a:new C()})`, `{"a":"Ca"}`},
		// Null-prototype object serializes its own properties.
		{"nullProtoObject", `var o=Object.create(null); o.a=1; o.b=[2]; return JSON.stringify(o)`, `{"a":1,"b":[2]}`},
		// Own toJSON added after other properties (shape records the slot).
		{"ownToJSONLate", `var o={a:1}; o.toJSON=function(k){return 'own'}; return JSON.stringify({w:o})`, `{"w":"own"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			if _, err := r.RunString("function main(){" + tc.body + "}"); err != nil {
				t.Fatalf("run: %v", err)
			}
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
