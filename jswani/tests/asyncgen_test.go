package tests

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// runLog runs src in a fresh runtime that has a global 'log' array and returns the stringified elements of
// that array. RunString drains the promise job queue before returning, so all the async work has completed.
func runLog(t *testing.T, src string) []string {
	t.Helper()
	r := jswani.New()
	if _, err := r.RunString("var log = [];\n" + src); err != nil {
		t.Fatal(err)
	}
	items, ok := r.Get("log").Export().([]interface{})
	if !ok {
		t.Fatalf("log is not an array: %T", r.Get("log").Export())
	}
	res := make([]string, len(items))
	for i, item := range items {
		res[i] = fmt.Sprint(item)
	}
	return res
}

func expectLog(t *testing.T, src string, expected ...string) {
	t.Helper()
	actual := runLog(t, src)
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("unexpected log:\n  actual:   %q\n  expected: %q", actual, expected)
	}
}

// Helpers shared by the scripts below.
const lib = `
function res(r) { return String(r.value) + "/" + r.done; }
var agfProto = Object.getPrototypeOf(async function*(){});
var AGF = agfProto.constructor;
var agProto = agfProto.prototype;
var aiProto = Object.getPrototypeOf(agProto);
function desc(o, k) {
	var d = Object.getOwnPropertyDescriptor(o, k);
	return k.toString() + ":" + d.writable + "," + d.enumerable + "," + d.configurable;
}
`

func TestAsyncGenPrototypeChain(t *testing.T) {
	expectLog(t, lib+`
log.push([
	agfProto === AGF.prototype,
	Object.getPrototypeOf(AGF) === Function,
	Object.getPrototypeOf(agfProto) === Function.prototype,
	Object.getPrototypeOf(aiProto) === Object.prototype,
	typeof AsyncGeneratorFunction,
].join(","));

var f = async function*(){};
var g = f();
log.push([
	Object.getPrototypeOf(f) === agfProto,
	Object.getPrototypeOf(g) === f.prototype,
	Object.getPrototypeOf(f.prototype) === agProto,
	f.prototype.hasOwnProperty("constructor"),
	g[Symbol.asyncIterator]() === g,
].join(","));

var anyObj = {};
log.push([
	typeof aiProto[Symbol.asyncIterator],
	aiProto[Symbol.asyncIterator].name,
	aiProto[Symbol.asyncIterator].length,
	aiProto[Symbol.asyncIterator].call(anyObj) === anyObj,
].join(","));

log.push([agfProto[Symbol.toStringTag], agProto[Symbol.toStringTag], Object.prototype.toString.call(g)].join(","));
log.push([agProto.constructor === agfProto, agfProto.constructor === AGF].join(","));
log.push([agProto.next.length, agProto.return.length, agProto.throw.length].join(","));
log.push([agProto.next.name, agProto.return.name, agProto.throw.name].join(","));
`,
		"true,true,true,true,undefined",
		"true,true,true,false,true",
		"function,[Symbol.asyncIterator],0,true",
		"AsyncGeneratorFunction,AsyncGenerator,[object AsyncGenerator]",
		"true,true",
		"1,1,1",
		"next,return,throw",
	)
}

func TestAsyncGenDescriptors(t *testing.T) {
	expectLog(t, lib+`
log.push(desc(agProto, "constructor"));
log.push(desc(agProto, "next"));
log.push(desc(agProto, "return"));
log.push(desc(agProto, "throw"));
log.push(desc(agProto, Symbol.toStringTag));
log.push(desc(agfProto, "constructor"));
log.push(desc(agfProto, "prototype"));
log.push(desc(agfProto, Symbol.toStringTag));
log.push(desc(AGF, "prototype"));
log.push(desc(aiProto, Symbol.asyncIterator));

async function* f() {}
log.push(desc(f, "prototype"));
var o = { async *m() {} };
log.push(desc(o.m, "prototype"));
class C { static async *sm() {} async *im() {} }
log.push(desc(C.sm, "prototype"));
log.push(desc(C.prototype.im, "prototype"));
`,
		"constructor:false,false,true",
		"next:true,false,true",
		"return:true,false,true",
		"throw:true,false,true",
		"Symbol(Symbol.toStringTag):false,false,true",
		"constructor:false,false,true",
		"prototype:false,false,true",
		"Symbol(Symbol.toStringTag):false,false,true",
		"prototype:false,false,false",
		"Symbol(Symbol.asyncIterator):true,false,true",
		"prototype:true,false,false",
		"prototype:true,false,false",
		"prototype:true,false,false",
		"prototype:true,false,false",
	)
}

