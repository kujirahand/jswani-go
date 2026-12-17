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

// TestRegexpVFlagReservedInClass covers issue #195 stage 1: in
// v-mode character classes, the syntax characters and the reserved
// doubled punctuators must throw a SyntaxError (the Test262
// breaking-change-from-u-to-v family), while escaped or ranged uses
// stay valid.
func TestRegexpVFlagReservedInClass(t *testing.T) {
	invalid := []string{
		`[(]`, `[)]`, `[[]`, `[{]`, `[}]`, `[/]`, `[-]`, `[|]`,
		`[&&]`, `[!!]`, `[##]`, `[$$]`, `[%%]`, `[**]`, `[++]`,
		`[,,]`, `[..]`, `[::]`, `[;;]`, `[<<]`, `[==]`, `[>>]`,
		`[??]`, `[@@]`, "[``]", `[~~]`, `[^^^]`, `[_^^]`,
		`[a-]`, `[-a]`, `[^-a]`, `[a-b-c]`, `[\\d-]`, `[a-\\d]`,
		`[a-!!]`, `[!!-a]`, `[!-!!]`, `[a-\\p{L}]`, `[\\p{L}-a]`, `[^-^]`,
	}
	for _, pat := range invalid {
		_, err := jswani.New().RunString(`new RegExp("` + pat + `", "v")`)
		if err == nil {
			t.Errorf("pattern %s with v flag: expected SyntaxError, got none", pat)
		} else if !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("pattern %s with v flag: error %q does not contain SyntaxError", pat, err)
		}
	}
	valid := []string{
		`[a-z]`, `[\\-]`, `[a\\-z]`, `[!-!]`, `[$\\$$]`,
		`[\\d]`, `[a-z0-9]`, `[^a-z]`,
		// A single '^' is an ordinary class atom in v mode, also as
		// a range endpoint; only the doubled '^^' is reserved.
		`[^^]`, `[^^-a]`, `[a^]`,
		// \b inside a class is the backspace character, a valid
		// range endpoint.
		`[\\b-c]`, `[\\b-\\x10]`,
		`[\\n-a]`, `[\\x41-\\x5a]`, `[&]`, `[&-a]`, `[]`, `[^]`,
		`[\\p{L}a]`, `[\\u{41}-\\u{5a}]`, `[\\cA-\\cZ]`,
	}
	for _, pat := range valid {
		if _, err := jswani.New().RunString(`new RegExp("` + pat + `", "v")`); err != nil {
			t.Errorf("pattern %s with v flag: unexpected error %v", pat, err)
		}
	}
	// The same shapes that v mode reserves are fine with the u flag.
	for _, pat := range []string{`[|]`, `[a-|]`, `[-]`, `[!!]`} {
		if _, err := jswani.New().RunString(`new RegExp("` + pat + `", "u")`); err != nil {
			t.Errorf("pattern %s with u flag: unexpected error %v", pat, err)
		}
	}
	// In v mode an escaped syntax character still matches literally.
	r := jswani.New()
	v, err := r.RunString(`new RegExp("[\\|]", "v").test("|")`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.ToBoolean() {
		t.Error("expected escaped pipe in a v class to match |")
	}
}

// TestRegexpVFlagNestedUnion covers issue #195 stage 2: nested
// character classes in union position are flattened into the
// enclosing class.
func TestRegexpVFlagNestedUnion(t *testing.T) {
	matching := []struct {
		pat, s string
		want   bool
	}{
		{`[[0-9][0-9]]`, "5", true},
		{`[[0-9][0-9]]`, "a", false},
		{`^[[0-9][0-9]]+$`, "123", true},
		{`^[[0-9][0-9]]+$`, "12a", false},
		{`[[0-9]_]`, "_", true},
		{`[[0-9]_]`, "7", true},
		{`[_[0-9]]`, "3", true},
		{`[\\d[0-9]]`, "4", true},
		{`[[0-9]\\d]`, "4", true},
		{`[[a-z][A-Z]]`, "Q", true},
		{`[[a-z][A-Z]]`, "q", true},
		{`[^[0-9]]`, "a", true},
		{`[^[0-9]]`, "5", false},
		{`[[[0-9]]]`, "3", true},
		{`[a[bc]]`, "b", true},
		{`[a[bc]]`, "d", false},
		// An empty nested class must not let a following '^' atom
		// turn the enclosing class into a negation.
		{`[[]^a]`, "^", true},
		{`[[]^a]`, "a", true},
		{`[[]^a]`, "b", false},
		{`[[]^]`, "^", true},
		{`[[]^]`, "x", false},
		{`[[[]^]]`, "^", true},
		{`[[[]^]]`, "x", false},
	}
	for _, tc := range matching {
		v, err := jswani.New().RunString(`new RegExp("` + tc.pat + `", "v").test("` + tc.s + `")`)
		if err != nil {
			t.Errorf("pattern %s: unexpected error %v", tc.pat, err)
			continue
		}
		if v.ToBoolean() != tc.want {
			t.Errorf("pattern %s test(%q): got %v, want %v", tc.pat, tc.s, v.ToBoolean(), tc.want)
		}
	}
	// Shapes that stay unsupported or invalid after stage 2
	// (set operations and negated nested classes arrived in stage 3).
	for _, pat := range []string{`[a-[0-9]]`, `[[0-9]-a]`} {
		_, err := jswani.New().RunString(`new RegExp("` + pat + `", "v")`)
		if err == nil {
			t.Errorf("pattern %s with v flag: expected SyntaxError, got none", pat)
		} else if !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("pattern %s with v flag: error %q does not contain SyntaxError", pat, err)
		}
	}
}

