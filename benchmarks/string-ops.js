/*
 * string-ops
 * Original to this suite (no external origin). Stresses the built-in
 * String.prototype methods over a ~20000 character text and 2000 words:
 * split/join, replace (string and regexp), indexOf/includes, slice/substring,
 * case conversion, trim, charCodeAt and startsWith/endsWith.
 *
 * Parameters: text of about 20000 characters (a repeated sentence), 2000
 * generated words ("word" + i + suffix); 12 outer rounds of all operation
 * groups (8 rounds of split/join and of each replace, 30000 slice/substring
 * iterations, 15 rounds of case conversion and startsWith, 3 charCodeAt
 * passes per outer round). The result is a ":"-joined string of lengths,
 * counts and checksums, one per operation group.
 * Expected result: 20025:2306976:2140980:1956144:148704:39191040:4828440:5813520:66242700:440100 (verified across jswani, goja and quickjs).
 */
(function () {
  var sentence = "The quick brown fox jumps over the lazy dog. ";
  var text = sentence.repeat(Math.ceil(20000 / sentence.length));

  var words = [];
  for (var i = 0; i < 2000; i++) {
    var suffix = i % 3 === 0 ? "Alpha" : (i % 3 === 1 ? "beta" : "Gamma");
    words.push("word" + i + suffix);
  }

  var r1 = 0;
  var r2 = 0;
  var r3 = 0;
  var r4 = 0;
  var r5 = 0;
  var r6 = 0;
  var r7 = 0;
  var r8 = 0;
  var r9 = 0;

  for (var round = 0; round < 12; round++) {
    // split / join round trips.
    for (var a = 0; a < 8; a++) {
    var parts = text.split(" ");
    var joined = parts.join("-");
    r1 += parts.length + joined.length;
  }

  // replace with a string argument.
  for (var b = 0; b < 8; b++) {
    r2 += text.replace("quick", "slow").length;
  }
  for (var w = 0; w < words.length; w++) {
    r2 += words[w].replace("word", "w").length;
  }

  // replace with a regexp.
  for (var c = 0; c < 8; c++) {
    var rep = text.replace(/[aeiou]/g, "*");
    r3 += rep.length + rep.indexOf("*", c * 100);
  }

  // indexOf / includes scans.
  var pos = 0;
  while ((pos = text.indexOf("fox", pos)) !== -1) {
    r4++;
    pos += 3;
  }
  var haystack = words.slice(0, 50).join(" ");
  for (var d = 0; d < words.length; d++) {
    if (haystack.includes(words[d])) {
      r4++;
    }
    r4 += haystack.indexOf(words[d]);
  }

  // slice / substring.
  for (var e = 0; e < 30000; e++) {
    var off = e % 1000;
    var s1 = text.slice(off, off + 10);
    var s2 = text.substring(off + 5, off + 12);
    r5 += s1.length + s2.length + s1.charCodeAt(0);
  }

  // toUpperCase / toLowerCase.
  for (var f = 0; f < 15; f++) {
    r6 += text.toUpperCase().toLowerCase().length;
  }
  for (var g = 0; g < words.length; g++) {
    r6 += words[g].toUpperCase().charCodeAt(4);
  }

  // trim on padded strings.
  for (var h = 0; h < 20; h++) {
    for (var k = 0; k < words.length; k++) {
      var padded = "   " + words[k] + "  \t\n";
      r7 += padded.trim().length;
    }
  }

  // charCodeAt over the whole text.
  for (var m = 0; m < 3; m++) {
    for (var n = 0; n < text.length; n++) {
      r8 += text.charCodeAt(n);
    }
  }

  // startsWith / endsWith.
  for (var p = 0; p < 15; p++) {
    for (var q = 0; q < words.length; q++) {
      var wd = words[q];
      if (wd.startsWith("word1")) {
        r9++;
      }
      if (wd.endsWith("beta")) {
        r9 += 2;
      }
    }
  }
  }

  var result = text.length + ":" + r1 + ":" + r2 + ":" + r3 + ":" + r4 + ":" +
    r5 + ":" + r6 + ":" + r7 + ":" + r8 + ":" + r9;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