func TestAsyncGenFunctionConstructor(t *testing.T) {
	expectLog(t, lib+`
var f = new AGF("a", "yield a; yield a + 1;");
log.push(Object.getPrototypeOf(f) === agfProto);
log.push(f.name + "/" + f.length);
var g = AGF("a", "yield a;")(5);
log.push(Object.getPrototypeOf(g) === f.prototype ? "same" : "different");
(async () => {
	var it = f(10);
	log.push(res(await it.next()));
	log.push(res(await it.next()));
	log.push(res(await it.next()));
})();

try { new (async function*(){}); log.push("no throw"); } catch (e) { log.push(e instanceof TypeError); }
try { new (class { async *m() {} }.prototype.m); log.push("no throw"); } catch (e) { log.push(e instanceof TypeError); }
`,
		"true",
		"anonymous/1",
		"different",
		"true",
		"true",
		"10/false",
		"11/false",
		"undefined/true",
	)
}

func TestAsyncGenConsumers(t *testing.T) {
	expectLog(t, `
async function* g() { yield 1; yield 2; return 3; }
async function* outer() {
	for await (var v of g()) {
		yield v * 10;
	}
}
(async () => {
	var out = [];
	for await (var v of g()) {
		out.push(v);
	}
	log.push(out.join(","));
	log.push(JSON.stringify(await Array.fromAsync(g())));
	log.push(JSON.stringify(await Array.fromAsync(outer())));
	log.push(JSON.stringify(await Array.fromAsync(g(), function (x) { return x + 1; })));
})();
`,
		"1,2",
		"[1,2]",
		"[10,20]",
		"[2,3]",
	)
}

func TestAsyncGenThisAndArguments(t *testing.T) {
	expectLog(t, `
async function* g(a, b) { yield arguments.length + this.x + a + b; }
class B { hi() { return "B.hi"; } }
class D extends B { async *m() { yield super.hi(); } }
(async () => {
	log.push(res(await g.call({x: 1}, 2, 3).next()));
	log.push(res(await new D().m().next()));
})();
function res(r) { return String(r.value) + "/" + r.done; }
`,
		"8/false",
		"B.hi/false",
	)
}

func TestAsyncGenQueueOrdering(t *testing.T) {
	expectLog(t, lib+`
async function* g() { yield 1; yield 2; }
var it = g();
var ps = [it.next(), it.next(), it.next(), it.next()];
Promise.all(ps).then(async function (rs) {
	log.push(rs.map(res).join(" "));
	// completed generator
	var it2 = g();
	await it2.next(); await it2.next(); await it2.next();
	log.push(res(await it2.next()));
	log.push(res(await it2.return(4)));
});
`,
		"1/false 2/false undefined/true undefined/true",
		"undefined/true",
		"4/true",
	)
}

func TestAsyncGenSettleOrder(t *testing.T) {
	// the promises returned by next() must settle in request order even if the body awaits in between
	expectLog(t, `
async function* g() {
	await null; await null; await null;
	yield "a";
	yield "b";
}
var it = g();
it.next().then(function (r) { log.push("1:" + r.value); });
it.next().then(function (r) { log.push("2:" + r.value); });
it.next().then(function (r) { log.push("3:" + r.done); });
`,
		"1:a", "2:b", "3:true",
	)
}

func TestAsyncGenAwaitOnYieldAndReturn(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	var a = yield Promise.resolve(1);
	log.push("a=" + a);
	try {
		yield Promise.reject("boom");
	} catch (e) {
		log.push("caught " + e);
	}
	return Promise.resolve(5);
}
(async () => {
	var it = g();
	log.push(res(await it.next()));
	log.push(res(await it.next("sent")));
	log.push(res(await it.next()));
})();
`,
		"1/false",
		"a=sent",
		"caught boom",
		"5/true",
		"undefined/true",
	)
}

func TestAsyncGenReturnRejectedOperand(t *testing.T) {
	expectLog(t, `
async function* g() {
	try {
		return Promise.reject("E");
	} catch (e) {
		log.push("caught " + e);
		return "recovered";
	}
}
g().next().then(function (r) { log.push(r.value + "/" + r.done); });
`,
		"caught E",
		"recovered/true",
	)
}

func TestAsyncGenReturnAtStart(t *testing.T) {
	expectLog(t, lib+`
