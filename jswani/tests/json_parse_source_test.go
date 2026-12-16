package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// expectJSONSource runs src in a fresh runtime and compares the string form of its completion value.
func expectJSONSource(t *testing.T, src string, expected string) {
	t.Helper()
	r := jswani.New()
	v, err := r.RunString(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != expected {
		t.Fatalf("got %q, want %q", got, expected)
	}
}

func TestJSONParseReviverContextShape(t *testing.T) {
	expectJSONSource(t, `
		var argc, ctx;
		JSON.parse('1', function (k, v, c) { argc = arguments.length; ctx = c; return v; });
		[argc, typeof ctx, Object.getPrototypeOf(ctx) === Object.prototype].join();
	`, "3,object,true")
}

func TestJSONParseReviverSourcePrimitives(t *testing.T) {
	expectJSONSource(t, `
		var out = [];
		function rev(k, v, c) {
			if (v === null || typeof v !== 'object') {
				out.push(k + '=' + c.source);
			}
			return v;
		}
		JSON.parse('1.50e1', rev);
		JSON.parse('"a\\u0041"', rev);
		JSON.parse('true', rev);
		JSON.parse('null', rev);
		JSON.parse('{"a": -0, "b": [1, "x", false, null]}', rev);
		out.join('|');
	`, `=1.50e1|="a\u0041"|=true|=null|a=-0|0=1|1="x"|2=false|3=null`)
}

func TestJSONParseReviverContextOfContainers(t *testing.T) {
	expectJSONSource(t, `
		var out = [];
		JSON.parse('{"a": [], "b": {}, "c": [1]}', function (k, v, c) {
			if (typeof v === 'object' && v !== null) {
				out.push(k + ':' + Object.getOwnPropertyNames(c).length + ':' + ('source' in c));
			}
			return v;
		});
		out.join('|');
	`, "a:0:false|b:0:false|c:0:false|:0:false")
}

func TestJSONParseReviverForwardModification(t *testing.T) {
	expectJSONSource(t, `
		var out = [];
		JSON.parse('[1, 2]', function (k, v, c) {
			if (k === '0') {
				this[1] = 3;
			}
			out.push(k + ':' + v + ':' + c.source);
			return v;
		});
		out.join('|');
	`, "0:1:1|1:3:undefined|:1,3:undefined")

	expectJSONSource(t, `
		var out = [];
		JSON.parse('{"p": 1, "q": {"r": 2}}', function (k, v, c) {
			if (k === 'p') {
				this.q.added = 'barf';
			}
			out.push(k + ':' + c.source);
			return v;
		});
		out.join('|');
	`, "p:1|r:2|added:undefined|q:undefined|:undefined")
}

func TestJSONParseNonCallableReviver(t *testing.T) {
	// A null reviver is ignored, and a syntax error in the text still wins.
	expectJSONSource(t, `JSON.parse('1', null);`, "1")
	expectJSONSource(t, `JSON.parse('[1]', 42);`, "1")
	r := jswani.New()
	_, err := r.RunString(`JSON.parse('{', null);`)
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := err.Error(); !strings.Contains(got, "SyntaxError") {
		t.Fatalf("expected SyntaxError, got %v", err)
	}
}

func TestJSONParseReviverSourceNegativeZeroSwap(t *testing.T) {
	// Replacing -0 with +0 (and vice versa) must drop the source: SameAs
	// tells them apart.
	expectJSONSource(t, `
		var out = [];
		JSON.parse('[0, -0]', function (k, v, c) {
			if (k === '0') {
				this[1] = 0;
			}
			out.push(k + ':' + c.source);
			return v;
		});
		out.join('|');
	`, "0:0|1:undefined|:undefined")
}

func TestJSONParseReviverRawJSONBigInt(t *testing.T) {
	expectJSONSource(t, `
		var v = JSON.parse('9007199254740993', function (k, v, c) {
			return typeof v === 'number' ? BigInt(c.source) : v;
		});
		typeof v + ':' + v + ':' + JSON.stringify({n: JSON.rawJSON(String(v))});
	`, `bigint:9007199254740993:{"n":9007199254740993}`)
}
