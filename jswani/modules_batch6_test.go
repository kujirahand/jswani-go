package jswani

import (
	"reflect"
	"testing"
)

// Regression tests for Test262 batch 6 of issue #181.

func TestModuleNamespaceUnambiguousStarExports(t *testing.T) {
	// Two star-exported modules provide the same name, but both resolve
	// to the namespace object of the same module: not ambiguous.
	fn := runModules(t, map[string]string{
		"a.js": `
export * from "m1.js";
export * from "m2.js";
import { foo } from "a.js";
globalThis.s = typeof foo;
`,
		"m1.js":    `export * as foo from "empty.js";`,
		"m2.js":    "import * as foo from \"empty.js\";\nexport { foo };\n",
		"empty.js": ``,
	})
	r := New()
	fn(r)
	if s := r.Get("s"); s.ToString().String() != "object" {
		t.Fatalf("expected foo to be an object, got %v", s)
	}
}

func TestModulePendingAsyncDepFromCycleOrder(t *testing.T) {
	// A sync module depending on a member of an async cycle must wait
	// for the whole cycle (its cycle root), not just for that member.
	fn := runModules(t, map[string]string{
		"a.js": `
import "setup.js";
import "root.js";
import "importer.js";
globalThis.finalLogs = globalThis.logs;
`,
		"setup.js":    `globalThis.logs = [];`,
		"root.js":     "import \"leaf.js\";\nglobalThis.logs.push(\"cycle root start\");\nawait 1;\nglobalThis.logs.push(\"cycle root end\");\n",
		"leaf.js":     "import \"root.js\";\nglobalThis.logs.push(\"cycle leaf start\");\nawait 1;\nglobalThis.logs.push(\"cycle leaf end\");\n",
		"importer.js": "import \"leaf.js\";\nglobalThis.logs.push(\"importer of cycle leaf\");\n",
	})
	r := New()
	p := fn(r)
	if p.State() != PromiseStateFulfilled {
		t.Fatalf("expected fulfilled promise, got %v", p.State())
	}
	want := []string{"cycle leaf start", "cycle leaf end", "cycle root start", "cycle root end", "importer of cycle leaf"}
	var got []string
	if err := r.ExportTo(r.Get("finalLogs"), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wrong evaluation order: got %v, want %v", got, want)
	}
}

func TestModuleDynamicImportParseErrorRejectsSyntaxError(t *testing.T) {
	// A dynamically imported module that fails to parse (here: a
	// module-level duplicate declaration) must reject with a
	// SyntaxError, not with a raw Go error value.
	fn := runModules(t, map[string]string{
		"a.js": `
import("bad.js").catch(function(e) { globalThis.errName = e.name; });
`,
		"bad.js": `var smoosh; function smoosh() {}`,
	})
	r := New()
	fn(r)
	if s := r.Get("errName"); s.ToString().String() != "SyntaxError" {
		t.Fatalf("expected SyntaxError rejection, got %v", s)
	}
}
