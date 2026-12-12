/*
 * fannkuch-redux
 * Known from: The Computer Language Benchmarks Game (fannkuch-redux).
 *
 * Counts pancake flips over all permutations of 1..n.
 * Parameter: n = 8, repeated 5 times.
 * Expected result: checksum 8080 (5 * 1616), max flips 22 ("Pfannkuchen(8) = 22").
 * (Verified across jswani, goja and quickjs.)
 */
(function () {
  function fannkuch(n) {
    var perm = new Array(n);
    var perm1 = new Array(n);
    var count = new Array(n);
    var maxFlips = 0;
    var permCount = 0;
    var checksum = 0;
    var i;

    for (i = 0; i < n; i++) {
      perm1[i] = i;
    }

    var r = n;
    while (true) {
      while (r !== 1) {
        count[r - 1] = r;
        r--;
      }

      for (i = 0; i < n; i++) {
        perm[i] = perm1[i];
      }

      var flips = 0;
      var k;
      while ((k = perm[0]) !== 0) {
        var k2 = (k + 1) >> 1;
        for (i = 0; i < k2; i++) {
          var tmp = perm[i];
          perm[i] = perm[k - i];
          perm[k - i] = tmp;
        }
        flips++;
      }

      if (flips > maxFlips) {
        maxFlips = flips;
      }
      checksum += permCount % 2 === 0 ? flips : -flips;

      while (true) {
        if (r === n) {
          return [checksum, maxFlips];
        }
        var perm0 = perm1[0];
        for (i = 0; i < r; i++) {
          perm1[i] = perm1[i + 1];
        }
        perm1[r] = perm0;

        count[r]--;
        if (count[r] > 0) {
          break;
        }
        r++;
      }
      permCount++;
    }
  }

  var n = 8;
  var totalChecksum = 0;
  var maxFlips = 0;
  for (var rep = 0; rep < 5; rep++) {
    var res = fannkuch(n);
    totalChecksum += res[0];
    if (res[1] > maxFlips) {
      maxFlips = res[1];
    }
  }
  var result = totalChecksum + "\nPfannkuchen(" + n + ") = " + maxFlips;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
