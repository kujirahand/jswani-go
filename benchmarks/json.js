/*
 * json
 * Original to this suite (no external origin). Stresses JSON.stringify and
 * JSON.parse on a large structured document: nested objects, arrays, strings,
 * numbers and booleans.
 *
 * Parameters: 5000 deterministic records (Park-Miller LCG, seed 987654321),
 * about 1 MB of JSON per stringify, 42 stringify/parse round trips with a
 * full scan of the parsed records, plus one round trip of a wrapper object
 * {items, total}. The result is "rounds:totalLen:checksum:activeCount:wrapperLen".
 * Expected result: 42:41151432:30927636:70014:989819 (verified across jswani, goja and quickjs).
 */
(function () {
  var seed = 987654321;
  function next() {
    seed = (seed * 48271) % 2147483647;
    return seed;
  }

  var MOD = 1000000007;
  var COUNT = 5000;

  var data = [];
  for (var i = 0; i < COUNT; i++) {
    data.push({
      id: i,
      name: "item-" + i,
      group: "g" + (i % 50),
      active: i % 3 === 0,
      score: next() % 10000,
      priceCents: next() % 100000,
      tags: ["t" + (i % 20), "u" + (i % 7)],
      meta: { x: i % 360, y: (i * 7) % 1000, flags: [i % 2 === 0, i % 5 === 0] },
      note: "note text " + i + " with some words"
    });
  }

  var rounds = 42;
  var totalLen = 0;
  var checksum = 0;
  var activeCount = 0;
  for (var r = 0; r < rounds; r++) {
    var text = JSON.stringify(data);
    totalLen += text.length;
    var parsed = JSON.parse(text);
    for (var k = 0; k < parsed.length; k++) {
      var rec = parsed[k];
      checksum = (checksum + rec.id + rec.score + rec.priceCents + rec.meta.x +
        rec.name.length + rec.tags[0].length + rec.tags[1].length) % MOD;
      if (rec.active) {
        activeCount++;
      }
    }
  }

  var wrapperText = JSON.stringify({ items: data, total: COUNT });
  var wrapper = JSON.parse(wrapperText);
  var wrapperLen = wrapperText.length + wrapper.items.length + wrapper.total;

  var result = rounds + ":" + totalLen + ":" + checksum + ":" + activeCount +
    ":" + wrapperLen;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
