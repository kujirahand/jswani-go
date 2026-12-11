/*
 * string-large
 * Original to this suite (no external origin). Stresses String and RegExp
 * operations on one very large string: indexOf scans, includes, split by "\n"
 * and by " ", global replace, global match and many small slices.
 *
 * Parameters: a text of ~700000 characters (12000 lines of the form
 * "line N: the quick brown fox jumps over the lazy dog K\n"), built with
 * Array.prototype.push and join. Each operation makes only one or two passes
 * over the big text; the slice loop runs 20000 iterations. The result is a
 * ":"-joined string of lengths, counts and sampled charCode checksums.
 * Expected result: 695650:12000:12000:101:12001:132001:118:695650:12000:12000:648251:640000:1723381 (verified against Node.js v24).
 */
(function () {
  var chunks = [];
  for (var i = 0; i < 12000; i++) {
    chunks.push("line " + i + ": the quick brown fox jumps over the lazy dog " +
      (i % 97) + "\n");
  }
  var text = chunks.join("");
  var len = text.length;

  // (1) indexOf scans.
  var foxes = 0;
  var pos = 0;
  while ((pos = text.indexOf("fox", pos)) !== -1) {
    foxes++;
    pos += 3;
  }
  var lazies = 0;
  pos = 0;
  while ((pos = text.indexOf("lazy", pos)) !== -1) {
    lazies++;
    pos += 4;
  }

  // (2) includes.
  var inc = 0;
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
  var lineCount = lines.length;
  var words = text.split(" ");
  var wordCount = words.length;
  var edgeLen = lines[0].length + lines[lineCount - 2].length +
    words[0].length + words[wordCount - 1].length;

  // (4) global string-pattern replace.
  var replaced = text.replace(/dog/g, "cat");
  var cats = 0;
  pos = 0;
  while ((pos = replaced.indexOf("cat", pos)) !== -1) {
    cats++;
    pos += 3;
  }

  // (5) global match and global replace with a regexp.
  var lineMatches = text.match(/line \d+/g).length;
  var digitless = text.replace(/\d+/g, "#");
  var sample = digitless.length + digitless.charCodeAt(0) +
    digitless.charCodeAt(digitless.length >> 1) +
    digitless.charCodeAt(digitless.length - 2);

  // (6) many small slices.
  var sliceLen = 0;
  var sliceSum = 0;
  for (var k = 0; k < 20000; k++) {
    var off = (k * 37) % (len - 64);
    var part = text.slice(off, off + 32);
    sliceLen += part.length;
    sliceSum += part.charCodeAt(0);
  }

  var result = len + ":" + foxes + ":" + lazies + ":" + inc + ":" +
    lineCount + ":" + wordCount + ":" + edgeLen + ":" + replaced.length + ":" +
    cats + ":" + lineMatches + ":" + sample + ":" + sliceLen + ":" + sliceSum;
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
