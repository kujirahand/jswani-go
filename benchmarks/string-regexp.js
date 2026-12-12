/*
 * string-regexp
 * Original to this suite (no external origin). Stresses RegExp and the
 * regexp-taking String methods over 5000 deterministic log-like lines such as
 * "2026-01-05 INFO user123 action=login status=200 duration=45ms": test,
 * exec with captures, match with /g, replace with $1 and with a function,
 * split by regexp and search. No pattern can backtrack catastrophically.
 *
 * Parameters: 5000 lines generated with a Park-Miller LCG (seed 123456789);
 * 19 outer rounds where test/exec/match run over all lines, and replace
 * (capture and function), split-by-regexp and search over the first 2500 lines.
 * The result is a ":"-joined string of match counts and checksums.
 * Expected result: 31084:23199:95000:33287278:47152433:1143648:570000:95000:5724187:427500:95000:4636513 (verified across jswani, goja and quickjs).
 */
(function () {
  var seed = 123456789;
  function next() {
    seed = (seed * 48271) % 2147483647;
    return seed;
  }

  function pad2(n) {
    return (n < 10 ? "0" : "") + n;
  }

  var levels = ["INFO", "WARN", "ERROR"];
  var actions = ["login", "logout", "view", "update"];
  var statuses = [200, 404, 500, 302];

  var lines = [];
  for (var i = 0; i < 5000; i++) {
    var rnd = next();
    lines.push(
      "2026-01-" + pad2(1 + (i % 28)) + " " + levels[rnd % 3] +
      " user" + (rnd % 500) + " action=" + actions[(rnd >> 3) % 4] +
      " status=" + statuses[(rnd >> 5) % 4] +
      " duration=" + (rnd % 1000) + "ms"
    );
  }

  var reLine = /^(\d{4})-(\d{2})-(\d{2}) (INFO|WARN|ERROR) (user\d+) action=(\w+) status=(\d+) duration=(\d+)ms$/;
  var reError = /ERROR/;
  var reServer = /status=5\d\d/;

  // test
  var errors = 0;
  var servers = 0;
  var statusSum = 0;
  var durationSum = 0;
  var userLen = 0;
  var matched = 0;
  var numbers = 0;
  var users = 0;
  var replLen = 0;
  var fields = 0;
  var lineCount = 0;
  var searchSum = 0;
  var text = lines.join("\n");

  for (var round = 0; round < 19; round++) {
  for (var a = 0; a < lines.length; a++) {
    if (reError.test(lines[a])) {
      errors++;
    }
    if (reServer.test(lines[a])) {
      servers++;
    }
  }

  // exec with captures
  for (var b = 0; b < lines.length; b++) {
    var m = reLine.exec(lines[b]);
    if (m !== null) {
      matched++;
      statusSum += parseInt(m[7], 10);
      durationSum += parseInt(m[8], 10);
      userLen += m[5].length + m[6].length;
    }
  }

  // match with /g
  for (var c = 0; c < lines.length; c++) {
    numbers += lines[c].match(/\d+/g).length;
  }
  users += text.match(/user\d+/g).length;

  // replace with capture groups and with a function
  for (var d = 0; d < 2500; d++) {
    var r1 = lines[d].replace(/user(\d+)/, "U-$1");
    var r2 = r1.replace(/(\w+)=(\d+)/g, function (all, k, v) {
      return k + ":" + (parseInt(v, 10) + 1);
    });
    replLen += r1.length + r2.length;
  }

  // split by regexp
  for (var e = 0; e < 2500; e++) {
    fields += lines[e].split(/[ =]+/).length;
  }
  lineCount += text.split(/\n/).length;

  // search
  for (var f = 0; f < 2500; f++) {
    searchSum += lines[f].search(/status/) + lines[f].search(/ms$/);
  }
  }

  var result = errors + ":" + servers + ":" + matched + ":" + statusSum + ":" +
    durationSum + ":" + userLen + ":" + numbers + ":" + users + ":" +
    replLen + ":" + fields + ":" + lineCount + ":" + searchSum;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
