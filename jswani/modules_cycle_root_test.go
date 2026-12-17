package jswani

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Regression tests for issue #192: module evaluation follow-ups found
// in the review of PR #189.

type moduleTestResolver struct {
	mu    sync.Mutex
	cache map[string]ModuleRecord
	files map[string]string
}

func newModuleTestResolver(files map[string]string) *moduleTestResolver {
	return &moduleTestResolver{cache: make(map[string]ModuleRecord), files: files}
}

func (mr *moduleTestResolver) resolve(_ interface{}, specifier string) (ModuleRecord, error) {
	mr.mu.Lock()
	defer mr.mu.Unlock()
	if m, ok := mr.cache[specifier]; ok {
		return m, nil
	}
	src, ok := mr.files[specifier]
	if !ok {
		return nil, fmt.Errorf("can't find %q from files", specifier)
	}
	p, err := ParseModule(specifier, src, mr.resolve)
	if err != nil {
		return nil, err
	}
	mr.cache[specifier] = p
	return p, nil
}

func (mr *moduleTestResolver) evaluate(t *testing.T, r *Runtime, name string) *Promise {
	t.Helper()
	m, err := mr.resolve(nil, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Link(); err != nil {
		t.Fatal(err)
	}
	return m.Evaluate(r)
}

func TestModuleEvaluateNonRootCycleMemberWaitsForRoot(t *testing.T) {
	// Evaluating a non-root member of a cycle (which is what a dynamic
	// import of that member ends up doing) must return the cycle root's
	// evaluation promise: it must not settle before the root's
	// top-level await completes.
	res := newModuleTestResolver(map[string]string{
		"a.js":    `import "root.js";`,
		"root.js": "import \"leaf.js\";\nawait globalThis.gate;\nglobalThis.rootDone = true;\n",
		"leaf.js": "import \"root.js\";\nglobalThis.leafRan = true;\n",
	})
	r := New()
	if _, err := r.RunString(`globalThis.gate = new Promise(function(res) { globalThis.openGate = res; });`); err != nil {
		t.Fatal(err)
	}
	p := res.evaluate(t, r, "a.js")
	if p.State() != PromiseStatePending {
		t.Fatalf("expected entry evaluation to be pending on the gate, got %v", p.State())
	}
	leaf, err := res.resolve(nil, "leaf.js")
	if err != nil {
		t.Fatal(err)
	}
	p2 := leaf.Evaluate(r)
	if p2.State() != PromiseStatePending {
		t.Fatalf("evaluating a non-root cycle member settled early: got %v, want pending until the cycle root completes", p2.State())
	}
	if _, err := r.RunString(`globalThis.openGate();`); err != nil {
		t.Fatal(err)
	}
	if p.State() != PromiseStateFulfilled {
		t.Fatalf("expected entry evaluation to be fulfilled after opening the gate, got %v", p.State())
	}
	if p2.State() != PromiseStateFulfilled {
		t.Fatalf("expected cycle member evaluation to be fulfilled after opening the gate, got %v", p2.State())
	}
}

func TestModuleRejectedCycleRootDoesNotHangLaterEvaluation(t *testing.T) {
	// The cycle root's top-level await rejects. A later evaluation of
	// a module that depends on a (fully executed) member of that cycle
	// must not wait forever for the rejected root: rejection clears
	// the root's async evaluation order.
	res := newModuleTestResolver(map[string]string{
		"a.js":      `import "root.js";`,
		"root.js":   "import \"member.js\";\nawait 1;\nthrow new Error(\"boom\");\n",
		"member.js": "import \"root.js\";\nglobalThis.memberRan = true;\n",
		"d.js":      "import \"member.js\";\nglobalThis.dRan = true;\n",
	})
	r := New()
	p := res.evaluate(t, r, "a.js")
	if p.State() != PromiseStateRejected {
		t.Fatalf("expected entry evaluation to be rejected, got %v", p.State())
	}
	p2 := res.evaluate(t, r, "d.js")
	if p2.State() == PromiseStatePending {
		t.Fatal("dependent evaluation hangs on the rejected cycle root")
	}
	// InnerModuleEvaluation replaces the required module with its
	// cycle root and returns the root's [[EvaluationError]].
	if p2.State() != PromiseStateRejected {
		t.Fatalf("expected dependent evaluation to be rejected with the cycle root's error, got %v", p2.State())
	}
	if got := p2.Result().String(); !strings.Contains(got, "boom") {
		t.Fatalf("expected the cycle root's rejection error, got %q", got)
	}
}

func TestModuleEvaluateRejectedModuleDirectlyRejects(t *testing.T) {
	// Calling Evaluate on a module that already failed (which is what
	// a dynamic import of it does) must reject with the stored
	// [[EvaluationError]], for a plain async module and for a non-root
	// cycle member delegating to its rejected root alike.
	res := newModuleTestResolver(map[string]string{
		"a.js":      `import "b.js";`,
		"b.js":      "await 1;\nthrow new Error(\"boom\");\n",
		"c.js":      `import "root.js";`,
		"root.js":   "import \"member.js\";\nawait 1;\nthrow new Error(\"cycle boom\");\n",
		"member.js": "import \"root.js\";\n",
	})
	r := New()
	if p := res.evaluate(t, r, "a.js"); p.State() != PromiseStateRejected {
		t.Fatalf("expected entry evaluation to be rejected, got %v", p.State())
	}
	b, err := res.resolve(nil, "b.js")
	if err != nil {
		t.Fatal(err)
	}
	if p := b.Evaluate(r); p.State() != PromiseStateRejected {
		t.Fatalf("expected direct evaluation of a rejected module to be rejected, got %v", p.State())
	}
	if p := res.evaluate(t, r, "c.js"); p.State() != PromiseStateRejected {
		t.Fatalf("expected cycle entry evaluation to be rejected, got %v", p.State())
	}
	member, err := res.resolve(nil, "member.js")
	if err != nil {
		t.Fatal(err)
	}
	p := member.Evaluate(r)
	if p.State() != PromiseStateRejected {
		t.Fatalf("expected evaluation of a rejected cycle member to be rejected, got %v", p.State())
	}
	if got := p.Result().String(); !strings.Contains(got, "cycle boom") {
		t.Fatalf("expected the cycle root's rejection error, got %q", got)
	}
}

func TestModuleRejectedAsyncDependencyDoesNotHangLaterEvaluation(t *testing.T) {
	// A module whose top-level await rejects is fully evaluated (with
	// an evaluation error). A later, separate evaluation of a module
	// that depends on it must settle (rejected with the same error),
	// not wait forever for the already-rejected module.
	res := newModuleTestResolver(map[string]string{
		"a.js": `import "b.js";`,
		"b.js": "await 1;\nthrow new Error(\"boom\");\n",
		"d.js": "import \"b.js\";\nglobalThis.dRan = true;\n",
	})
	r := New()
	p := res.evaluate(t, r, "a.js")
	if p.State() != PromiseStateRejected {
		t.Fatalf("expected entry evaluation to be rejected, got %v", p.State())
	}
	p2 := res.evaluate(t, r, "d.js")
	if p2.State() != PromiseStateRejected {
		t.Fatalf("expected dependent evaluation to be rejected, got %v (pending means it hangs)", p2.State())
	}
	if got := p2.Result().String(); !strings.Contains(got, "boom") {
		t.Fatalf("expected the original rejection error, got %q", got)
	}
}
