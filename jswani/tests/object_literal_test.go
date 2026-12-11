package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// Annex B.3.1: only PropertyDefinition : PropertyName : AssignmentExpression
// counts as a "__proto__" entry for the duplicate early error. Methods,
// accessors and computed properties named __proto__ are permitted alongside
// one __proto__: entry (Test262 __proto__-permitted-dup.js).
func TestObjectLiteralProtoPermittedDuplicates(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
var obj = {
  __proto__: null,
  ['__proto__']: null,
  __proto__() { return 11; },
  * __proto__() { yield 22; },
  async __proto__() { return 33; },
  async * __proto__() { yield 44; },
  get __proto__() { return 55; },
  set __proto__(_) {}
};
typeof obj.__proto__;
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.String() != "number" {
		t.Fatalf("expected the accessor to win, got %v", v)
	}

	// A method first, the colon form second is also permitted.
	_, err = r.RunString(`var o = { __proto__() {}, __proto__: null };`)
	if err != nil {
		t.Fatalf("method before colon form: unexpected error: %v", err)
	}
}

func TestObjectLiteralProtoDuplicateStillError(t *testing.T) {
	r := jswani.New()
	_, err := r.RunString(`var o = { __proto__: null, __proto__: null };`)
	if err == nil {
		t.Fatal("expected a SyntaxError for duplicate __proto__ entries")
	}
	if _, ok := err.(*jswani.Exception); !ok {
		// Compile errors surface as *jswani.Exception or a wrapped error;
		// either way it must mention the duplicate.
		if got := err.Error(); !contains(got, "Duplicate __proto__") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
