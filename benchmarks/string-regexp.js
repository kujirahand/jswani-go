/*
 * string-regexp
 * Original to this suite (no external origin). Stresses RegExp and the
 * regexp-taking String methods over 5000 deterministic log-like lines such as
 * "2026-01-05 INFO user123 action=login status=200 duration=45ms": test,
 * exec with captures, match with /g, replace with $1 and with a function,
 * split by regexp and search. No pattern can backtrack catastrophically.
 *
 * Parameters: 5000 lines generated with a Park-Miller LCG (seed 123456789);
 * test/exec/match run over all lines, replace (capture and function),
 * split-by-regexp and search over the first 2500 lines only.
 * The result is a ":"-joined string of match counts and checksums.
 * Expected result: 1636:1221:5000:1751962:2481707:60192:30000:5000:301273:22500:5000:244027 (verified against Node.js v24).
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
  for (var a = 0; a < lines.length; a++) {
    if (reError.test(lines[a])) {
      errors++;
    }
    if (reServer.test(lines[a])) {
      servers++;
    }
  }

  // exec with captures
  var statusSum = 0;
  var durationSum = 0;
  var userLen = 0;
  var matched = 0;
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
  var numbers = 0;
  for (var c = 0; c < lines.length; c++) {
    numbers += lines[c].match(/\d+/g).length;
  }
  var text = lines.join("\n");
  var users = text.match(/user\d+/g).length;

  // replace with capture groups and with a function
  var replLen = 0;
  for (var d = 0; d < 2500; d++) {
    var r1 = lines[d].replace(/user(\d+)/, "U-$1");
    var r2 = r1.replace(/(\w+)=(\d+)/g, function (all, k, v) {
      return k + ":" + (parseInt(v, 10) + 1);
    });
    replLen += r1.length + r2.length;
  }

  // split by regexp
  var fields = 0;
  for (var e = 0; e < 2500; e++) {
    fields += lines[e].split(/[ =]+/).length;
  }
  var lineCount = text.split(/\n/).length;

  // search
  var searchSum = 0;
  for (var f = 0; f < 2500; f++) {
    searchSum += lines[f].search(/status/) + lines[f].search(/ms$/);
  }

  var result = errors + ":" + servers + ":" + matched + ":" + statusSum + ":" +
    durationSum + ":" + userLen + ":" + numbers + ":" + users + ":" +
    replLen + ":" + fields + ":" + lineCount + ":" + searchSum;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
