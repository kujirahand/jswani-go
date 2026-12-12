package jswani

import (
	"testing"
)

func TestRegExpLegacyInitialValues(t *testing.T) {
	const SCRIPT = `
	RegExp.$1 === "" && RegExp.$2 === "" && RegExp.$3 === "" && RegExp.$4 === "" &&
	RegExp.$5 === "" && RegExp.$6 === "" && RegExp.$7 === "" && RegExp.$8 === "" && RegExp.$9 === "" &&
	RegExp.input === "" && RegExp.$_ === "" &&
	RegExp.lastMatch === "" && RegExp["$&"] === "" &&
	RegExp.lastParen === "" && RegExp["$+"] === "" &&
	RegExp.leftContext === "" && RegExp["$` + "`" + `"] === "" &&
	RegExp.rightContext === "" && RegExp["$'"] === "";
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyDescriptors(t *testing.T) {
	const SCRIPT = `
	(function() {
		var names = ["$1","$2","$9","input","$_","lastMatch","$&","lastParen","$+","leftContext","$` + "`" + `","rightContext","$'"];
		for (var i = 0; i < names.length; i++) {
			var d = Object.getOwnPropertyDescriptor(RegExp, names[i]);
			if (!d || d.enumerable !== false || d.configurable !== true || typeof d.get !== "function") return false;
		}
		// input has a setter, the read-only ones do not
		if (typeof Object.getOwnPropertyDescriptor(RegExp, "input").set !== "function") return false;
		if (Object.getOwnPropertyDescriptor(RegExp, "lastMatch").set !== undefined) return false;
		if (Object.getOwnPropertyDescriptor(RegExp, "$1").set !== undefined) return false;
		return true;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyMinimalRepro1(t *testing.T) {
	const SCRIPT = `
	/[?&]params=([\d.+-]+)_([\d.+-]*)_?([\d.+-]*)_?([NSZ])_([\d.+-]+)/.exec("?params=35.5_139_0_N_1");
	RegExp.$1 === "35.5" && RegExp.$2 === "139" && RegExp.$3 === "0" && RegExp.$4 === "N" && RegExp.$5 === "1";
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyMinimalRepro2(t *testing.T) {
	const SCRIPT = `
	"abc123".match(/([a-z]+)(\d+)/);
	typeof RegExp.$1 + "/" + RegExp.$1 + "/" + RegExp.$2 + "/" + RegExp["$&"] + "/" + RegExp.input;
	`
	testScript(SCRIPT, valStr(stringValueFromRaw("string/abc/123/abc123/abc123")), t)
}

func TestRegExpLegacyExecAndTest(t *testing.T) {
	const SCRIPT = `
	(function() {
		var r = /(a+)(b*)/;
		var m = r.exec("xxaabb yy");
		if (RegExp.$1 !== "aa" || RegExp.$2 !== "bb") return false;
		if (RegExp.lastMatch !== "aabb" || RegExp["$&"] !== "aabb") return false;
		if (RegExp.leftContext !== "xx" || RegExp["$` + "`" + `"] !== "xx") return false;
		if (RegExp.rightContext !== " yy" || RegExp["$'"] !== " yy") return false;
		if (RegExp.input !== "xxaabb yy" || RegExp.$_ !== "xxaabb yy") return false;
		if (RegExp.lastParen !== "bb" || RegExp["$+"] !== "bb") return false;
		// failed exec must not change the values
		if (r.exec("zzz") !== null) return false;
		if (RegExp.$1 !== "aa" || RegExp.input !== "xxaabb yy") return false;
		// test(): success updates, failure does not
		if (!/(c+)/.test("abc")) return false;
		if (RegExp.$1 !== "c" || RegExp.input !== "abc") return false;
		if (/(z+)/.test("abc")) return false;
		if (RegExp.$1 !== "c" || RegExp.input !== "abc") return false;
		return true;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyLastParenSkipsNonParticipating(t *testing.T) {
	const SCRIPT = `
	(function() {
		// group 2 does not participate, group 3 does: lastParen is group 3
		/(a)|(b)/.exec("b");
		if (RegExp.$1 !== "" || RegExp.$2 !== "b") return false;
		/(x)(y)?(z)/.exec("xz");
		if (RegExp.$2 !== "") return false;
		if (RegExp.lastParen !== "z" || RegExp["$+"] !== "z") return false;
		// no groups at all: lastParen is ""
		/abc/.exec("abc");
		if (RegExp.lastParen !== "") return false;
		// groups beyond $9 are not exposed, missing groups are ""
		/(1)(2)(3)(4)(5)(6)(7)(8)(9)(0)/.exec("1234567890");
		if (RegExp.$9 !== "9") return false;
		return true;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyStringMethods(t *testing.T) {
	const SCRIPT = `
	(function() {
		// match, non-global (exec path)
		"foo42bar".match(/(o+)(\d+)/);
		if (RegExp.$1 !== "oo" || RegExp.$2 !== "42" || RegExp.input !== "foo42bar") return false;
		// match, global (fast path, last match wins)
		"a1 b2".match(/([a-z])(\d)/g);
		if (RegExp.$1 !== "b" || RegExp.$2 !== "2" || RegExp.lastMatch !== "b2") return false;
		// match with no result must not update
		"zzz".match(/([a-z])(\d)/g);
		if (RegExp.$1 !== "b") return false;
		// matchAll
		var it = "x3 y4".matchAll(/([a-z])(\d)/g);
		it.next(); it.next();
		if (RegExp.$1 !== "y" || RegExp.$2 !== "4") return false;
		// search
		"hello 123".search(/(\d+)/);
		if (RegExp.$1 !== "123" || RegExp.leftContext !== "hello ") return false;
		// replace, non-global
		"abc123".replace(/([a-z]+)(\d+)/, "$2$1");
		if (RegExp.$1 !== "abc" || RegExp.$2 !== "123") return false;
		// replace, global (last match wins)
		"a1 b2".replace(/([a-z])(\d)/g, "$1");
		if (RegExp.$1 !== "b" || RegExp.$2 !== "2") return false;
		// split
		"a1b2c".split(/(\d)/);
		if (RegExp.$1 !== "2" || RegExp.input !== "a1b2c") return false;
		return true;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyInputSetter(t *testing.T) {
	const SCRIPT = `
	(function() {
		/(a)/.exec("a");
		RegExp.input = "set-by-hand";
		if (RegExp.input !== "set-by-hand" || RegExp.$_ !== "set-by-hand") return false;
		// other properties are unaffected by the input setter
		if (RegExp.$1 !== "a") return false;
		return true;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyWikiMiniAtlas(t *testing.T) {
	const SCRIPT = `
	(function() {
		var coord_filter = /[?&]params=([\d.+-]+)_([\d.+-]*)_?([\d.+-]*)_?([NSZ])_([\d.+-]+)_([\d.+-]*)_?([\d.+-]*)_?([EOW])([^&=<>|]{0,250})/;
		var link = { href: "https://example.org/wiki?params=35_05_58_N_137_47_39_E_type:waterbody_region:JP" };
		if (!coord_filter.exec(link.href)) return false;
		var marker = {};
		marker.lat = (1.0*RegExp.$1) + ((RegExp.$2||0)/60.0) + ((RegExp.$3||0)/3600.0);
		marker.lon = (1.0*RegExp.$5) + ((RegExp.$6||0)/60.0) + ((RegExp.$7||0)/3600.0);
		var coord_params = RegExp.$9;
		var coord_digits = RegExp.$3 ? 4 : RegExp.$2 ? 2 : RegExp.$1.length - (RegExp.$1+'.').indexOf('.') - 1;
		return RegExp.$4 === "N" && RegExp.$8 === "E" &&
			coord_params === "_type:waterbody_region:JP" && coord_digits === 4 &&
			Math.abs(marker.lat - (35 + 5/60 + 58/3600)) < 1e-9 &&
			Math.abs(marker.lon - (137 + 47/60 + 39/3600)) < 1e-9;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyGetterThisCheck(t *testing.T) {
	const SCRIPT = `
	(function() {
		var get = Object.getOwnPropertyDescriptor(RegExp, "$1").get;
		try {
			get.call({});
			return false;
		} catch (e) {
			if (!(e instanceof TypeError)) return false;
		}
		var set = Object.getOwnPropertyDescriptor(RegExp, "input").set;
		try {
			set.call({}, "x");
			return false;
		} catch (e) {
			if (!(e instanceof TypeError)) return false;
		}
		// called on RegExp itself it works
		return get.call(RegExp) === RegExp.$1;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}

func TestRegExpLegacyPlainStringReplaceDoesNotUpdate(t *testing.T) {
	const SCRIPT = `
	(function() {
		/(a)(\d)/.exec("a1");
		if (RegExp.$1 !== "a") return false;
		// plain string search in replace is not a regexp match
		"xa1y".replace("a1", "b");
		if (RegExp.$1 !== "a" || RegExp.input !== "a1") return false;
		return true;
	})();
	`
	testScript(SCRIPT, valueTrue, t)
}
