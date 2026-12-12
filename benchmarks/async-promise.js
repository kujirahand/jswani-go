/*
 * async-promise
 * Original to this suite (no external origin). Stresses modern JS async
 * execution: async/await, Promise.resolve/.then chains, new Promise,
 * Promise.all, Promise.race, and microtask queue throughput.
 *
 * Note: uses ES2017 async/await and Promise microtasks; unsupported engines
 * are skipped gracefully by the comparison harness.
 * Parameters: calibrated for ~500 ms/op on jswani (90000 nested awaits, 45000
 * Promise.resolve chains, 6800 Promise.all batches, 22500 Promise.race calls).
 * Expected result: 9180000:22480994:162490265:11113382 (verified across jswani, goja and quickjs).
 */
(function () {
  const MOD = 1000000007;

  async function addOne(x) {
    return x + 1;
  }

  async function nestedAwait(x) {
    const a = await addOne(x);
    const b = await addOne(a);
    return a + b;
  }

  async function main() {
    // (1) Sequential async/await calls in a loop.
    let r1 = 0;
    for (let i = 0; i < 90000; i++) {
      r1 = (r1 + (await nestedAwait(i % 100))) % MOD;
    }

    // (2) Promise.resolve().then() chains.
    let r2 = 0;
    for (let i = 0; i < 45000; i++) {
      const v = await Promise.resolve(i)
        .then(function (x) { return x * 2 + 1; })
        .then(function (x) { return x + (i % 7); })
        .then(function (x) { return x % 1000; });
      r2 = (r2 + v) % MOD;
    }

    // (3) Promise.all batches with new Promise.
    let r3 = 0;
    for (let round = 0; round < 6800; round++) {
      const batch = [];
      for (let j = 0; j < 16; j++) {
        const val = (round * 16 + j) % 997;
        batch.push(new Promise(function (resolve) {
          resolve(val * 3 + 1);
        }));
      }
      const vals = await Promise.all(batch);
      for (let k = 0; k < vals.length; k++) {
        r3 = (r3 + vals[k]) % MOD;
      }
    }

    // (4) Promise.race bursts.
    let r4 = 0;
    for (let i = 0; i < 22500; i++) {
      const winner = await Promise.race([
        Promise.resolve((i * 5) % 991),
        Promise.resolve((i * 7) % 991),
        Promise.resolve((i * 11) % 991)
      ]);
      r4 = (r4 + winner) % MOD;
    }

    const result = r1 + ":" + r2 + ":" + r3 + ":" + r4;
    globalThis.__result = result;
    if (typeof console !== "undefined") {
      console.log(result);
    }
  }

  main();
})();
