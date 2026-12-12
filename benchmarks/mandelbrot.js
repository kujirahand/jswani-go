/*
 * mandelbrot
 * Known from: The Computer Language Benchmarks Game (mandelbrot).
 *
 * Renders the Mandelbrot set into packed 1-bit-per-pixel bytes (as the PBM
 * output would contain). Instead of printing the bitmap, the bytes are folded
 * into a checksum.
 * Parameters: size = 400, 50 iterations per pixel.
 * Expected result: mandelbrot(400) checksum = 274590562 (verified across jswani, goja and quickjs).
 */
(function () {
  function mandelbrot(size) {
    var maxIter = 50;
    var limit = 4.0;
    var checksum = 0;

    for (var y = 0; y < size; y++) {
      var ci = (2.0 * y) / size - 1.0;
      var bits = 0;
      var bitNum = 0;

      for (var x = 0; x < size; x++) {
        var cr = (2.0 * x) / size - 1.5;
        var zr = 0.0;
        var zi = 0.0;
        var escaped = false;

        for (var i = 0; i < maxIter; i++) {
          var tr = zr * zr - zi * zi + cr;
          var ti = 2.0 * zr * zi + ci;
          zr = tr;
          zi = ti;
          if (zr * zr + zi * zi > limit) {
            escaped = true;
            break;
          }
        }

        bits = (bits << 1) | (escaped ? 0 : 1);
        bitNum++;

        if (bitNum === 8) {
          checksum = (checksum * 31 + bits) % 1000000007;
          bits = 0;
          bitNum = 0;
        } else if (x === size - 1) {
          bits <<= 8 - (size % 8);
          checksum = (checksum * 31 + bits) % 1000000007;
          bits = 0;
          bitNum = 0;
        }
      }
    }
    return checksum;
  }

  var size = 400;
  var result = "mandelbrot(" + size + ") checksum = " + mandelbrot(size);
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
