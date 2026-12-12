/*
 * string-large
 * Original to this suite (no external origin). Stresses String and RegExp
 * operations on one very large string: indexOf scans, includes, split by "\n"
 * and by " ", global replace, global match and many small slices.
 *
 * Parameters: a text of ~700000 characters (12000 lines of the form
 * "line N: the quick brown fox jumps over the lazy dog K\n"), built with
 * Array.prototype.push and join; 28 outer rounds over the big text (each round
 * includes 20000 slice iterations). The result is a ":"-joined string of
 * lengths, counts and sampled charCode checksums.
 * Expected result: 695650:336000:336000:2828:336028:3696028:3304:19478200:336000:336000:18151028:17920000:48254668 (verified across jswani, goja and quickjs).
 */
(function () {
  var chunks = [];
  for (var i = 0; i < 12000; i++) {
    chunks.push("line " + i + ": the quick brown fox jumps over the lazy dog " +
      (i % 97) + "\n");
  }
  var text = chunks.join("");
  var len = text.length;

  var foxes = 0;
  var lazies = 0;
  var inc = 0;
  var lineCount = 0;
  var wordCount = 0;
  var edgeLen = 0;
  var replacedLen = 0;
  var cats = 0;
  var lineMatches = 0;
  var sample = 0;
  var sliceLen = 0;
  var sliceSum = 0;

  for (var round = 0; round < 28; round++) {
    // (1) indexOf scans.
    var pos = 0;
    while ((pos = text.indexOf("fox", pos)) !== -1) {
      foxes++;
      pos += 3;
    }
    pos = 0;
    while ((pos = text.indexOf("lazy", pos)) !== -1) {
      lazies++;
      pos += 4;
    }

    // (2) includes.
    if (text.includes("line 11999:")) {
      inc += 1;
    }
    if (text.includes("jumps over the lazy cat")) {
      inc += 10;
    }
    if (text.includes("dog 96\nline")) {
      inc += 100;
    }
    if (text.includes("zebra")) {
      inc += 1000;
    }

    // (3) split by newline and by space.
    var lines = text.split("\n");
    var lc = lines.length;
    var words = text.split(" ");
    var wc = words.length;
    lineCount += lc;
    wordCount += wc;
    edgeLen += lines[0].length + lines[lc - 2].length +
      words[0].length + words[wc - 1].length;

    // (4) global string-pattern replace.
    var replaced = text.replace(/dog/g, "cat");
    replacedLen += replaced.length;
    pos = 0;
    while ((pos = replaced.indexOf("cat", pos)) !== -1) {
      cats++;
      pos += 3;
    }

    // (5) global match and global replace with a regexp.
    lineMatches += text.match(/line \d+/g).length;
    var digitless = text.replace(/\d+/g, "#");
    sample += digitless.length + digitless.charCodeAt(0) +
      digitless.charCodeAt(digitless.length >> 1) +
      digitless.charCodeAt(digitless.length - 2);

    // (6) many small slices.
    for (var k = 0; k < 20000; k++) {
      var off = (k * 37) % (len - 64);
      var part = text.slice(off, off + 32);
      sliceLen += part.length;
      sliceSum += part.charCodeAt(0);
    }
  }

  var result = len + ":" + foxes + ":" + lazies + ":" + inc + ":" +
    lineCount + ":" + wordCount + ":" + edgeLen + ":" + replacedLen + ":" +
    cats + ":" + lineMatches + ":" + sample + ":" + sliceLen + ":" + sliceSum;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
