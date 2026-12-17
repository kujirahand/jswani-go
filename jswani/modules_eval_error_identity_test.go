package jswani

import (
	"testing"
)

// TestModuleEvalErrorIdentity is the regression test for issue #193:
// when a module fails, the promise returned by Evaluate must reject
// with the identical value that was thrown — not a reflect wrapper
// created by Runtime.ToValue(*Exception) — so that repeated
// evaluations and importers all observe the same object (===).
func TestModuleEvalErrorIdentity(t *testing.T) {
	t.Parallel()

	// A module that throws, evaluated as the entry point.
	t.Run("root throws", func(t *testing.T) {
		fn := runModules(t, map[string]string{
			`a.js`: `globalThis.__thrown = new Error("boom"); throw globalThis.__thrown;`,
		})
		rt := New()
		promise := fn(rt)
		if promise.state != PromiseStateRejected {
			t.Fatalf("expected rejected promise, got %v", promise.state)
		}
		if !promise.Result().SameAs(rt.GlobalObject().Get("__thrown")) {
			t.Errorf("rejection reason is not the thrown object: %v", promise.Result())
		}
	})

	// A statically imported dependency that throws: the importer's
	// evaluation promise rejects with the dependency's thrown object.
	t.Run("static dependency throws", func(t *testing.T) {
		fn := runModules(t, map[string]string{
			`a.js`:   `import "bad.js";`,
			`bad.js`: `globalThis.__thrown = new Error("boom"); throw globalThis.__thrown;`,
		})
		rt := New()
		promise := fn(rt)
		if promise.state != PromiseStateRejected {
			t.Fatalf("expected rejected promise, got %v", promise.state)
		}
		if !promise.Result().SameAs(rt.GlobalObject().Get("__thrown")) {
			t.Errorf("rejection reason is not the thrown object: %v", promise.Result())
		}
	})

	// An async dependency that throws after a top-level await: the
	// rejection travels through asyncModuleExecutionRejected to the
	// (async) importer's top-level capability.
	t.Run("async dependency throws", func(t *testing.T) {
		fn := runModules(t, map[string]string{
			`a.js`: `
				import "bad.js";
				await 1;
			`,
			`bad.js`: `
				await 1;
				globalThis.__thrown = new Error("boom");
				throw globalThis.__thrown;
			`,
		})
		rt := New()
		promise := fn(rt)
		if promise.state != PromiseStateRejected {
			t.Fatalf("expected rejected promise, got %v", promise.state)
		}
		if !promise.Result().SameAs(rt.GlobalObject().Get("__thrown")) {
			t.Errorf("rejection reason is not the thrown object: %v", promise.Result())
		}
	})

	// Dynamic importers of the same failed module observe the
	// identical reason, and it is the thrown object itself.
	t.Run("dynamic import", func(t *testing.T) {
		fn := runModules(t, map[string]string{
			`a.js`: `
				globalThis.__same = undefined;
				globalThis.__isThrown = undefined;
				async function attempt() {
					try {
						await import("bad.js");
						return null;
					} catch (e) {
						return e;
					}
				}
				(async () => {
					const e1 = await attempt();
					const e2 = await attempt();
					globalThis.__same = e1 === e2;
					globalThis.__isThrown = e1 === globalThis.__thrown;
				})();
			`,
			`bad.js`: `globalThis.__thrown = new Error("boom"); throw globalThis.__thrown;`,
		})
		rt := New()
		fn(rt)
		for i := 0; i < 100 && rt.GlobalObject().Get("__same").StrictEquals(_undefined); i++ {
			if _, err := rt.RunString(""); err != nil {
				t.Fatal(err)
			}
		}
		if !rt.GlobalObject().Get("__same").ToBoolean() {
			t.Error("two dynamic imports of the failed module rejected with different values")
		}
		if !rt.GlobalObject().Get("__isThrown").ToBoolean() {
			t.Error("rejection reason is not the thrown object itself")
		}
	})
}
