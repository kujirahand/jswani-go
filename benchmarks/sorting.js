/*
 * sorting
 * Original to this suite (no external origin). Stresses array indexing,
 * comparisons and function calls with hand-written quicksort, mergesort,
 * heapsort and insertion sort, plus the built-in Array.prototype.sort with a
 * numeric comparator and with the default string ordering.
 *
 * Parameters: 13 rounds of quicksort on 4000 numbers, merge/heap sort on 2500
 * each, insertion sort on 600, built-in numeric sort on 10000, built-in string
 * sort on 2000 ("key" + value). Data comes from a Park-Miller LCG (seed
 * 123456789, multiplier 48271, modulus 2^31 - 1), which stays exact in double
 * arithmetic. Each result is verified sorted (an Error is thrown otherwise)
 * and checksummed as sum(a[i] * (i % 97 + 1)) mod 1000000007. The result is
 * the cumulative string checksum plus the last round's ":"-joined checksums.
 * Expected result: 66463648:926263192,689328,2146965805:583449429,4132,2147417999:493355253,1239694,2147227342:545967736,8261339,2146498066:482785531,53111,2147472894:5108793,key1000919267,key998981503 (verified across jswani, goja and quickjs).
 */
(function () {
  var seed = 123456789;
  function next() {
    seed = (seed * 48271) % 2147483647;
    return seed;
  }

  var MOD = 1000000007;

  function makeData(n) {
    var a = new Array(n);
    for (var i = 0; i < n; i++) {
      a[i] = next();
    }
    return a;
  }

  function quickSort(a, lo, hi) {
    while (lo < hi) {
      var pivot = a[(lo + hi) >> 1];
      var i = lo;
      var j = hi;
      while (i <= j) {
        while (a[i] < pivot) {
          i++;
        }
        while (a[j] > pivot) {
          j--;
        }
        if (i <= j) {
          var t = a[i];
          a[i] = a[j];
          a[j] = t;
          i++;
          j--;
        }
      }
      // Recurse into the smaller part, loop on the larger one.
      if (j - lo < hi - i) {
        quickSort(a, lo, j);
        lo = i;
      } else {
        quickSort(a, i, hi);
        hi = j;
      }
    }
  }

  function mergeSort(a) {
    var n = a.length;
    var src = a;
    var dst = new Array(n);
    for (var width = 1; width < n; width *= 2) {
      for (var lo = 0; lo < n; lo += 2 * width) {
        var mid = Math.min(lo + width, n);
        var hi = Math.min(lo + 2 * width, n);
        var l = lo;
        var r = mid;
        var k = lo;
        while (l < mid && r < hi) {
          if (src[l] <= src[r]) {
            dst[k++] = src[l++];
          } else {
            dst[k++] = src[r++];
          }
        }
        while (l < mid) {
          dst[k++] = src[l++];
        }
        while (r < hi) {
          dst[k++] = src[r++];
        }
      }
      var tmp = src;
      src = dst;
      dst = tmp;
    }
    return src;
  }

  function siftDown(a, start, end) {
    var root = start;
    while (2 * root + 1 <= end) {
      var child = 2 * root + 1;
      if (child + 1 <= end && a[child] < a[child + 1]) {
        child++;
      }
      if (a[root] < a[child]) {
        var t = a[root];
        a[root] = a[child];
        a[child] = t;
        root = child;
      } else {
        return;
      }
    }
  }

  function heapSort(a) {
    var n = a.length;
    for (var start = (n - 2) >> 1; start >= 0; start--) {
      siftDown(a, start, n - 1);
    }
    for (var end = n - 1; end > 0; end--) {
      var t = a[0];
      a[0] = a[end];
      a[end] = t;
      siftDown(a, 0, end - 1);
    }
  }

  function insertionSort(a) {
    for (var i = 1; i < a.length; i++) {
      var v = a[i];
      var j = i - 1;
      while (j >= 0 && a[j] > v) {
        a[j + 1] = a[j];
        j--;
      }
      a[j + 1] = v;
    }
  }

  function numCompare(x, y) {
    return x - y;
  }

  // Verifies sortedness and returns "checksum,first,last".
  function verify(name, a) {
    var sum = 0;
    for (var i = 0; i < a.length; i++) {
      if (i > 0 && a[i - 1] > a[i]) {
        throw new Error(name + " is not sorted at " + i);
      }
      sum = (sum + a[i] * (i % 97 + 1)) % MOD;
    }
    return sum + "," + a[0] + "," + a[a.length - 1];
  }

  var lastOut = null;
  var totalSum = 0;
  for (var round = 0; round < 13; round++) {
    var out = [];

    var q = makeData(4000);
    quickSort(q, 0, q.length - 1);
    out.push(verify("quickSort", q));

    var m = mergeSort(makeData(2500));
    out.push(verify("mergeSort", m));

    var h = makeData(2500);
    heapSort(h);
    out.push(verify("heapSort", h));

    var ins = makeData(600);
    insertionSort(ins);
    out.push(verify("insertionSort", ins));

    var b = makeData(10000);
    b.sort(numCompare);
    out.push(verify("builtin numeric sort", b));

    var strs = makeData(2000);
    for (var i = 0; i < strs.length; i++) {
      strs[i] = "key" + strs[i];
    }
    strs.sort();
    var ssum = 0;
    for (var j = 0; j < strs.length; j++) {
      if (j > 0 && strs[j - 1] > strs[j]) {
        throw new Error("builtin string sort is not sorted at " + j);
      }
      ssum = (ssum + strs[j].charCodeAt(strs[j].length - 1) * (j % 97 + 1) +
        strs[j].length) % MOD;
    }
    out.push(ssum + "," + strs[0] + "," + strs[strs.length - 1]);
    totalSum = (totalSum + ssum) % MOD;
    lastOut = out;
  }

  var result = totalSum + ":" + lastOut.join(":");
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(globalThis.__result);
  }
})();