var ran = false;
async function* g() { ran = true; yield 1; }
(async () => {
	var it = g();
	var r = await it.return(Promise.resolve(7));
	log.push(res(r) + "/" + ran);
	log.push(res(await it.next()));

	it = g();
	try {
		await it.return(Promise.reject("E"));
	} catch (e) {
		log.push("rejected " + e);
	}
	log.push(res(await it.next()) + "/" + ran);
})();
`,
		"7/true/false",
		"undefined/true",
		"rejected E",
		"undefined/true/false",
	)
}

func TestAsyncGenReturnInTryFinally(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	try {
		yield 1;
	} finally {
		log.push("finally");
	}
	log.push("not reached");
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(9)));
	log.push(res(await it.next()));
})();
`,
		"finally",
		"9/true",
		"undefined/true",
	)
}

func TestAsyncGenReturnFinallyYields(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	try {
		yield 1;
	} finally {
		yield 2;
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(9)));
	log.push(res(await it.next()));
	log.push(res(await it.next()));
})();
`,
		"2/false",
		"9/true",
		"undefined/true",
	)
}

func TestAsyncGenReturnFinallyAwaits(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	try {
		yield 1;
	} finally {
		await Promise.resolve();
		log.push("after await");
		await null;
		log.push("after second await");
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(9)));
})();
`,
		"after await",
		"after second await",
		"9/true",
	)
}

func TestAsyncGenReturnFinallyAwaitsThenYields(t *testing.T) {
	expectLog(t, lib+`
var p = Promise.resolve();
async function* g() {
	try {
		yield 1;
	} finally {
		await p;
		yield 2;
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(9)));
	log.push(res(await it.next()));
	log.push(res(await it.next()));
})();
`,
		"2/false",
		"9/true",
		"undefined/true",
	)
}

func TestAsyncGenReturnInFinallyOverrides(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	try {
		yield 1;
	} finally {
		return 5;
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(9)));
})();
`,
		"5/true",
	)
}

func TestAsyncGenReturnRejectedValueThrowsIntoGenerator(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	try {
		yield 1;
	} catch (e) {
		log.push("caught " + e);
		yield "c";
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(Promise.reject("E"))));
	log.push(res(await it.next()));
})();
`,
		"caught E",
		"c/false",
		"undefined/true",
	)
}

func TestAsyncGenReturnRejectedUncaught(t *testing.T) {
	expectLog(t, lib+`
async function* g() { yield 1; }
(async () => {
	var it = g();
	await it.next();
	try {
		await it.return(Promise.reject("E"));
	} catch (e) {
		log.push("rejected " + e);
	}
	log.push(res(await it.next()));
})();
`,
		"rejected E",
		"undefined/true",
	)
}

func TestAsyncGenThrowAtStart(t *testing.T) {
	expectLog(t, lib+`
var ran = false;
async function* g() { ran = true; yield 1; }
(async () => {
	var it = g();
	try {
		await it.throw("X");
	} catch (e) {
		log.push("rejected " + e);
	}
	log.push(res(await it.next()) + "/" + ran);
	try {
		await it.throw("Y");
	} catch (e) {
		log.push("rejected " + e);
	}
})();
`,
		"rejected X",
		"undefined/true/false",
		"rejected Y",
	)
}

func TestAsyncGenThrowAtYield(t *testing.T) {
	expectLog(t, lib+`
async function* g() {
	try {
		yield 1;
	} catch (e) {
		log.push("caught " + e);
		yield 2;
	}
}
async function* h() { yield 1; }
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.throw("E")));
	log.push(res(await it.next()));

	it = h();
	await it.next();
	try {
		await it.throw("U");
	} catch (e) {
		log.push("uncaught " + e);
	}
	log.push(res(await it.next()));
})();
`,
		"caught E",
		"2/false",
		"undefined/true",
		"uncaught U",
		"undefined/true",
	)
}

func TestAsyncGenBodyThrowRejectsPendingRequests(t *testing.T) {
	expectLog(t, `
async function* g() {
	await null;
	throw "bang";
}
var it = g();
it.next().catch(function (e) { log.push("1 " + e); });
it.next().then(function (r) { log.push("2 " + r.done); });
it.next().then(function (r) { log.push("3 " + r.done); });
`,
		"1 bang", "2 true", "3 true",
	)
}

