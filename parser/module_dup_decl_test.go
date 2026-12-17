package parser

import "testing"

func TestModuleDuplicateDeclarations(t *testing.T) {
	bad := []string{
		`function x(){} function x(){}`,
		`let x; function x(){}`,
		`import x from "m"; function x(){}`,
		`var x; function x(){}`,
		`function x(){} var x;`,
		`export function x(){} function x(){}`,
		`const x = 1; class x {}`,
		`let {a, b: [x]} = o; let x;`,
		`import {a as x} from "m"; var x;`,
	}
	ok := []string{
		`var x; var x;`,
		`function x(){} export {x};`,
		`var x; function y(){}`,
		`function x(){} function y(){}`,
		`export var x; var x;`,
	}
	for _, src := range bad {
		if _, err := ParseFile(nil, "", src, 0, IsModule); err == nil {
			t.Errorf("%q: expected a syntax error", src)
		}
	}
	for _, src := range ok {
		if _, err := ParseFile(nil, "", src, 0, IsModule); err != nil {
			t.Errorf("%q: unexpected error: %v", src, err)
		}
	}
	if _, err := ParseFile(nil, "", `function x(){} function x(){}`, 0); err != nil {
		t.Errorf("script mode: unexpected error: %v", err)
	}
}
