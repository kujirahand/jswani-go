package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumCopyFusion checks the semantics of fused numeric local-variable
// copies (Issue #5 candidate 4). loadNumSlot/storeNumSlot pairs must retain
// assignment-expression values and all slot epoch semantics.
func TestNumCopyFusion(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"chainedCopies", "var a=1,b=2,c=3; a=b; b=c; return String(a) + ',' + String(b)", "2,3"},
		{"selfAssignment", "var x=7; x=x; return String(x)", "7"},
		{"assignmentValue", "var x=1,z=9,y; y=(x=z); return String(x) + ',' + String(y)", "9,9"},
		{"varAssignmentValue", "var x=1,z=9; var w=(x=z); return String(x) + ',' + String(w)", "9,9"},
		{"nonNumericReassignment", "var x=1,y=2; y=x; x='text'; y=x; var a={v:3}; x=a; y=x; var same=y===a; x=undefined; y=x; var u=typeof y; x=null; y=x; var n=y===null; x=true; y=x; return String(same)+','+u+','+String(n)+','+String(y)", "true,undefined,true,true"},
		{"nestedFunction", "function inner() { var a=2,b=3,c; c=a; b=c; return b; } return String(inner())", "2"},
		{"closure", "function outer(v) { var a=v,b=0; function copy() { b=a; return b; } return copy(); } return String(outer(11))", "11"},
		{"unwrittenSource", "var source,dest=3; dest=source; return String(dest)", "undefined"},
		{"mandelbrotLike", `var zr=0, zi=0, cr=-0.5, ci=0.1, n=0;
			while (zr*zr + zi*zi <= 4 && n < 50) {
				var tr = zr*zr - zi*zi + cr;
				var ti = 2*zr*zi + ci;
				zr = tr;
				zi = ti;
				n++;
			}
			return String(n)`, "50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("(function() {" + tt.body + "})()")
			if err != nil {
				t.Fatal(err)
			}
			got, ok := v.Export().(string)
			if !ok {
				t.Fatalf("result export is %T, want string", v.Export())
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