// TestRegexpVFlagSetOps covers issue #195 stage 3: class subtraction
// (--), intersection (&&) and negated nested classes, evaluated as
// code point range sets. Per the spec grammar (and V8), each side of
// an operator must be exactly one class operand; multi-operand
// unions and ranges are only allowed inside nested classes.
func TestRegexpVFlagSetOps(t *testing.T) {
	matching := []struct {
		pat, s string
		want   bool
	}{
		{`[[a-z]--[aeiou]]`, "b", true},
		{`[[a-z]--[aeiou]]`, "e", false},
		{`[[a-z]--[aeiou]]`, "A", false},
		{`[[a-z]&&[aeiou]]`, "e", true},
		{`[[a-z]&&[aeiou]]`, "b", false},
		{`[_&&_]`, "_", true},
		{`[_&&_]`, "a", false},
		{`[\\d&&[0-9]]`, "5", true},
		{`[\\d&&[0-9]]`, "a", false},
		{`[\\w--_]`, "a", true},
		{`[\\w--_]`, "_", false},
		{`[\\w--_]`, "5", true},
		{`[\\s&&\\S]`, " ", false},
		{`[\\s&&\\S]`, "a", false},
		{`[[^a]b]`, "c", true},
		{`[[^a]b]`, "a", false},
		{`[[^a]b]`, "b", true},
		{`[[a-z]&&[^aeiou]]`, "b", true},
		{`[[a-z]&&[^aeiou]]`, "e", false},
		{`[^[a-z]--[aeiou]]`, "e", true},
		{`[^[a-z]--[aeiou]]`, "B", true},
		{`[^[a-z]--[aeiou]]`, "b", false},
		{`[[a-z]--[aeiou]--[x]]`, "b", true},
		{`[[a-z]--[aeiou]--[x]]`, "x", false},
		{`[[a-z]--[aeiou]--[x]]`, "e", false},
		{`[[a-z]&&[a-m]&&[a-f]]`, "c", true},
		{`[[a-z]&&[a-m]&&[a-f]]`, "h", false},
		{`[\\D--0]`, "a", true},
		{`[\\D--0]`, "0", false},
		{`[\\D--0]`, "5", false},
		{`[a&&b]`, "a", false},
		{`[a&&b]`, "b", false},
		{`[[0-9]--5]`, "3", true},
		{`[[0-9]--5]`, "5", false},
		{`[[a-b]--c]`, "a", true},
		{`[[a-b]--c]`, "c", false},
		{`[[0-9]--\\d]`, "5", false},
		{`[[0-9]--\\d]`, "a", false},
		{`[[^0-9]]`, "a", true},
		{`[[^0-9]]`, "5", false},
		{`[[0-9]&&[0-9a-f]]`, "5", true},
		{`[[0-9]&&[0-9a-f]]`, "b", false},
		{`[[^]]`, "\\n", true},
		{`[[^]]`, "a", true},
		{`[^a&&b]`, "x", true},
		{`[[a-z]--[aeiou]][0-9]`, "b5", true},
		{`[[a-z]--[aeiou]][0-9]`, "e5", false},
	}
	for _, tc := range matching {
		v, err := jswani.New().RunString(`new RegExp("` + tc.pat + `", "v").test("` + tc.s + `")`)
		if err != nil {
			t.Errorf("pattern %s: unexpected error %v", tc.pat, err)
			continue
		}
		if v.ToBoolean() != tc.want {
			t.Errorf("pattern %s test(%q): got %v, want %v", tc.pat, tc.s, v.ToBoolean(), tc.want)
		}
	}
	// Invalid operator shapes and shapes that stay unsupported.
	for _, pat := range []string{
		`[ab--c]`, `[a-b--c]`, `[a&&bc]`, `[a&&b--c]`, `[a--b&&c]`,
		`[a&&]`, `[--a]`, `[a--]`, `[&&a]`, `[[a]b--c]`, `[a---b]`,
		`[\\p{L}&&a]`, `[a&&&]`, `[a&&b&&&]`, `[a&&&b]`,
	} {
		_, err := jswani.New().RunString(`new RegExp("` + pat + `", "v")`)
		if err == nil {
			t.Errorf("pattern %s with v flag: expected SyntaxError, got none", pat)
		} else if !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("pattern %s with v flag: error %q does not contain SyntaxError", pat, err)
		}
	}
}

