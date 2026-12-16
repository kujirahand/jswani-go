package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// checkUnicodeRegexp asserts that `new RegExp(pattern, "u")` either throws a
// SyntaxError (wantErr) or compiles without error.
func checkUnicodeRegexp(t *testing.T, pattern string, wantErr bool) {
	t.Helper()
	r := jswani.New()
	if err := r.Set("pat", pattern); err != nil {
		t.Fatal(err)
	}
	_, err := r.RunString(`new RegExp(pat, "u")`)
	if wantErr {
		if err == nil {
			t.Errorf("pattern %q: expected SyntaxError, got none", pattern)
		} else if !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("pattern %q: expected SyntaxError, got %v", pattern, err)
		}
		return
	}
	if err != nil {
		t.Errorf("pattern %q: unexpected error %v", pattern, err)
	}
}

func TestUnicodeRegexpInvalidPatterns(t *testing.T) {
	for _, p := range []string{
		"(", ")", "[", "]", "{", "}", "a{", "a{1", "a{1,", "a{1,2", "{1",
		`\M`, `\a`, `\=`, `\ `, `\2`, `(?<a>\a)`, `\k<a>`, `\u{110000}`,
		`\u{}`, `\x1`, `\c1`, `[\B]`, `\p`, "a{2,1}",
	} {
		checkUnicodeRegexp(t, p, true)
	}
}

func TestUnicodeRegexpValidPatterns(t *testing.T) {
	for _, p := range []string{
		`\d+\s\w`, `[a-z\-]`, `[\-]`, `\/`, `\.`, `\u{1F600}`, `A`,
		`(?<a>x)\k<a>`, `\p{Letter}`, "a{2,3}?", "(?:ab|cd)*", `[\b]`,
		`\cA`, `\0`, `(a)\1`, "^a$", "(?=a)b", "(?<=a)b", "[[]",
	} {
		checkUnicodeRegexp(t, p, false)
	}
}

func TestRegExpDuplicateUnicodeFlag(t *testing.T) {
	r := jswani.New()
	_, err := r.RunString(`new RegExp("a", "uu");`)
	if err == nil || !strings.Contains(err.Error(), "SyntaxError") {
		t.Fatalf("expected SyntaxError for duplicate u flag, got %v", err)
	}
}

func TestUnicodeRegexpEscapedGroupNames(t *testing.T) {
	r := jswani.New()
	for _, pat := range []string{
		`(?<\u0041>.)\k<A>`,
		`(?<a>x)\k<\u0061>`,
		`(?<\u{61}>x)\k<a>`,
	} {
		r.Set("pat", pat)
		if _, err := r.RunString(`new RegExp(pat, "u");`); err != nil {
			t.Fatalf("pattern %q should be valid: %v", pat, err)
		}
	}
}
