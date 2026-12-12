/*
 * spectral-norm
 * Known from: The Computer Language Benchmarks Game (spectral-norm).
 *
 * Approximates the spectral norm of an infinite matrix via the power method.
 * Parameter: n = 260.
 * Expected result: 1.274223898
 */
(function () {
  function A(i, j) {
    return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1);
  }

  function multiplyAv(n, v, av) {
    for (var i = 0; i < n; i++) {
      var sum = 0;
      for (var j = 0; j < n; j++) {
        sum += A(i, j) * v[j];
      }
      av[i] = sum;
    }
  }

  function multiplyAtv(n, v, atv) {
    for (var i = 0; i < n; i++) {
      var sum = 0;
      for (var j = 0; j < n; j++) {
        sum += A(j, i) * v[j];
      }
      atv[i] = sum;
    }
  }

  function multiplyAtAv(n, v, atav) {
    var u = new Array(n);
    multiplyAv(n, v, u);
    multiplyAtv(n, u, atav);
  }

  function spectralNorm(n) {
    var u = new Array(n);
    var v = new Array(n);
    var i;
    for (i = 0; i < n; i++) {
      u[i] = 1;
      v[i] = 0;
    }
    for (i = 0; i < 10; i++) {
      multiplyAtAv(n, u, v);
      multiplyAtAv(n, v, u);
    }
    var vBv = 0;
    var vv = 0;
    for (i = 0; i < n; i++) {
      vBv += u[i] * v[i];
      vv += v[i] * v[i];
    }
    return Math.sqrt(vBv / vv);
  }

  var result = spectralNorm(260).toFixed(9);
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