// TestRegexpVFlagSetOpsIgnoreCase checks that with the i flag, each
// operand side is closed under case folding before the set
// operations apply (spec canonicalization).
func TestRegexpVFlagSetOpsIgnoreCase(t *testing.T) {
	matching := []struct {
		pat, s string
		want   bool
	}{
		{`[[a-z]--[aeiou]]`, "E", false},
		{`[[a-z]--[aeiou]]`, "B", true},
		{`[[a-z]--[aeiou]]`, "e", false},
		{`[[a-z]&&[aeiou]]`, "E", true},
		{`[[a-z]&&[aeiou]]`, "A", true},
		{`[[a-z]&&[aeiou]]`, "B", false},
		{`[a&&A]`, "a", true},
		{`[a&&A]`, "A", true},
	}
	for _, tc := range matching {
		v, err := jswani.New().RunString(`new RegExp("` + tc.pat + `", "vi").test("` + tc.s + `")`)
		if err != nil {
			t.Errorf("pattern %s: unexpected error %v", tc.pat, err)
			continue
		}
		if v.ToBoolean() != tc.want {
			t.Errorf("pattern %s with vi flags test(%q): got %v, want %v", tc.pat, tc.s, v.ToBoolean(), tc.want)
		}
	}
	// Without the i flag, [a&&A] is empty.
	v, err := jswani.New().RunString(`new RegExp("[a&&A]", "v").test("a")`)
	if err != nil {
		t.Fatal(err)
	}
	if v.ToBoolean() {
		t.Error(`[a&&A] with v flag: test("a") = true, want false`)
	}
}

// TestRegexpVFlagSetOpsSurrogates checks that two lone surrogates in
// a computed set stay separate code points: the emitted class must
// not let regexp2 merge them into one astral character. (Matching a
// lone-surrogate subject is a separate pre-existing limitation of
// the UTF-16 pipeline and is not asserted here.)
func TestRegexpVFlagSetOpsSurrogates(t *testing.T) {
	r := jswani.New()
	for src, want := range map[string]bool{
		`new RegExp("[[\\u{D83D}\\u{DE00}]--x]", "v").test("\u{1F600}")`: false,
		`new RegExp("[[\\u{D83D}\\u{DE00}]--x]", "v").test("x")`:         false,
		`new RegExp("[[\\u{D83D}\\u{DE00}]--x]", "v").test("y")`:         false,
	} {
		v, err := r.RunString(src)
		if err != nil {
			t.Errorf("%s: unexpected error %v", src, err)
			continue
		}
		if v.ToBoolean() != want {
			t.Errorf("%s: got %v, want %v", src, v.ToBoolean(), want)
		}
	}
	// \k inside a character class is a SyntaxError in unicode modes.
	if _, err := r.RunString(`/(?<a>.)[\k<a>--x]/v;`); err == nil || !strings.Contains(err.Error(), "SyntaxError") {
		t.Errorf(`[\k<a>--x] with v flag: expected SyntaxError, got %v`, err)
	}
}

