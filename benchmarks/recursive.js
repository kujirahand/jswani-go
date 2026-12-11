/*
 * recursive
 * Known from: SunSpider (controlflow-recursive); Ackermann, Fibonacci and
 * Takeuchi functions are also part of the Benchmarks Game / "Great Computer
 * Language Shootout" suite.
 *
 * Parameters: ack(3, 6), fib(24), tak(18, 12, 6).
 * Expected result: 509 + 75025 + 7 = 75541.
 */
(function () {
  function ack(m, n) {
    if (m === 0) {
      return n + 1;
    }
    if (n === 0) {
      return ack(m - 1, 1);
    }
    return ack(m - 1, ack(m, n - 1));
  }

  function fib(n) {
    if (n < 2) {
      return 1;
    }
    return fib(n - 2) + fib(n - 1);
  }

  function tak(x, y, z) {
    if (y >= x) {
      return z;
    }
    return tak(tak(x - 1, y, z), tak(y - 1, z, x), tak(z - 1, x, y));
  }

  // Note: this fib counts fib(0) = fib(1) = 1 (SunSpider's definition),
  // so fib(24) = 75025.
  var a = ack(3, 6);
  var f = fib(24);
  var t = tak(18, 12, 6);

  var result = a + f + t;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log("ack(3,6)=" + a + " fib(24)=" + f + " tak(18,12,6)=" + t);
    console.log(result);
  }
})();
