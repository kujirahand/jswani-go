/*
 * nsieve
 * Known from: SunSpider (access-nsieve); originally from the Benchmarks Game.
 *
 * Sieve of Eratosthenes counting the primes up to m.
 * Parameters: m = 40000, 20000, 10000, repeated 32 times.
 * Expected result: 32 * (4203 + 2262 + 1229) = 246208.
 */
(function () {
  function nsieve(m) {
    var flags = new Array(m + 1);
    var i;
    for (i = 2; i <= m; i++) {
      flags[i] = true;
    }
    var count = 0;
    for (i = 2; i <= m; i++) {
      if (flags[i]) {
        for (var k = i + i; k <= m; k += i) {
          flags[k] = false;
        }
        count++;
      }
    }
    return count;
  }

  var total = 0;
  for (var rep = 0; rep < 32; rep++) {
    total += nsieve(40000);
    total += nsieve(20000);
    total += nsieve(10000);
  }

  var result = total;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log("nsieve total primes: " + result);
  }
})();