func TestAsyncGenReentrantNext(t *testing.T) {
	expectLog(t, `
var it;
async function* g() {
	var p = it.next(); // enqueued: the generator is running
	log.push("inside");
	p.then(function (r) { log.push("p " + r.value); });
	yield 1;
	yield 2;
}
it = g();
it.next().then(function (r) { log.push("first " + r.value); });
`,
		"inside", "first 1", "p 2",
	)
}

func TestAsyncGenThenGetterCallsNext(t *testing.T) {
	expectLog(t, `
var armed = false, extra, it;
Object.defineProperty(Object.prototype, "then", {
	configurable: true,
	get: function () {
		if (armed) {
			armed = false;
			delete Object.prototype.then;
			extra = it.next();
		}
	}
});
async function* g() { yield 1; yield 2; }
it = g();
armed = true;
var first = it.next();
first.then(function (r) {
	log.push("first " + r.value);
	return extra;
}).then(function (r) {
	log.push("extra " + r.value + "/" + r.done);
});
`,
		"first 1", "extra 2/false",
	)
}

func TestAsyncGenSynchronousParameterErrors(t *testing.T) {
	expectLog(t, `
async function* g(a = (function () { throw new Error("param"); })()) {}
try {
	g();
	log.push("no throw");
} catch (e) {
	log.push("sync " + e.message);
}
var o = { async *m({a}) {} };
try {
	o.m(null);
	log.push("no throw");
} catch (e) {
	log.push("sync " + (e instanceof TypeError));
}
`,
		"sync param",
		"sync true",
	)
}

func TestAsyncGenInvalidReceiverRejects(t *testing.T) {
	expectLog(t, lib+`
var receivers = [{}, 1, undefined, null, "str", function*(){}(), (async function(){})()];
["next", "return", "throw"].forEach(function (m) {
	receivers.forEach(function (recv, i) {
		var p;
		try {
			p = agProto[m].call(recv, 1);
		} catch (e) {
			log.push("threw " + m + i);
			return;
		}
		if (!(p instanceof Promise)) {
			log.push("not a promise " + m + i);
			return;
		}
		p.then(function () { log.push("resolved " + m + i); }, function (e) {
			if (!(e instanceof TypeError)) log.push("wrong error " + m + i);
		});
	});
});
log.push("done");
`,
		"done",
	)
}

func TestAsyncGenSyntaxForms(t *testing.T) {
	expectLog(t, `
class C {
	static async *sm() { yield "sm"; }
	async *#pm() { yield "pm"; }
	static async *#spm() { yield "spm"; }
	static async *[("c" + "k")]() { yield "ck"; }
	async *im() { yield "im"; }
	getPm() { return this.#pm(); }
	static getSpm() { return C.#spm(); }
}
var o = {
	async *om() { yield "om"; },
	async *["x" + "y"]() { yield "xy"; },
	async * spaced () { yield "spaced"; },
};
var f = async function* named() { yield typeof named; };
async function* decl() { yield "decl"; }
async function first(it) { return (await it.next()).value; }
(async () => {
	log.push(await first(C.sm()));
	log.push(await first(new C().getPm()));
	log.push(await first(C.getSpm()));
	log.push(await first(C.ck()));
	log.push(await first(new C().im()));
	log.push(await first(o.om()));
	log.push(await first(o.xy()));
	log.push(await first(o.spaced()));
	log.push(await first(f()));
	log.push(await first(decl()));
	log.push([C.sm.name, o.xy.name, f.name, decl.name].join(","));
})();
`,
		"sm", "pm", "spm", "ck", "im", "om", "xy", "spaced", "function", "decl",
		"sm,xy,named,decl",
	)
}

func TestAsyncGenYieldStarCompiles(t *testing.T) {
	// yield* in an async generator compiles and runs; sync generators and a yield* in a nested sync generator
	// are not affected
	expectLog(t, `
function* s() { yield* [1, 2]; }
async function* g() {
	function* inner() { yield* [3]; }
	yield [...s()].concat([...inner()]).join(",");
	yield* [4, 5];
}
(async () => {
	for await (var v of g()) log.push(v);
})();
`,
		"1,2,3", "4", "5",
	)
}