// TestRegexpVFlagStringLiterals covers issue #195 stage 4: \q{...}
// string disjunctions in v-mode classes. A class value is a set of
// characters plus a set of strings; a class with strings is emitted
// as an alternation group.
func TestRegexpVFlagStringLiterals(t *testing.T) {
	matching := []struct {
		pat, s string
		want   bool
	}{
		{`^[\q{ab}]$`, "ab", true},
		{`^[\q{ab}]$`, "a", false},
		{`^[\q{|a}]$`, "", true},
		{`^[\q{|a}]$`, "a", true},
		{`^[\q{|a}]$`, "b", false},
		{`^[\q{0|2|4|9\uFE0F\u20E3}]+$`, "0", true},
		{`^[\q{0|2|4|9\uFE0F\u20E3}]+$`, "9\uFE0F\u20E3", true},
		{`^[\q{0|2|4|9\uFE0F\u20E3}]+$`, "5", false},
		{`^[\q{a|ab}--\q{ab}]$`, "a", true},
		{`^[\q{a|ab}--\q{ab}]$`, "ab", false},
		{`^[\q{ab}&&b]$`, "b", false},
		{`^[\q{ab}&&b]$`, "ab", false},
		{`^[b\q{xy}]$`, "xy", true},
		{`^[b\q{xy}]$`, "b", true},
		{`^[b\q{xy}]$`, "x", false},
		{`^[[0-9]\q{ab}]$`, "ab", true},
		{`^[[0-9]\q{ab}]$`, "5", true},
		{`^[^\q{a}]$`, "a", false},
		{`^[^\q{a}]$`, "b", true},
		{`^[\q{a&b}]$`, "a&b", true},
		// Strings that cannot survive the class's own set operations
		// do not bar negation: the may-contain-strings analysis folds
		// the sides (&&: all sides, --: the first side only).
		{`^[^\q{ab}&&a]$`, "a", true},
		{`^[^\q{ab}&&a]$`, "b", true},
		{`^[^a--\q{ab}]$`, "a", false},
		{`^[^a--\q{ab}]$`, "b", true},
		{`^[^[a--\q{ab}]]$`, "a", false},
		{`^[^[a--\q{ab}]]$`, "b", true},
		// ClassSetReservedPunctuator escapes are valid in v classes.
		{`^[\&]$`, "&", true},
		{`^[\!]$`, "!", true},
	}
	for _, tc := range matching {
		// The table writes patterns with single backslashes; double
		// them so the JS string literal delivers one backslash each.
		pat := strings.ReplaceAll(tc.pat, `\`, `\\`)
		v, err := jswani.New().RunString(`new RegExp("` + pat + `", "v").test("` + tc.s + `")`)
		if err != nil {
			t.Errorf("pattern %s: unexpected error %v", tc.pat, err)
			continue
		}
		if v.ToBoolean() != tc.want {
			t.Errorf("pattern %s test(%q): got %v, want %v", tc.pat, tc.s, v.ToBoolean(), tc.want)
		}
	}
	// With the i flag the emitted string alternatives fold.
	v, err := jswani.New().RunString(`new RegExp("[\\q{ab}]", "vi").test("AB")`)
	if err != nil {
		t.Fatal(err)
	}
	if !v.ToBoolean() {
		t.Error(`[\q{ab}] with vi flags: test("AB") = false, want true`)
	}
	// Fold orbits whose canonical representative differs from the
	// source string still match both spellings.
	for _, tc := range []struct{ pat, s string }{
		{`[\\q{ſt}]`, "ſt"},
		{`[\\q{ſt}]`, "st"},
		{`[\\q{ςa}]`, "ςa"},
		{`[\\q{ςa}]`, "σa"},
	} {
		v, err := jswani.New().RunString(`new RegExp("` + tc.pat + `", "vi").test("` + tc.s + `")`)
		if err != nil {
			t.Errorf("pattern %s: unexpected error %v", tc.pat, err)
			continue
		}
		if !v.ToBoolean() {
			t.Errorf("pattern %s with vi flags: test(%q) = false, want true", tc.pat, tc.s)
		}
	}
	// Invalid: strings in negated classes, class escapes inside \q,
	// unescaped syntax characters or '-' inside \q, \q as a range end.
	for _, pat := range []string{
		`[^\q{ab}]`, `[^\q{}]`, `[^[\q{ab}]]`, `[\q{\d}]`, `[\q{]}`,
		`[a-\q{b}]`, `[\q{a&&b}]`, `[\q{a--b}]`, `[\q{a-b}]`, `[\q{\p{L}}]`,
		// Strings that survive the inner set operations still bar
		// negation, and \q contents reject reserved double
		// punctuators and non-punctuator escapes.
		`[^[\q{ab}--a]]`, `[^[\q{ab}&&\q{cd}]]`,
		`[\q{a!!b}]`, `[\q{a..b}]`, `[\q{\_}]`, `[\q{\ }]`,
	} {
		jsPat := strings.ReplaceAll(pat, `\`, `\\`)
		_, err := jswani.New().RunString(`new RegExp("` + jsPat + `", "v")`)
		if err == nil {
			t.Errorf("pattern %s with v flag: expected SyntaxError, got none", pat)
		} else if !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("pattern %s with v flag: error %q does not contain SyntaxError", pat, err)
		}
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
	for _, pat := range []string{"a{", "(?<a>.)\\k<b>", "\\q", "[(]"} {
		r.Set("pat", pat)
		_, err := r.RunString(`new RegExp(pat, "v");`)
		if err == nil || !strings.Contains(err.Error(), "SyntaxError") {
			t.Fatalf("pattern %q with v flag: expected SyntaxError, got %v", pat, err)
		}
	}
	for _, pat := range []string{"[a-z]", "[a&b]", "[\\-]", "\\d+", "[[a]]", "[a&&b]", "[a--b]"} {
		r.Set("pat", pat)
		if _, err := r.RunString(`new RegExp(pat, "v");`); err != nil {
			t.Fatalf("pattern %q with v flag should be valid: %v", pat, err)
		}
	}
}
