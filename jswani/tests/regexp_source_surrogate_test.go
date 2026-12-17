package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

func TestRegExpSourceLoneSurrogateFromEval(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
var c = String.fromCharCode(0xD800);
var s = eval('"\\' + c + '"');
var s2 = eval('"\\\\' + c + '"');
[
	eval('/' + c + '/').source === c,
	eval('/\\' + c + '/').source === ('\\' + c),
	eval('/a\\' + c + '/').source === ('a\\' + c),
	eval('/\\ud800/').source === '\\ud800',
	eval('/' + c + '/').test(c),
	s.length === 1 && s.charCodeAt(0) === 0xD800,
	s2.length === 2 && s2.charCodeAt(0) === 0x5C && s2.charCodeAt(1) === 0xD800,
	new RegExp(c).source === c,
].join();
`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "true,true,true,true,true,true,true,true"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