func TestAsyncGenYieldStarSources(t *testing.T) {
	expectLog(t, `
async function* inner() { yield "a"; yield "b"; }
var custom = {
	[Symbol.asyncIterator]() {
		var i = 0;
		return { next() { i++; return Promise.resolve({ value: "c" + i, done: i > 2 }); } };
	}
};
async function* g() {
	yield* inner();
	yield* custom;
	yield* ["x", "y"];
	yield* [Promise.resolve("p1"), Promise.resolve("p2")];
}
(async () => {
	var out = [];
	for await (var v of g()) out.push(v);
	log.push(out.join(","));
})();
`,
		"a,b,c1,c2,x,y,p1,p2",
	)
}

func TestAsyncGenYieldStarRejectedPromiseInArray(t *testing.T) {
	expectLog(t, `
async function* g() {
	try {
		yield* [Promise.reject("E")];
	} catch (e) {
		log.push("caught " + e);
	}
}
g().next().then(function (r) { log.push(r.value + "/" + r.done); });
`,
		"caught E", "undefined/true",
	)
}

func TestAsyncGenYieldStarForwardsNext(t *testing.T) {
	expectLog(t, lib+`
var received = [];
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next(v) {
		received.push(arguments.length + ":" + v);
		return { value: "n" + received.length, done: received.length > 3 };
	}
};
async function* g() { yield* innerIt; }
(async () => {
	var it = g();
	log.push(res(await it.next("ignored")));
	log.push(res(await it.next("A")));
	log.push(res(await it.next("B")));
	log.push(res(await it.next("C")));
	log.push(received.join(","));
})();
`,
		"n1/false", "n2/false", "n3/false", "undefined/true",
		"1:undefined,1:A,1:B,1:C",
	)
}

func TestAsyncGenYieldStarForwardsThrow(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: 1, done: false }; },
	throw(e) { log.push("inner throw " + e); return { value: "recovered", done: false }; }
};
async function* g() { yield* innerIt; }
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.throw("E")));
})();
`,
		"inner throw E", "recovered/false",
	)
}

func TestAsyncGenYieldStarThrowWithoutInnerThrow(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: 1, done: false }; },
	return() { log.push("inner return"); return {}; }
};
async function* g() {
	try {
		yield* innerIt;
	} catch (e) {
		log.push("caught " + (e instanceof TypeError));
		yield "after";
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.throw("E")));
})();
`,
		"inner return", "caught true", "after/false",
	)
}

func TestAsyncGenYieldStarThrowWithoutInnerThrowOrReturn(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: 1, done: false }; }
};
async function* g() {
	try {
		yield* innerIt;
	} catch (e) {
		log.push("caught " + (e instanceof TypeError));
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.throw("E")));
})();
`,
		"caught true", "undefined/true",
	)
}

func TestAsyncGenYieldStarThrowCloseErrorWins(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: 1, done: false }; },
	return() { return Promise.reject("close failed"); }
};
async function* g() {
	try {
		yield* innerIt;
	} catch (e) {
		log.push("caught " + e);
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.throw("E")));
})();
`,
		"caught close failed", "undefined/true",
	)
}

func TestAsyncGenYieldStarForwardsReturn(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: 1, done: false }; },
	return(v) { log.push("inner return " + v); return { value: "r:" + v, done: true }; }
};
async function* g() {
	try {
		yield* innerIt;
	} finally {
		log.push("finally");
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(Promise.resolve("V"))));
	log.push(res(await it.next()));
})();
`,
		"inner return V", "finally", "r:V/true", "undefined/true",
	)
}

func TestAsyncGenYieldStarReturnNotDone(t *testing.T) {
	// an inner return() that reports done: false keeps the delegation alive
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: "n", done: false }; },
	return(v) { return { value: "still " + v, done: false }; }
};
async function* g() { yield* innerIt; }
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return("V")));
	log.push(res(await it.next()));
})();
`,
		"still V/false", "n/false",
	)
}

func TestAsyncGenYieldStarReturnWithoutInnerReturn(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: 1, done: false }; }
};
async function* g() {
	try {
		yield* innerIt;
	} finally {
		log.push("finally");
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return(Promise.resolve("V"))));
	log.push(res(await it.next()));
})();
`,
		"finally", "V/true", "undefined/true",
	)
}

func TestAsyncGenYieldStarReturnOverSyncIterable(t *testing.T) {
	// the async-from-sync iterator resolves {value: v, done: true} when the sync iterator has no return()
	expectLog(t, lib+`
