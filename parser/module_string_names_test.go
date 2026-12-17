package parser

import "testing"

func TestModuleStringNames(t *testing.T) {
	ok := []string{
		`export { a as "ok" };`,
		`export { "☿" as b } from "./x.js";`,
		`import { "☿" as b } from "./x.js";`,
	}
	bad := []string{
		`export { a as "\uD83D" };`,
		`export { "\uD83D" } from "./x.js";`,
		`export { "☿" as "\uD83D" } from "./x.js";`,
		`import { "\uD83D" as b } from "./x.js";`,
		`export { "foo" as "bar" };`,
	}
	for _, src := range ok {
		if _, err := ParseFile(nil, "", src, 0, IsModule); err != nil {
			t.Errorf("%q: unexpected error: %v", src, err)
		}
	}
	for _, src := range bad {
		if _, err := ParseFile(nil, "", src, 0, IsModule); err == nil {
			t.Errorf("%q: expected a syntax error", src)
		}
	}
}
