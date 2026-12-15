package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestObjectAccessFastPathSemantics pins the semantics that the Issue #160
// fast paths must preserve: a direct own-property loop in
// Object.values/Object.entries for plain base objects, bulk-constructed
// entry pair arrays, a visited-name list instead of a hash set in for-in
// enumeration, and a direct own-data read for dynamic string keys. The
// cases are chosen to fall off the fast paths in specific ways (getters
// that mutate the object mid-iteration, deletions, prototype accessors,
// dictionary mode, shape changes at a warm site) and must behave exactly
// like the generic paths.
func TestObjectAccessFastPathSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- Object.values / Object.entries: key order ---
		// Integer-like keys come first in ascending order, then string
		// keys in insertion order.
		{"valuesKeyOrder", `
var o = {b: 1, "2": 2, a: 3, "1": 4};
Object.values(o).join(",");`, "4,2,1,3"},
		{"entriesKeyOrder", `
var o = {b: 1, "2": 2, a: 3, "1": 4};
Object.entries(o).map(function (p) { return p[0] + "=" + p[1]; }).join(",");`, "1=4,2=2,b=1,a=3"},
		// --- getters ---
		// A getter runs with the object as receiver, in key order, and
		// its result is used.
		{"valuesGetterOrder", `
var log = [];
var o = {a: 1};
Object.defineProperty(o, "g", { enumerable: true, get: function () { log.push("g"); return this.a + 10; } });
Object.defineProperty(o, "h", { enumerable: true, get: function () { log.push("h"); return 5; } });
var vs = Object.values(o);
log.join(",") + "|" + vs.join(",");`, "g,h|1,11,5"},
		// A getter that deletes a later key: the deleted key is skipped.
		{"valuesGetterDeletesLaterKey", `
var o = {a: 1, b: 2, c: 3};
Object.defineProperty(o, "a", { enumerable: true, get: function () { delete o.c; return 1; } });
Object.values(o).join(",");`, "1,2"},
		// A getter that adds a new key: the snapshot does not include it.
		{"valuesGetterAddsKey", `
var o = {a: 1, b: 2};
Object.defineProperty(o, "a", { enumerable: true, get: function () { o.zzz = 99; return 1; } });
Object.values(o).join(",") + "|" + o.zzz;`, "1,2|99"},
		// A getter that makes a later key non-enumerable: the live
		// descriptor check at that key's turn skips it.
		{"valuesGetterMakesNonEnumerable", `
var o = {a: 1, b: 2};
Object.defineProperty(o, "a", { enumerable: true, get: function () {
  Object.defineProperty(o, "b", { enumerable: false });
  return 1;
} });
Object.values(o).join(",");`, "1"},
		// A setter-only accessor reads as undefined.
		{"valuesSetterOnly", `
var o = {a: 1};
Object.defineProperty(o, "s", { enumerable: true, set: function (v) { } });
var vs = Object.values(o);
vs.length + "|" + (vs[1] === undefined);`, "2|true"},
		// A throwing getter propagates out of Object.entries.
		{"entriesGetterThrows", `
var o = {a: 1};
Object.defineProperty(o, "boom", { enumerable: true, get: function () { throw new RangeError("x"); } });
var out;
try { Object.entries(o); out = "no-throw"; } catch (e) { out = e.name; }
out;`, "RangeError"},
		// --- enumerability and own-ness ---
		// Non-enumerable own properties and symbol keys are excluded;
		// prototype properties are never included (own only).
		{"valuesOwnOnly", `
function P() {}
P.prototype.inherited = 7;
var o = new P();
o.a = 1;
Object.defineProperty(o, "hidden", { value: 2, enumerable: false });
o[Symbol("s")] = 3;
Object.values(o).join(",") + "|" + Object.entries(o).length;`, "1|1"},
		// Dictionary mode (more than 64 properties): order and values,
		// including integer-key sorting applied at enumeration time.
		{"valuesDictMode", `
var o = {};
for (var i = 0; i < 100; i++) { o["k" + i] = i; }
o["5"] = "five";
var vs = Object.values(o);
vs.length + "|" + vs[0] + "|" + vs[1] + "|" + vs[6];`, "101|five|0|5"},
		{"entriesDictMode", `
var o = {};
for (var i = 0; i < 70; i++) { o["k" + i] = i * 2; }
var es = Object.entries(o);
es.length + "|" + es[0][0] + "=" + es[0][1] + "|" + es[69][0] + "=" + es[69][1];`, "70|k0=0|k69=138"},
		// Frozen objects still read fine.
		{"valuesFrozen", `
var o = Object.freeze({a: 1, b: 2});
Object.values(o).join(",");`, "1,2"},
		// Arrays take the generic path; holes are skipped.
		{"valuesArrayHoles", `
Object.values([1, , 3]).join(",") + "|" + Object.entries([1, , 3]).length;`, "1,3|2"},
		// --- entries pair arrays ---
		// Pairs are real, distinct arrays with Array.prototype, and
		// mutating one does not affect the others or the source.
		{"entriesPairShape", `
var o = {a: 1, b: 2};
var es = Object.entries(o);
var ok = Array.isArray(es[0]) && Array.isArray(es[1]) && es[0] !== es[1] &&
  Object.getPrototypeOf(es[0]) === Array.prototype && es[0].length === 2;
es[0][1] = 99;
ok + "|" + es[0].join("=") + "|" + es[1].join("=") + "|" + o.a;`, "true|a=99|b=2|1"},
		// Appending to a pair array reallocates instead of corrupting
		// its neighbour (the pair storage must not be shared past its
		// length).
		{"entriesPairAppendIsolation", `
var o = {a: 1, b: 2, c: 3};
var es = Object.entries(o);
es[0].push("extra");
es.map(function (p) { return p.join("="); }).join(",") + "|" + es[0].length;`, "a=1=extra,b=2,c=3|3"},
		// --- for-in: visited names across the prototype chain ---
		// An own non-enumerable property shadows an enumerable
		// prototype property of the same name.
		{"forInShadowNonEnumerable", `
function P() {}
P.prototype.shared = 1;
P.prototype.protoOnly = 2;
var o = new P();
Object.defineProperty(o, "shared", { value: 9, enumerable: false });
o.own = 3;
var ks = [];
for (var k in o) { ks.push(k); }
ks.join(",");`, "own,protoOnly"},
		// Enumerable prototype properties are yielded after own ones.
		{"forInProtoOrder", `
function P() {}
P.prototype.z = 26;
var o = new P();
o.b = 2; o.a = 1;
var ks = [];
for (var k in o) { ks.push(k + "=" + o[k]); }
ks.join(",");`, "b=2,a=1,z=26"},
		// Deleting a not-yet-visited own key in the body skips the own
		// property; the prototype property of the same name then shows
		// through. This pins the engine's current behaviour: a name
		// enters the visited set only when it is actually yielded, and
		// a deleted own property is never yielded.
		{"forInDeleteBeforeVisit", `
function P() {}
P.prototype.late = "proto";
var o = new P();
o.first = 1; o.late = "own"; o.last = 3;
var ks = [];
for (var k in o) {
  ks.push(k);
  if (k === "first") { delete o.late; }
}
ks.join(",");`, "first,last,late"},
		// A key added during iteration is not visited.
		{"forInAddDuring", `
var o = {a: 1, b: 2};
var ks = [];
for (var k in o) { ks.push(k); o.added = 9; }
ks.join(",") + "|" + o.added;`, "a,b|9"},
		// Dictionary-mode object with an enumerable prototype chain.
		{"forInDictMode", `
function P() {}
P.prototype.tail = "T";
var o = new P();
for (var i = 0; i < 70; i++) { o["k" + i] = i; }
var n = 0, last = "";
for (var k in o) { n++; last = k; }
n + "|" + last;`, "71|tail"},
		// Nested for-in over the same object.
		{"forInNested", `
var o = {a: 1, b: 2};
var out = [];
for (var k1 in o) {
  for (var k2 in o) { out.push(k1 + k2); }
}
out.join(",");`, "aa,ab,ba,bb"},
		// Integer-like keys enumerate first, at every level.
		{"forInIntegerOrder", `
function P() {}
P.prototype["2"] = "p2";
var o = new P();
o["10"] = "o10"; o.b = 1; o["1"] = "o1";
var ks = [];
for (var k in o) { ks.push(k); }
ks.join(",");`, "1,10,b,2"},
		// --- dynamic string-key reads ---
		// Own data properties through a variable key, at a warm site.
		{"dynKeyOwnData", `
var o = {x: 10, y: 20, id: 30};
var keys = ["x", "y", "id"];
var sum = 0;
for (var r = 0; r < 5; r++) {
  for (var i = 0; i < keys.length; i++) { sum += o[keys[i]]; }
}
sum;`, "300"},
		// Own data shadows a prototype getter of the same name. (The
		// own property is installed with defineProperty: assigning to
		// a getter-only prototype accessor would not create it.)
		{"dynKeyOwnShadowsProtoGetter", `
function P() {}
Object.defineProperty(P.prototype, "v", { get: function () { return "proto"; }, configurable: true });
var o = new P();
Object.defineProperty(o, "v", { value: "own", writable: true, enumerable: true, configurable: true });
var res = "";
for (var i = 0; i < 3; i++) { res += o["v"]; }
res;`, "ownownown"},
		// No own property: the prototype data property is read.
		{"dynKeyProtoData", `
function P() {}
P.prototype.w = 42;
var o = new P();
var res = 0;
for (var i = 0; i < 3; i++) { res += o["w"]; }
res;`, "126"},
		// An own accessor runs its getter with the receiver.
		{"dynKeyOwnAccessor", `
var o = {base: 7};
Object.defineProperty(o, "g", { get: function () { return this.base * 2; }, configurable: true });
var res = 0;
for (var i = 0; i < 3; i++) { res += o["g"]; }
res;`, "42"},
		// Deleting the own property at a warm site falls back to the
		// prototype, then to undefined.
		{"dynKeyDeleteAtWarmSite", `
function P() {}
P.prototype.m = "P";
var o = new P();
o.m = "O";
var out = [];
for (var i = 0; i < 4; i++) {
  out.push(o["m"]);
  if (i === 0) { delete o.m; }
  if (i === 1) { delete P.prototype.m; }
}
out.join(",");`, "O,P,,"},
		// A numeric-string key on a plain object.
		{"dynKeyNumericString", `
var o = {};
o["1"] = "one";
var k = "1";
var res = "";
for (var i = 0; i < 3; i++) { res += o[k]; }
res;`, "oneoneone"},
		// The receiver's shape changes at a warm site (add, then
		// delete into dictionary mode); reads stay correct.
		{"dynKeyShapeChanges", `
var o = {a: 1};
var out = [];
for (var i = 0; i < 4; i++) {
  out.push(o["a"]);
  if (i === 0) { o.b = 2; }
  if (i === 1) { out.push(o["b"]); delete o.a; }
}
out.join(",");`, "1,1,2,,"},
		// An integer key reads the canonical string-named property.
		// Integer-index reads are served by getElemNum and stay on
		// that generic path; this pins the result.
		{"dynKeyIntKey", `
var o = {};
o[5] = "five";
function kf() { return 5; }
var res = "";
for (var i = 0; i < 3; i++) { res += o[kf()]; }
res;`, "fivefivefive"},
		// Dynamic-key reads on a dictionary-mode object.
		{"dynKeyDictMode", `
var o = {};
for (var i = 0; i < 70; i++) { o["k" + i] = i; }
var sum = 0;
for (var r = 0; r < 3; r++) { sum += o["k10"] + o["k69"]; }
sum;`, "237"},
		// A prototype getter installed after the site is warm runs
		// when the own property is absent.
		{"dynKeyProtoGetterInstalledLate", `
function P() {}
var o = new P();
o.a = 1;
var before = 0;
for (var i = 0; i < 2; i++) { before += o["a"]; }
Object.defineProperty(P.prototype, "q", { get: function () { return 5; }, configurable: true });
var after = 0;
for (var j = 0; j < 2; j++) { after += o["q"]; }
before + "|" + after;`, "2|10"},
		// A key object whose toString deletes the property: the
		// conversion runs before the read, so the read observes the
		// deletion.
		{"dynKeyToStringDeletesProp", `
var o = {x: 42};
var warm = 0;
for (var i = 0; i < 3; i++) { warm += o["x"]; }
var key = { toString: function () { delete o.x; return "x"; } };
var r = o[key];
warm + "|" + (r === undefined) + "|" + ("x" in o);`, "126|true|false"},
		// --- entries pair arrays: backing isolation ---
		// Mutating one pair (length reset, push, index write, length
		// extension) must not disturb the other pairs that share the
		// bulk-allocated backing store.
		{"entriesPairIsolation", `
var o = {a: 1, b: 2, c: 3};
var e = Object.entries(o);
e[0].length = 0;
e[0].push("x", 9);
e[1][1] = 99;
e[2].length = 5;
e[0].join(":") + "|" + e[1].join(":") + "|" + e[2][0] + "," + e[2][1] + "," + e[2].length;`, "x:9|b:99|c,3,5"},
		// --- for-in: deep levels with many duplicates ---
		// Every prototype name is shadowed by an own property, so the
		// deep level examines more than the visited-set threshold of
		// duplicates before reaching its one unique name. Each name
		// must still be yielded exactly once, including the unique
		// deep name examined after the duplicates.
		{"forInDeepDuplicates", `
var proto = {};
for (var i = 0; i < 200; i++) { proto["p" + i] = i; }
proto.extra = "E";
var child = Object.create(proto);
for (var i = 0; i < 200; i++) { child["p" + i] = i; }
var seen = {}, count = 0, extra = false, dup = false;
for (var k in child) {
  if (seen[k]) { dup = true; }
  seen[k] = true;
  count++;
  if (k === "extra") { extra = true; }
}
count + "|" + extra + "|" + dup;`, "201|true|false"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if got := v.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// dupKeysDynamicObject is a DynamicObject handler whose Keys() returns
// duplicate names. The DynamicObject interface explicitly does not check
// Keys() for duplicates, so for-in must still yield each name only once,
// as it did when the visited set was a hash map from the start.
type dupKeysDynamicObject struct {
	m map[string]jswani.Value
}

func (d *dupKeysDynamicObject) Get(key string) jswani.Value { return d.m[key] }

func (d *dupKeysDynamicObject) Set(key string, val jswani.Value) bool {
	d.m[key] = val
	return true
}

func (d *dupKeysDynamicObject) Has(key string) bool {
	_, ok := d.m[key]
	return ok
}

func (d *dupKeysDynamicObject) Delete(key string) bool {
	delete(d.m, key)
	return true
}

func (d *dupKeysDynamicObject) Keys() []string {
	return []string{"a", "b", "a", "c", "b"}
}

func TestObjectAccessDynamicObjectForInDuplicates(t *testing.T) {
	r := jswani.New()
	d := &dupKeysDynamicObject{m: map[string]jswani.Value{
		"a": r.ToValue(1),
		"b": r.ToValue(2),
		"c": r.ToValue(3),
	}}
	if err := r.Set("d", r.NewDynamicObject(d)); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`
var out = [];
for (var k in d) { out.push(k); }
out.join(",");`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "a,b,c"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