function* s() { yield 1; yield 2; }
async function* g() { yield* s(); }
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.return("V")));
})();
`,
		"V/true",
	)
}

func TestAsyncGenYieldStarThrowOverSyncIterable(t *testing.T) {
	expectLog(t, lib+`
var closed = false;
var syncIt = {
	[Symbol.iterator]() { return this; },
	next() { return { value: 1, done: false }; },
	return() { closed = true; return {}; }
};
async function* g() {
	try {
		yield* syncIt;
	} catch (e) {
		log.push("caught " + (e instanceof TypeError) + "/" + closed);
	}
}
(async () => {
	var it = g();
	await it.next();
	log.push(res(await it.throw("E")));

	// a sync iterator with throw() receives it
	function* s() { try { yield 1; } catch (e) { yield "sync caught " + e; } }
	async function* h() { yield* s(); }
	it = h();
	await it.next();
	log.push(res(await it.throw("X")));
})();
`,
		"caught true/true", "undefined/true", "sync caught X/false",
	)
}

func TestAsyncGenYieldStarNonObjectResult(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return 42; }
};
async function* g() {
	try {
		yield* innerIt;
	} catch (e) {
		log.push("caught " + (e instanceof TypeError));
	}
	yield "after";
}
(async () => {
	log.push(res(await g().next()));
})();
`,
		"caught true", "after/false",
	)
}

func TestAsyncGenYieldStarResultGetterErrors(t *testing.T) {
	expectLog(t, lib+`
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() {
		return { get done() { throw "done getter"; }, value: 1 };
	}
};
var innerIt2 = {
	[Symbol.asyncIterator]() { return this; },
	next() {
		return { done: false, get value() { throw "value getter"; } };
	}
};
async function* g(src) {
	try {
		yield* src;
	} catch (e) {
		log.push("caught " + e);
	}
}
(async () => {
	await g(innerIt).next();
	await g(innerIt2).next();
})();
`,
		"caught done getter", "caught value getter",
	)
}

func TestAsyncGenYieldStarValue(t *testing.T) {
	expectLog(t, lib+`
async function* inner() { yield 1; return "inner result"; }
function* syncInner() { yield 2; return "sync result"; }
async function* g() {
	var a = yield* inner();
	log.push("a=" + a);
	var b = yield* syncInner();
	log.push("b=" + b);
	var c = yield* { [Symbol.asyncIterator]() { return { next() { return { value: "cv", done: true }; } }; } };
	log.push("c=" + c);
	return "outer result";
}
(async () => {
	var it = g();
	log.push(res(await it.next()));
	log.push(res(await it.next()));
	log.push(res(await it.next()));
})();
`,
		"1/false", "a=inner result", "2/false", "b=sync result", "c=cv", "outer result/true",
	)
}

func TestAsyncGenYieldStarDoesNotAwaitInnerValues(t *testing.T) {
	// the value yielded by an inner async iterator is passed through as is (no extra Await)
	expectLog(t, `
var p = Promise.resolve("v");
var innerIt = {
	[Symbol.asyncIterator]() { return this; },
	next() { return { value: p, done: false }; }
};
async function* g() { yield* innerIt; }
g().next().then(function (r) { log.push(r.value === p); });
`,
		"true",
	)
}

func TestAsyncGenYieldStarNested(t *testing.T) {
	expectLog(t, lib+`
async function* c() {
	var got = yield "c1";
	log.push("c got " + got);
	return "c done";
}
async function* b() {
	var r = yield* c();
	yield "b:" + r;
	return "b done";
}
async function* a() {
	yield "a1";
	var r = yield* b();
	yield "a:" + r;
}
(async () => {
	var it = a();
	log.push(res(await it.next()));
	log.push(res(await it.next()));
	log.push(res(await it.next("sent")));
	log.push(res(await it.next()));
	log.push(res(await it.next()));
})();
`,
		"a1/false", "c1/false", "c got sent", "b:c done/false", "a:b done/false", "undefined/true",
	)
}

func TestAsyncGenYieldStarNestedReturnAndThrow(t *testing.T) {
	expectLog(t, lib+`
async function* c() {
	try { yield 1; } finally { log.push("c finally"); }
}
async function* b() {
	try { yield* c(); } finally { log.push("b finally"); }
}
async function* a() {
	try { yield* b(); } catch (e) { log.push("a caught " + e); yield "recovered"; }
}
(async () => {
	var it = a();
	await it.next();
	log.push(res(await it.throw("E")));
	it = a();
	await it.next();
	log.push(res(await it.return("R")));
})();
`,
		"c finally", "b finally", "a caught E", "recovered/false",
		"c finally", "b finally", "R/true",
	)
}

