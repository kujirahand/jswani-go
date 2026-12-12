/*
 * string-concat
 * Original to this suite (no external origin). Stresses the common ways of
 * building strings: `+=` in a loop, Array.prototype.join, template literals,
 * String.prototype.repeat and String.prototype.concat.
 *
 * Parameters: 12000 rounds of 64 `+=` appends; 80 rounds of joining 20000
 * pieces; 240000 template literals; 8000 repeat() calls and 160000 concat()
 * calls. The result is "len1:sum1:len2:sum2:len3:sum3:len4:sum4" (total
 * lengths and sampled charCode checksums of the four patterns).
 * Expected result: 2592000:35520000:6999920:8368:4058890:21210000:3151250:9240500 (verified across jswani, goja and quickjs).
 */
(function () {
  var pieces = [];
  for (var i = 0; i < 16; i++) {
    pieces.push("p" + i + "-");
  }

  // (a) s += piece, built and discarded 12000 times.
  var len1 = 0;
  var sum1 = 0;
  for (var r = 0; r < 12000; r++) {
    var s = "";
    for (var k = 0; k < 64; k++) {
      s += pieces[k & 15];
    }
    len1 += s.length;
    for (var j = 0; j < s.length; j += 5) {
      sum1 += s.charCodeAt(j);
    }
  }

  // (b) Array of 20000 pieces joined, 80 times.
  var len2 = 0;
  var sum2 = 0;
  for (var rep = 0; rep < 80; rep++) {
    var arr = [];
    for (var n = 0; n < 20000; n++) {
      arr.push(pieces[n & 15]);
    }
    var joined = arr.join(",");
    len2 += joined.length;
    sum2 += joined.charCodeAt((rep * 7) % joined.length);
    sum2 += joined.charCodeAt(joined.length - 1);
  }

  // (c) Template literals.
  var len3 = 0;
  var sum3 = 0;
  for (var t = 0; t < 240000; t++) {
    var str = `item-${t}:${t % 7}/${pieces[t & 15]}`;
    len3 += str.length;
    sum3 += str.charCodeAt(str.length - 3);
  }

  // (d) repeat() and concat().
  var len4 = 0;
  var sum4 = 0;
  var base = "abcdefghij";
  for (var q = 0; q < 8000; q++) {
    var rp = base.repeat(1 + (q % 50));
    len4 += rp.length;
    sum4 += rp.charCodeAt(rp.length - 1);
  }
  for (var c = 0; c < 160000; c++) {
    var cc = pieces[c & 15].concat("x", String(c & 255));
    len4 += cc.length;
    sum4 += cc.charCodeAt(cc.length - 1);
  }

  var result = len1 + ":" + sum1 + ":" + len2 + ":" + sum2 + ":" +
    len3 + ":" + sum3 + ":" + len4 + ":" + sum4;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
