//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringFastPathOpCounts proves the fused string instructions
// actually execute (equivalence tests alone do not show the new paths
// are taken): stackStrCall for string method calls on locals, and
// concatChain3 for `a + b + c` chains with a plain load in the
// middle.
//
// Run with: go test -tags jswani_opcount -run TestStringFastPathOpCounts ./jswani/tests/
func TestStringFastPathOpCounts(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function work(n) {
			var s = 'hello world', words = ['ab', 'cd'], i, sum = 0, out = '';
			for (i = 0; i < n; i++) {
				sum += s.charCodeAt(1);
				sum += s.indexOf('o');
				out = '[' + words[0] + ']';
			}
			return sum + out.length;
		}
		work(100);
	`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	counts := jswani.OpCounts()
	strCalls := counts["jswani.stackStrCall"]
	chains := counts["jswani.concatChain3"]
	t.Logf("stackStrCall=%d concatChain3=%d", strCalls, chains)
	if strCalls == 0 {
		t.Fatal("stackStrCall never executed: string method fusion is not in effect")
	}
	if chains == 0 {
		t.Fatal("concatChain3 never executed: concat chain fusion is not in effect")
	}
}
