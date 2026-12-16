package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestRegexpVFlagMatching checks that the v flag uses unicode-mode
// semantics for the character class escapes, agreeing with the u flag.
func TestRegexpVFlagMatching(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{
			name: "digitsMatch",
			body: `return String(new RegExp("\\d+", "v").test("123"));`,
			want: "true",
		},
		{
			name: "digitsNoMatch",
			body: `return String(new RegExp("\\d+", "v").test("abc"));`,
			want: "false",
		},
		{
			name: "wordNotNonASCII",
			body: `return String(new RegExp("\\w", "v").test("é"));`,
			want: "false",
		},
		{
			name: "digitArabicIndicAgreesWithU",
			body: `var a = new RegExp("\\d", "v").test("٣");
var b = new RegExp("\\d", "u").test("٣");
return a + "/" + b;`,
			want: "false/false",
		},
		{
			name: "wordUnderscoreAgreesWithU",
			body: `var a = new RegExp("\\w", "v").test("_");
var b = new RegExp("\\w", "u").test("_");
return a + "/" + b;`,
			want: "true/true",
		},
		{
			name: "spaceBOMAgreesWithU",
			body: `var a = new RegExp("\\s", "v").test("\uFEFF");
var b = new RegExp("\\s", "u").test("\uFEFF");
return a + "/" + b;`,
			want: "true/true",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := runBody(t, tc.body); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestRegexpVFlagSurface checks the flags, unicodeSets and toString surface.
func TestRegexpVFlagSurface(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{
			name: "flags",
			body: `var re = /a/v; return re.flags;`,
			want: "v",
		},
		{
			name: "unicodeFalse",
			body: `var re = /a/v; return String(re.unicode);`,
			want: "false",
		},
		{
			name: "unicodeSetsTrue",
			body: `var re = /a/v; return String(re.unicodeSets);`,
			want: "true",
		},
		{
			name: "unicodeSetsFalseForPlain",
			body: `return String(/a/u.unicodeSets);`,
			want: "false",
		},
		{
			name: "toString",
			body: `return String(/a/v);`,
			want: "/a/v",
		},
		{
			name: "flagOrder",
			body: `return new RegExp("a", "vgi").flags;`,
			want: "giv",
		},
		{
			name: "constructor",
			body: `return String(new RegExp("a", "v").test("a"));`,
			want: "true",
		},
		{
			name: "literal",
			body: `return String(/a/v.test("a"));`,
			want: "true",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := runBody(t, tc.body); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestRegexpVFlagInvalid checks that invalid v flag combinations throw.
func TestRegexpVFlagInvalid(t *testing.T) {
	for name, src := range map[string]string{
		"uv":        `new RegExp("a", "uv")`,
		"vu":        `new RegExp("a", "vu")`,
		"vv":        `new RegExp("a", "vv")`,
		"literalUV": `var re2 = /a/uv;`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := jswani.New().RunString(src)
			if err == nil {
				t.Fatalf("expected SyntaxError for %s", src)
			}
			if !strings.Contains(err.Error(), "SyntaxError") {
				t.Errorf("error %q does not contain SyntaxError", err)
			}
		})
	}
}

func TestRegexpVFlagAstralDot(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
		var re = new RegExp("^.$", "v");
		var m = new RegExp(".", "v").exec("\u{1F600}");
		re.test("\u{1F600}") + "/" + (m && m[0].length);
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "true/2" {
		t.Fatalf("expected true/2, got %s", got)
	}
}

func TestRegexpVFlagGenericPathsAstral(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
		var re = /(?:)/gv;
		re.exec = function (s) { return RegExp.prototype.exec.call(this, s); };
		var m = "\u{1F600}".match(re);
		var rep = "\u{1F600}".replace(re, "-");
		m.length + "/" + rep;
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "2/-\U0001F600-"; got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestRegexpVFlagValidation(t *testing.T) {
	r := jswani.New()
	for _, pat := range []string{"a{", "(?<a>.)\\k<b>", "\\q", "[a&&b]", "[(]", "[a--b]", "[[a]]"} {
		r.Set("pat", pat)
		_, err := r.RunString(`new RegExp(pat, "v");`)
		if err == nil || !strings.Contains(err.Error(), "SyntaxError") {
			t.Fatalf("pattern %q with v flag: expected SyntaxError, got %v", pat, err)
		}
	}
	for _, pat := range []string{"[a-z]", "[a&b]", "[\\-]", "\\d+"} {
		r.Set("pat", pat)
		if _, err := r.RunString(`new RegExp(pat, "v");`); err != nil {
			t.Fatalf("pattern %q with v flag should be valid: %v", pat, err)
		}
	}
}
