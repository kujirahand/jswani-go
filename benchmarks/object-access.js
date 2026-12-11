/*
 * object-access
 * Original to this suite (no external origin). Stresses property access on
 * plain objects: dot and bracket access, dynamic keys, nested objects, method
 * calls, the `in` operator and hasOwnProperty, adding/deleting properties,
 * and Object.keys / values / entries / for-in enumeration.
 *
 * Parameters: 3000 Rec objects (constructor function with a prototype
 * method), scanned 8 times per access pattern (4 for `in` and add/delete); a
 * 500-key object enumerated 40 times per technique. The result is
 * a ":"-joined string of integer checksums, one per operation group.
 * Expected result: 38387256:38375256:335592:2387256:324000:18012000:20000:4990000:5105600:4990000 (verified against Node.js v24).
 */
(function () {
  function Rec(i) {
    this.id = i;
    this.name = "item" + i;
    this.x = i % 100;
    this.y = (i * 7) % 101;
    this.active = i % 2 === 0;
    this.nested = { a: i % 13, b: i % 17 };
  }
  Rec.prototype.getSum = function () {
    return this.x + this.y;
  };

  var recs = [];
  for (var i = 0; i < 3000; i++) {
    recs.push(new Rec(i));
  }

  // dot access
  var r1 = 0;
  for (var a = 0; a < 8; a++) {
    for (var i1 = 0; i1 < recs.length; i1++) {
      var o = recs[i1];
      r1 += o.id + o.x + o.y + (o.active ? 1 : 0);
    }
  }

  // bracket access with a variable / dynamic key
  var keys = ["x", "y", "id"];
  var r2 = 0;
  for (var b = 0; b < 8; b++) {
    for (var i2 = 0; i2 < recs.length; i2++) {
      var o2 = recs[i2];
      for (var k = 0; k < keys.length; k++) {
        r2 += o2[keys[k]];
      }
    }
  }

  // nested access
  var r3 = 0;
  for (var c = 0; c < 8; c++) {
    for (var i3 = 0; i3 < recs.length; i3++) {
      r3 += recs[i3].nested.a + recs[i3].nested.b;
    }
  }

  // method calls
  var r4 = 0;
  for (var d = 0; d < 8; d++) {
    for (var i4 = 0; i4 < recs.length; i4++) {
      r4 += recs[i4].getSum();
    }
  }

  // `in` and hasOwnProperty
  var r5 = 0;
  for (var e = 0; e < 4; e++) {
    for (var i5 = 0; i5 < recs.length; i5++) {
      var o5 = recs[i5];
      if ("x" in o5) {
        r5++;
      }
      if ("getSum" in o5) {
        r5 += 2;
      }
      if (o5.hasOwnProperty("getSum")) {
        r5 += 4;
      }
      if (o5.hasOwnProperty("name")) {
        r5 += 8;
      }
      if (!("zzz" in o5)) {
        r5 += 16;
      }
    }
  }

  // adding and deleting properties
  var r6 = 0;
  for (var f = 0; f < 4; f++) {
    for (var i6 = 0; i6 < recs.length; i6++) {
      var o6 = recs[i6];
      o6.extra = i6;
      o6.extra2 = f;
      r6 += o6.extra + o6.extra2;
      delete o6.extra;
      delete o6.extra2;
    }
  }

  // enumeration of a 500-key object
  var big = {};
  for (var n = 0; n < 500; n++) {
    big["key" + n] = n;
  }
  var r7 = 0;
  var r8 = 0;
  var r9 = 0;
  var r10 = 0;
  for (var g = 0; g < 40; g++) {
    var ks = Object.keys(big);
    r7 += ks.length;
    var vs = Object.values(big);
    for (var v = 0; v < vs.length; v++) {
      r8 += vs[v];
    }
    var es = Object.entries(big);
    for (var q = 0; q < es.length; q++) {
      r9 += es[q][0].length + es[q][1];
    }
    for (var p in big) {
      r10 += big[p];
    }
  }

  var result = r1 + ":" + r2 + ":" + r3 + ":" + r4 + ":" + r5 + ":" + r6 + ":" +
    r7 + ":" + r8 + ":" + r9 + ":" + r10;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
