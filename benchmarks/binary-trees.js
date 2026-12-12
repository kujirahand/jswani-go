/*
 * binary-trees
 * Known from: The Computer Language Benchmarks Game (binary-trees).
 *
 * Allocates and walks many short-lived binary trees plus one long-lived tree.
 * Parameters: minDepth = 4, maxDepth = 13.
 * Expected result (node-count checksums, deterministic):
 *   stretch tree of depth 14 check: 32767
 *   8192 trees of depth 4 check: 253952
 *   2048 trees of depth 6 check: 260096
 *   512 trees of depth 8 check: 261632
 *   128 trees of depth 10 check: 262016
 *   32 trees of depth 12 check: 262112
 *   long lived tree of depth 13 check: 16383
 */
(function () {
  function TreeNode(left, right) {
    this.left = left;
    this.right = right;
  }

  function itemCheck(node) {
    if (node.left === null) {
      return 1;
    }
    return 1 + itemCheck(node.left) + itemCheck(node.right);
  }

  function bottomUpTree(depth) {
    if (depth > 0) {
      return new TreeNode(bottomUpTree(depth - 1), bottomUpTree(depth - 1));
    }
    return new TreeNode(null, null);
  }

  function run() {
    var minDepth = 4;
    var maxDepth = 13;
    var stretchDepth = maxDepth + 1;
    var lines = [];

    lines.push(
      "stretch tree of depth " + stretchDepth + " check: " +
        itemCheck(bottomUpTree(stretchDepth))
    );

    var longLivedTree = bottomUpTree(maxDepth);

    for (var depth = minDepth; depth <= maxDepth; depth += 2) {
      var iterations = 1 << (maxDepth - depth + minDepth);
      var check = 0;
      for (var i = 0; i < iterations; i++) {
        check += itemCheck(bottomUpTree(depth));
      }
      lines.push(iterations + " trees of depth " + depth + " check: " + check);
    }

    lines.push(
      "long lived tree of depth " + maxDepth + " check: " +
        itemCheck(longLivedTree)
    );
    return lines.join("\n");
  }

  var result = run();
  globalThis.__result = result;
  if (typeof console !== "undefined") {
    console.log(result);
  }
})();
