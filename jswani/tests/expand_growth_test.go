package tests

import (
	"testing"
)

// Semantic tests for arrayObject.expand growing through append
// (issue #36 PR-3). They pin the observable behaviour that must not
// change when the backing store is regrown: values, holes, length,
// sparse migration and frozen arrays.

func TestExpandGrowthPushMany(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		for (var i = 0; i < 20000; i++) { a.push(i); }
		var sum = 0;
		for (var i = 0; i < a.length; i++) { sum += a[i]; }
		return [a.length, sum, a[0], a[1023], a[1024], a[19999]].join(",");
	})()`, "20000,199990000,0,1023,1024,19999")
}

func TestExpandGrowthBoundaryAndShrinkRegrow(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = new Array(1024);
		for (var i = 0; i < 1024; i++) { a[i] = i; }
		var ok = a.length === 1024;
		for (var i = 0; i < 1024; i++) { if (a[i] !== i) { ok = false; } }
		a.length = 512;
		a.length = 1024;
		for (var i = 0; i < 512; i++) { if (a[i] !== i) { ok = false; } }
		for (var i = 512; i < 1024; i++) { if (a[i] !== undefined) { ok = false; } }
		a.push(2000);
		return [ok, a.length, a[1024]].join(",");
	})()`, "true,1025,2000")
}

func TestExpandGrowthSparseThreshold(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		a[4096] = 1;
		var res = [a.length, a[0], a[4095], a[4096]];
		var b = [];
		b[5000] = 1;
		res.push(b.length, b[0], b[4999], b[5000]);
		return res.join(",");
	})()`, "4097,,,1,5001,,,1")
}

func TestExpandGrowthPresetLength(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		a.length = 3000;
		a[2999] = 7;
		a.push(8);
		return [a.length, a[0], a[2999], a[3000]].join(",");
	})()`, "3001,,7,8")
}

func TestExpandGrowthFrozen(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [1];
		Object.freeze(a);
		try { a.push(2); } catch (e) {}
		a[1] = 3;
		return [a.length, a[0], a[1]].join(",");
	})()`, "1,1,")
}

func TestExpandGrowthJump(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		a[10000] = 42;
		return [a.length, a[0], a[9999], a[10000]].join(",");
	})()`, "10001,,,42")
}
