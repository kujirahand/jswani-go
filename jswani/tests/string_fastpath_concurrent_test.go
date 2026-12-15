package tests

import (
	"sync"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringFastPathConcurrentRuntimes runs one compiled program with
// a fused string method call site (stackStrCall, Issue #150) in
// several Runtimes at once. Half of the Runtimes replace
// String.prototype.charCodeAt with charAt before running, so the
// shared call site keeps resolving different callee objects with
// different fast-path kinds. Each Runtime must observe its own
// method: a memoised (callee, kind) pair that crosses Runtimes would
// either race or dispatch the wrong method. Run with -race this pins
// the atomic publication of the call site memo.
func TestStringFastPathConcurrentRuntimes(t *testing.T) {
	prg, err := jswani.Compile("strcall-shared", `
function f() {
	var s = "hello", out = "", i;
	for (i = 0; i < 5; i++) { out += s.charCodeAt(i); out += ","; }
	return out;
}
f();
`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	const (
		wantPlain    = "104,101,108,108,111,"
		wantReplaced = "h,e,l,l,o,"
	)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		replaced := g%2 == 1
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for n := 0; n < 20; n++ {
				r := jswani.New()
				if replaced {
					if _, err := r.RunString(`String.prototype.charCodeAt = String.prototype.charAt;`); err != nil {
						t.Errorf("replace: %v", err)
						return
					}
				}
				v, err := r.RunProgram(prg)
				if err != nil {
					t.Errorf("run: %v", err)
					return
				}
				want := wantPlain
				if replaced {
					want = wantReplaced
				}
				if got := v.String(); got != want {
					t.Errorf("replaced=%v: got %q, want %q", replaced, got, want)
					return
				}
			}
		}()
	}
	close(start)
	wg.Wait()
}
