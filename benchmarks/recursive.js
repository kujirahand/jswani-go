/*
 * recursive
 * Known from: SunSpider (controlflow-recursive); Ackermann, Fibonacci and
 * Takeuchi functions are also part of the Benchmarks Game / "Great Computer
 * Language Shootout" suite.
 *
 * Parameters: ack(3, 6), fib(24), tak(18, 12, 6), repeated 23 times.
 * Expected result: 23 * (509 + 75025 + 7) = 1737443.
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
  var result = 0;
  var a = 0;
  var f = 0;
  var t = 0;
  for (var rep = 0; rep < 23; rep++) {
    a = ack(3, 6);
    f = fib(24);
    t = tak(18, 12, 6);
    result += a + f + t;
  }
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log("ack(3,6)=" + a + " fib(24)=" + f + " tak(18,12,6)=" + t);
    console.log(result);
  }
})();
