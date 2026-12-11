package compare

import (
	"reflect"
	"testing"
)

func TestParseEngines(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{"", []string{"jswani", "goja", "quickjs"}, false},
		{"jswani", []string{"jswani"}, false},
		{"jswani,goja", []string{"jswani", "goja"}, false},
		{" goja , quickjs ", []string{"goja", "quickjs"}, false},
		{"go-quickjs", []string{"quickjs"}, false},
		{"quickjs-jit", []string{"quickjs-jit"}, false},
		{"quickjs,quickjs-jit", []string{"quickjs", "quickjs-jit"}, false},
		{"QuickJS-JIT", []string{"quickjs-jit"}, false},
		{"JSWANI,Goja", []string{"jswani", "goja"}, false},
		{"jswani,jswani,goja", []string{"jswani", "goja"}, false},
		{"node", nil, true},
		{"jswani,node", nil, true},
	}
	for _, c := range cases {
		got, err := parseEngines(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("parseEngines(%q): expected error, got %v", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseEngines(%q): %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseEngines(%q)=%v want %v", c.in, got, c.want)
		}
	}
}

// TestQuickJSJITModesAgree checks that the explicit no-JIT runtime
// and the JIT runtime both run a program and produce the same result.
// (Whether the JIT actually compiles natively depends on the build
// tag; the interpreter fallback must still agree.)
func TestQuickJSJITModesAgree(t *testing.T) {
	run := func(jit bool) string {
		rt := newQuickJS(t, jit)
		defer rt.Close()
		if _, err := rt.RunProgram(compileQuickJS(t, "mandelbrot.js")); err != nil {
			t.Fatalf("run jit=%v: %v", jit, err)
		}
		v, err := rt.Global().Get("__result")
		if err != nil {
			t.Fatalf("get __result jit=%v: %v", jit, err)
		}
		return v.String()
	}
	noJIT, jit := run(false), run(true)
	if noJIT != jit {
		t.Fatalf("no-JIT and JIT results differ: %q vs %q", noJIT, jit)
	}
	if noJIT == "" {
		t.Fatal("empty __result")
	}
}

func TestSelectedEnginesEnv(t *testing.T) {
	t.Setenv("BENCH_ENGINES", "goja")
	// The flag default is empty, so the env var applies.
	if *benchEnginesFlag != "" {
		t.Skip("flag was set on the command line")
	}
	got, err := selectedEngines()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"goja"}) {
		t.Fatalf("selectedEngines()=%v want [goja]", got)
	}
}

func TestSelectedEnginesInvalidEnv(t *testing.T) {
	t.Setenv("BENCH_ENGINES", "bogus")
	if _, err := selectedEngines(); err == nil {
		t.Fatal("expected error for bogus BENCH_ENGINES")
	}
}
