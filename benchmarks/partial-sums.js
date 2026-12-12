/*
 * partial-sums
 * Known from: SunSpider (math-partial-sums); originally the Benchmarks Game.
 *
 * Computes nine partial sums (2/3 geometric, harmonic-like, Flint Hills,
 * Cookson Hills, Riemann zeta, Gregory, alternating harmonic, ...).
 * Parameters: n = 1024..131072 (doubling, as in SunSpider), repeated 3 times.
 * Expected result: the nine sums for n = 131072, formatted with toFixed(9).
 * (No published reference values; sums converge towards
 * 3, 3.1622..., 0.99..., Flint Hills ~30.31, Cookson Hills ~42.99, ...)
 */
(function () {
  function partial(n) {
    var a1 = 0.0;
    var a2 = 0.0;
    var a3 = 0.0;
    var a4 = 0.0;
    var a5 = 0.0;
    var a6 = 0.0;
    var a7 = 0.0;
    var a8 = 0.0;
    var a9 = 0.0;
    var twothirds = 2.0 / 3.0;
    var alt = -1.0;

    for (var k = 1; k <= n; k++) {
      var k2 = k * k;
      var k3 = k2 * k;
      var sk = Math.sin(k);
      var ck = Math.cos(k);
      alt = -alt;

      a1 += Math.pow(twothirds, k - 1);
      a2 += 1.0 / Math.sqrt(k);
      a3 += 1.0 / (k * (k + 1.0));
      a4 += 1.0 / (k3 * sk * sk);
      a5 += 1.0 / (k3 * ck * ck);
      a6 += 1.0 / k;
      a7 += 1.0 / k2;
      a8 += alt / (2.0 * k - 1.0);
      a9 += alt / k;
    }
    return [a1, a2, a3, a4, a5, a6, a7, a8, a9];
  }

  var sums;
  for (var rep = 0; rep < 3; rep++) {
    for (var i = 1024; i <= 131072; i *= 2) {
      sums = partial(i);
    }
  }

  var result = sums
    .map(function (v) {
      return v.toFixed(9);
    })
    .join("\n");
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