func TestAsyncGenYieldStarQueuedRequests(t *testing.T) {
	expectLog(t, lib+`
async function* inner() { yield 1; yield 2; return "r"; }
async function* g() { var r = yield* inner(); yield r; }
var it = g();
Promise.all([it.next(), it.next(), it.next(), it.next(), it.next()]).then(function (rs) {
	log.push(rs.map(res).join(" "));
});
`,
		"1/false 2/false r/false undefined/true undefined/true",
	)
}

func TestAsyncGenYieldStarNotIterable(t *testing.T) {
	expectLog(t, `
async function* g() {
	try {
		yield* 42;
	} catch (e) {
		log.push("caught " + (e instanceof TypeError));
	}
}
g().next().then(function (r) { log.push(r.done); });
`,
		"caught true", "true",
	)
}

func TestAsyncFromSyncIteratorViaFromAsyncAndForAwait(t *testing.T) {
	expectLog(t, `
function* s() { yield Promise.resolve(1); yield 2; }
(async () => {
	log.push(JSON.stringify(await Array.fromAsync(s())));
	var out = [];
	for await (var v of s()) out.push(v);
	log.push(out.join(","));
	var closed = false;
	var syncIt = {
		[Symbol.iterator]() { return this; },
		next() { return { value: Promise.reject("bad"), done: false }; },
		return() { closed = true; return {}; }
	};
	try {
		for await (var x of syncIt) {}
	} catch (e) {
		log.push("rejected " + e + "/" + closed);
	}
})();
`,
		"[1,2]", "1,2", "rejected bad/true",
	)
}

func TestAsyncGenArrowInsideDoesNotAwaitReturn(t *testing.T) {
	// 'return expr' in a nested non-async function must not be awaited
	expectLog(t, `
async function* g() {
	var f = function () { return Promise.resolve(1); };
	var a = () => { return "plain"; };
	yield [f() instanceof Promise, a()].join(",");
}
g().next().then(function (r) { log.push(r.value); });
`,
		"true,plain",
	)
}

func TestAsyncGenAwaitInsideBody(t *testing.T) {
	expectLog(t, `
async function* g() {
	var a = await Promise.resolve("x");
	log.push("got " + a);
	try {
		await Promise.reject("r");
	} catch (e) {
		log.push("caught " + e);
	}
	yield a;
}
g().next().then(function (r) { log.push(r.value); });
log.push("sync");
`,
		"sync", "got x", "caught r", "x",
	)
}

func TestAsyncGenInteropWithAsyncFunctions(t *testing.T) {
	expectLog(t, `
async function twice(x) { await null; return x * 2; }
async function* g() {
	for (var i = 1; i <= 3; i++) {
		yield await twice(i);
	}
}
async function sum() {
	var s = 0;
	for await (var v of g()) s += v;
	return s;
}
sum().then(function (s) { log.push(s); });
`,
		"12",
	)
}

func TestAsyncGenReturnAtStartDoesNotRunFinally(t *testing.T) {
	// return() on a generator that has not started yet must not run the
	// body at all, not even its finally blocks (spec 27.6.1.3: the state
	// becomes completed via AsyncGeneratorAwaitReturn without resuming).
	expectLog(t, `
var fin = false;
async function* g() {
	try {
		yield 1;
	} finally {
		fin = true;
	}
}
var it = g();
it.return(42).then(function (r) { log.push(r.value + "/" + r.done + "/" + fin); });
it.next().then(function (r) { log.push("next:" + r.done); });
`,
		"42/true/false", "next:true",
	)
}

func TestAsyncGenThrowAtStartCannotBeCaughtByBody(t *testing.T) {
	// throw() on a generator that has not started yet completes it
	// immediately (spec 27.6.1.4); a try/catch inside the body must not
	// intercept it, and the body must not yield afterwards.
	expectLog(t, `
async function* g() {
	try {
		yield 1;
	} catch (e) {
		yield 99;
	}
}
var it = g();
it.throw(new Error("boom")).then(
	function (r) { log.push("fulfilled " + r.value); },
	function (e) { log.push("rejected " + e.message); });
it.next().then(function (r) { log.push("next:" + r.value + "/" + r.done); });
`,
		"rejected boom", "next:undefined/true",
	)
}
