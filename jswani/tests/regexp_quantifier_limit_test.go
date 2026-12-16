package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

func TestRegexpHugeQuantifiers(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
var res = [];
var re = new RegExp("b{9007199254740991}", "u");
res.push(re.test(""), re.test("a"), re.test("b"));
res.push(new RegExp("a{2,9007199254740991}").test("aa"));
new RegExp("a{9007199254740991,9007199254740991}");
res.push(new RegExp("a{b}").test("a{b}"));
res.push(new RegExp("[{9007199254740991}]").test("{"));
res.join(",");
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := v.String(), "false,false,false,true,true,true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRegexpOutOfOrderHugeQuantifiers(t *testing.T) {
	r := jswani.New()
	// Clamping must not turn an out-of-order range into a valid one.
	for _, src := range []string{
		`/a{2147483648,2147483647}/`,
		`/a{3000000001,3000000000}/u`,
	} {
		_, err := r.RunString(src + `;`)
		if err == nil {
			t.Fatalf("%s: expected SyntaxError, got none", src)
		}
	}
}
