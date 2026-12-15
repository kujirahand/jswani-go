package tests

import "testing"

// Issue #141: primitive string property reads are served by an inline
// cache keyed on String.prototype / Object.prototype identity and
// propGen. These scripts warm a call site first (so the cache is
// populated) and then mutate the prototypes; the cached path must
// observe every mutation exactly like the uncached one.
func TestStrPrimICPrototypeMutation(t *testing.T) {
	runTPKScript(t, `(function () {
		var s = "hello world";
		function read() {
			return [s.indexOf("o"), s.slice(1, 3), s.charCodeAt(0), s.toUpperCase(),
				s.hasOwnProperty("length"), s.length].join("|");
		}
		var out = [];
		for (var i = 0; i < 5; i++) { read(); }
		out.push(read());
		var origSlice = String.prototype.slice;
		String.prototype.slice = function(a, b) { return "HACKED"; };
		out.push(s.slice(1, 3));
		String.prototype.slice = origSlice;
		out.push(s.slice(1, 3));
		String.prototype.shout = function() { return this + "!"; };
		out.push(s.shout());
		delete String.prototype.shout;
		Object.defineProperty(String.prototype, "firstCode",
			{ get: function() { return this.charCodeAt(0); }, configurable: true });
		out.push(s.firstCode);
		delete String.prototype.firstCode;
		Object.defineProperty(Object.prototype, "answer",
			{ get: function() { return 42; }, configurable: true });
		out.push(s.answer);
		delete Object.prototype.answer;
		return out.join(",");
	})()`, "4|el|104|HELLO WORLD|true|11,HACKED,el,hello world!,104,42")
}

func TestStrPrimICShadowingAndDelete(t *testing.T) {
	runTPKScript(t, `(function () {
		var s = "abc";
		function readFoo() { return s.foo; }
		var out = [readFoo(), readFoo()];
		Object.prototype.foo = "objfoo";
		out.push(readFoo());
		String.prototype.foo = "strfoo";
		out.push(readFoo());
		delete String.prototype.foo;
		out.push(readFoo());
		delete Object.prototype.foo;
		out.push(readFoo());
		out.push(s.noSuchMethod);
		return out.join(",");
	})()`, ",,objfoo,strfoo,objfoo,,")
}

func TestStrPrimICStringKinds(t *testing.T) {
	runTPKScript(t, `(function () {
		var u = "héllo😀";
		var c = "ab" + "cd" + "ef";
		var out = [];
		for (var i = 0; i < 3; i++) {
			out.push(u.charCodeAt(1), u.slice(5), c.indexOf("de"), c.toUpperCase());
		}
		return out.join(",");
	})()`, "233,😀,3,ABCDEF,233,😀,3,ABCDEF,233,😀,3,ABCDEF")
}

// Issue #141: ASCII split builds []Value directly. The cases pin the
// strings.SplitN semantics the implementation mirrors, including the
// empty string / empty separator corners.
func TestSplitASCIIDirect(t *testing.T) {
	runTPKScript(t, `(function () {
		function eq(a, b) {
			if (JSON.stringify(a) !== JSON.stringify(b)) {
				throw new Error(JSON.stringify(a) + " !== " + JSON.stringify(b));
			}
		}
		eq("a,b,c".split(","), ["a", "b", "c"]);
		eq("a,b,c".split(",", 2), ["a", "b"]);
		eq("a,b,c".split(",", 1), ["a"]);
		eq("a,b,c".split(",", 0), []);
		eq("a,,b,".split(","), ["a", "", "b", ""]);
		eq(",a".split(","), ["", "a"]);
		eq("abc".split(""), ["a", "b", "c"]);
		eq("abc".split("", 2), ["a", "b"]);
		eq("abc".split("", 1), ["a"]);
		eq("".split(""), []);
		eq("".split("", 2), []);
		eq("".split(","), [""]);
		eq("abc".split("x"), ["abc"]);
		eq("aXXbXXc".split("XX"), ["a", "b", "c"]);
		eq("aXXbXXc".split("XX", 2), ["a", "b"]);
		eq("hello world hello".split("hello"), ["", " world ", ""]);
		eq("a.b.c".split(".", 99), ["a", "b", "c"]);
		eq("aaa".split("a"), ["", "", "", ""]);
		eq("aaa".split("a", 2), ["", ""]);
		var lines = [];
		for (var i = 0; i < 100; i++) { lines.push("line " + i + ": the quick brown fox"); }
		var text = lines.join("\n");
		if (text.split("\n").length !== 100) { throw new Error("line count"); }
		if (text.split(" ").length !== 501) { throw new Error("word count"); }
		return "ok";
	})()`, "ok")
}

// Issue #141: a global replace with a literal (no '$') replacement
// string and a global match collect flat match ranges when the
// pattern has no capture groups. These cases pin the observable
// behaviour of that path against the general one: lastIndex, legacy
// RegExp properties, sticky chains, empty matches and unicode.
func TestRegexpMatchPairsPaths(t *testing.T) {
	runTPKScript(t, `(function () {
		function eq(a, b) {
			if (JSON.stringify(a) !== JSON.stringify(b)) {
				throw new Error(JSON.stringify(a) + " !== " + JSON.stringify(b));
			}
		}
		eq("aaa bbb aaa".replace(/a+/g, "X"), "X bbb X");
		eq("a1b22c333".replace(/\d+/g, "#"), "a#b#c#");
		eq("dog dog".replace(/dog/g, "cat"), "cat cat");
		eq("abc".replace(/x/g, "Y"), "abc");
		eq("abc".replace(/a/g, ""), "bc");
		eq("".replace(/a/g, "X"), "");
		eq("aab".replace(/a*/g, "#"), "##b#");
		eq("a1".replace(/\d*/g, "#"), "#a##");
		eq("hello".replace(/l/g, "$$"), "he$$o");
		eq("hello".replace(/(l)(l)/g, "$2$1"), "hello");
		eq("hello".replace(/(l+)/g, "[$1]"), "he[ll]o");
		eq("abc".replace(/b/g, "$&$&"), "abbc");
		eq("abc".replace(/b/g, "$" + String.fromCharCode(96) + "$'"), "aacc");
		var rx = /\d+/g;
		rx.lastIndex = 5;
		eq("a1b2".replace(rx, "#"), "a#b#");
		eq(rx.lastIndex, 0);
		"abc123def".replace(/\d+/g, "X");
		eq(RegExp.$1, "");
		eq(RegExp["$&"], "123");
		eq("a1b22c".match(/\d+/g), ["1", "22"]);
		eq("abc".match(/x/g), null);
		eq("aaa".match(/a*/g), ["aaa", ""]);
		eq("a1b2".match(/(\d)/g), ["1", "2"]);
		eq("hello world".match(/\w+/g), ["hello", "world"]);
		eq("1a22".match(/\d+/gy), ["1"]);
		eq("12a3".replace(/\d+/gy, "#"), "#a3");
		eq("héllo😀123".replace(/\d+/gu, "#"), "héllo😀#");
		eq("a😀b😀c".match(/😀/gu), ["😀", "😀"]);
		eq("héllo".replace(/l/g, "L"), "héLLo");
		eq("aaa".replace(/a/, "X"), "Xaa");
		eq("a1b2".replace(/\d/g, function(m) { return "(" + m + ")"; }), "a(1)b(2)");
		return "ok";
	})()`, "ok")
}
