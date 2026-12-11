/*
 * array-ops
 * Original to this suite (no external origin). Stresses the built-in
 * Array.prototype methods: push/pop, map/filter/reduce chains, slice/splice,
 * indexOf/includes, concat, flat, join, reverse, fill and forEach.
 *
 * Parameters: 20000 numbers from a Park-Miller LCG (seed 123456789) reduced
 * mod 100000, 2000 strings, 100000 push/pop, 3 map/filter/reduce rounds, 2000
 * slice/splice iterations, 25 concats, 2 flat rounds, 3 rounds each of join,
 * reverse and forEach, 8 fill rounds. A large 100000-element array from the
 * same LCG goes through 1 round of map/filter/reduce, plus indexOf and a
 * slice checksum. The result is a ":"-joined string of integer checksums and
 * lengths.
 * Expected result: 4999950000:1990173810:101193468:990743:1245400:32000:353519:198527:160028:923394080:697187728 (verified against Node.js v24).
 */
(function () {
  var seed = 123456789;
  function next() {
    seed = (seed * 48271) % 2147483647;
    return seed;
  }

  var nums = [];
  for (var i = 0; i < 20000; i++) {
    nums.push(next() % 100000);
  }
  var strs = [];
  for (var s = 0; s < 2000; s++) {
    strs.push("s" + (nums[s] % 977));
  }

  // push / pop
  var r1 = 0;
  var stack = [];
  for (var a = 0; a < 100000; a++) {
    stack.push(a);
  }
  while (stack.length > 0) {
    r1 += stack.pop();
  }

  // map / filter / reduce chains
  var r2 = 0;
  for (var b = 0; b < 3; b++) {
    r2 += nums
      .map(function (x) { return x * 2 + b; })
      .filter(function (x) { return x % 3 === 0; })
      .reduce(function (acc, x) { return (acc + x) % 1000000007; }, 0);
  }

  // slice / splice
  var r3 = 0;
  for (var c = 0; c < 2000; c++) {
    var part = nums.slice(c % 1000, (c % 1000) + 100);
    part.splice(10, 5);
    part.splice(20, 0, 1, 2, 3);
    r3 += part.length + part[10] + part[21];
  }

  // indexOf / includes
  var r4 = 0;
  for (var d = 0; d < 100; d++) {
    r4 += nums.indexOf(nums[(d * 197) % 20000]);
    if (nums.includes(-1 - d)) {
      r4 += 1000000;
    }
  }
  for (var e = 0; e < 200; e++) {
    r4 += strs.indexOf(strs[(e * 7) % 2000]);
    if (strs.includes("none" + e)) {
      r4 += 1000000;
    }
  }

  // concat
  var r5 = 0;
  var left = nums.slice(0, 1000);
  var right = nums.slice(1000, 2000);
  for (var f = 0; f < 25; f++) {
    var both = left.concat(right, [f]);
    r5 += both.length + both[1500];
  }

  // flat on nested arrays
  var nested = [];
  for (var g = 0; g < 2000; g++) {
    nested.push([g, [g + 1, [g + 2]]]);
  }
  var r6 = 0;
  for (var h = 0; h < 2; h++) {
    r6 += nested.flat().length + nested.flat(2).length + nested.flat(Infinity).length;
  }

  // join
  var r7 = 0;
  for (var j = 0; j < 3; j++) {
    var joined = nums.join(",");
    r7 += joined.length + joined.charCodeAt(j);
  }

  // reverse
  var r8 = 0;
  var rev = nums.slice();
  for (var k = 0; k < 3; k++) {
    rev.reverse();
    r8 += rev[k];
  }

  // fill
  var r9 = 0;
  for (var m = 0; m < 8; m++) {
    var filled = new Array(20000).fill(m);
    r9 += filled.length + filled[19999];
  }

  // forEach accumulation
  var r10 = 0;
  for (var n = 0; n < 3; n++) {
    nums.forEach(function (x, idx) {
      r10 = (r10 + x * (idx % 7)) % 1000000007;
    });
  }

  // Large array: 100000 numbers from the same LCG.
  var big = [];
  for (var z = 0; z < 100000; z++) {
    big.push(next() % 100000);
  }
  var r11 = 0;
  for (var y = 0; y < 1; y++) {
    r11 += big
      .map(function (x) { return x * 3 + 1; })
      .filter(function (x) { return x % 4 !== 0; })
      .reduce(function (acc, x) { return (acc + x) % 1000000007; }, 0);
  }
  r11 += big.indexOf(big[99999]);
  var bigPart = big.slice(50000, 60000);
  for (var w = 0; w < bigPart.length; w++) {
    r11 = (r11 + bigPart[w] * (w % 13 + 1)) % 1000000007;
  }

  var result = r1 + ":" + r2 + ":" + r3 + ":" + r4 + ":" + r5 + ":" + r6 + ":" +
    r7 + ":" + r8 + ":" + r9 + ":" + r10 + ":" + r11;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
