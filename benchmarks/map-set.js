/*
 * map-set
 * Original to this suite (no external origin). Stresses ES6 Map and Set:
 * integer keys, string keys, object keys, set/get/has/delete, forEach,
 * for-of iteration, and set intersection/union workloads.
 *
 * Parameters: calibrated for ~500 ms/op on jswani (86 rounds each of integer
 * Map, string Map, object Map, and Set operations).
 * Expected result: 47578983:47328633:62536663:210700 (verified across jswani, goja and quickjs).
 */
(function () {
  const MOD = 1000000007;

  // (1) Map with integer keys: set, get, has, delete, iteration.
  let r1 = 0;
  for (let round = 0; round < 86; round++) {
    const m = new Map();
    for (let i = 0; i < 5000; i++) {
      m.set(i, (i * 7 + round) % 10000);
    }
    for (let i = 0; i < 5000; i++) {
      if (m.has(i)) {
        r1 = (r1 + m.get(i)) % MOD;
      }
    }
    for (let i = 0; i < 5000; i += 3) {
      m.delete(i);
    }
    m.forEach(function (v, k) {
      r1 = (r1 + k + v) % MOD;
    });
  }

  // (2) Map with string keys.
  const keys = [];
  for (let i = 0; i < 2000; i++) {
    keys.push("k" + i + "_" + (i % 31));
  }
  let r2 = 0;
  for (let round = 0; round < 86; round++) {
    const m = new Map();
    for (let i = 0; i < keys.length; i++) {
      m.set(keys[i], i * 3 + round);
    }
    for (let i = 0; i < keys.length; i++) {
      r2 = (r2 + m.get(keys[i])) % MOD;
    }
    for (const [k, v] of m) {
      r2 = (r2 + k.length + v) % MOD;
    }
  }

  // (3) Map with object keys.
  const objs = [];
  for (let i = 0; i < 1500; i++) {
    objs.push({ id: i });
  }
  let r3 = 0;
  for (let round = 0; round < 86; round++) {
    const m = new Map();
    for (let i = 0; i < objs.length; i++) {
      m.set(objs[i], (i * 5 + round) % 997);
    }
    for (let i = 0; i < objs.length; i++) {
      r3 = (r3 + m.get(objs[i])) % MOD;
    }
    for (let i = 0; i < objs.length; i += 2) {
      m.delete(objs[i]);
    }
    r3 = (r3 + m.size) % MOD;
  }

  // (4) Set operations: add, has, delete, intersection/union count.
  let r4 = 0;
  for (let round = 0; round < 86; round++) {
    const a = new Set();
    const b = new Set();
    for (let i = 0; i < 3000; i++) {
      a.add((i * 3 + round) % 4500);
      b.add((i * 5 + round) % 4500);
    }
    let common = 0;
    for (const v of a) {
      if (b.has(v)) {
        common++;
      }
    }
    for (let i = 0; i < 1500; i += 2) {
      a.delete(i);
    }
    r4 = (r4 + common + a.size + b.size) % MOD;
  }

  const result = r1 + ":" + r2 + ":" + r3 + ":" + r4;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
