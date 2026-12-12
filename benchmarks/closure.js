/*
 * closure
 * Original to this suite (no external origin). Stresses lexical scoping
 * (let/const), closure allocation, upvalue reads and writes, nested closures,
 * currying, and callback dispatch over closure arrays.
 *
 * Parameters: calibrated for ~500 ms/op on jswani (180 counter rounds, 240000
 * nested closures, 240 block-let rounds, 360000 compose calls).
 * Expected result: 14323320:84984806:89172840:133623548 (verified across jswani, goja and quickjs).
 */
(function () {
  const MOD = 1000000007;

  // (1) Mutable upvalue counters created by a factory.
  function makeCounter(start, step) {
    let val = start;
    return function (delta) {
      val = (val + step + delta) % MOD;
      return val;
    };
  }

  let r1 = 0;
  for (let round = 0; round < 180; round++) {
    const counters = [];
    for (let i = 0; i < 200; i++) {
      counters.push(makeCounter(i * 3 + round, (i % 7) + 1));
    }
    for (let k = 0; k < 200; k++) {
      const fn = counters[k % counters.length];
      r1 = (r1 + fn(k % 13)) % MOD;
    }
  }

  // (2) Nested closures (3 levels of captured lexical variables).
  function makePipeline(a) {
    let acc = a;
    return function (b) {
      const scale = (b % 5) + 1;
      return function (c) {
        acc = (acc + b * scale + c) % MOD;
        return acc;
      };
    };
  }

  let r2 = 0;
  for (let i = 0; i < 240000; i++) {
    const stage1 = makePipeline(i % 97);
    const stage2 = stage1((i * 3) % 53);
    r2 = (r2 + stage2(i % 19) + stage2((i + 1) % 19)) % MOD;
  }

  // (3) Block-scoped let closures inside a loop.
  let r3 = 0;
  for (let round = 0; round < 240; round++) {
    const fns = [];
    for (let i = 0; i < 500; i++) {
      const base = (i * 11 + round) % 997;
      let local = i;
      fns.push(function (x) {
        local = (local + base + x) % MOD;
        return local;
      });
    }
    for (let j = 0; j < fns.length; j++) {
      r3 = (r3 + fns[j](j & 15)) % MOD;
    }
  }

  // (4) Higher-order compose / map-reduce with capturing lambdas.
  function compose(f, g) {
    return function (x) {
      return f(g(x));
    };
  }

  let r4 = 0;
  for (let i = 0; i < 360000; i++) {
    const k = (i % 11) + 1;
    const bias = i % 29;
    const fn = compose(
      function (v) { return (v * k + bias) % MOD; },
      function (v) { return (v + k * 3) % MOD; }
    );
    r4 = (r4 + fn(i % 1000)) % MOD;
  }

  const result = r1 + ":" + r2 + ":" + r3 + ":" + r4;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
