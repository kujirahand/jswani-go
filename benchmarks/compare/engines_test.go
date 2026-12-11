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
