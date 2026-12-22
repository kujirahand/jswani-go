package jswani

import "testing"

func TestParseSimplePatternAcceptance(t *testing.T) {
	tests := []struct {
		src    string
		simple bool
	}{
		{"", true},
		{"^", true},
		{"$", true},
		{"^$", true},
		{"ERROR", true},
		{`status=5\d\d`, true},
		{`\d+`, true},
		{`user\d+`, true},
		{`[ =]+`, true},
		{`ms$`, true},
		{`^\d+`, true},
		{`[a-z]+`, true},
		{`\w+@`, true},
		{`x{2,3}`, true},
		{`x{2}`, true},
		{`x{2,}`, true},
		{`[^0-9]+`, true},
		{`\s+`, true},
		{`a\/b`, true},
		{`\x41\t\n\0`, true},
		{`[a-]`, true},
		{`[\d-]`, true},
		{`a+`, true},
		{`a+\d`, true},
		{`\d+[a-z]`, true},
		{`\d+[a-z]x`, true},

		// Greedy-safety rejections.
		{`\d+\d`, false},
		{`a+a`, false},
		{`a*ab`, false},
		{`[a-z]+x`, false},
		{`\w+_`, false},
		{`\d+[a-z]?\d`, false},
		{`\d+[a-z]?x`, false},
		{`\d?\d`, false},

		// Unsupported constructs.
		{`a.c`, false},
		{`(a)`, false},
		{`a|b`, false},
		{`a+?`, false},
		{`a*?`, false},
		{`a??`, false},
		{`a{1,2}?`, false},
		{`a{`, false},
		{`a{,2}`, false},
		{`\bfoo`, false},
		{`\1`, false},
		{`\01`, false},
		{`\x4`, false},
		{`\xff`, false},
		{`\$`, false},
		{`a^b`, false},
		{`a$b`, false},
		{`[]`, false},
		{`[^]`, false},
		{`[[a]`, false},
		{`[\d-z]`, false},
		{`[\b]`, false},
		{`]`, false},
		{"é", false},
		{`(?=a)`, false},
	}
	for _, tc := range tests {
		got := parseSimplePattern(tc.src) != nil
		if got != tc.simple {
			t.Errorf("parseSimplePattern(%q) simple = %v, want %v", tc.src, got, tc.simple)
		}
	}
}

func TestSimplePatternFind(t *testing.T) {
	tests := []struct {
		src    string
		target string
		start  int
		ms, me int
		ok     bool
	}{
		{"ERROR", "INFO ok; ERROR disk", 0, 9, 14, true},
		{"ERROR", "INFO ok", 0, 0, 0, false},
		{`status=5\d\d`, "a status=404 status=503 b", 0, 13, 23, true},
		{`\d+`, "abc 12345 x", 0, 4, 9, true},
		{`\d+`, "abc 12345 x", 6, 6, 9, true},
		{`user\d+`, "id=user42;", 0, 3, 9, true},
		{`user\d+`, "id=user;", 0, 0, 0, false},
		{`[ =]+`, "k = v", 0, 1, 4, true},
		{`ms$`, "took 12ms", 0, 7, 9, true},
		{`ms$`, "took 12ms!", 0, 0, 0, false},
		{`^\d+`, "123abc", 0, 0, 3, true},
		{`^\d+`, "123abc", 1, 0, 0, false},
		{`^\d+`, "x123", 0, 0, 0, false},
		{`[a-z]+`, "123 hello World", 0, 4, 9, true},
		{`\w+@`, "mail: bob_1@example", 0, 6, 12, true},
		{`x{2,3}`, "axxxxb", 0, 1, 4, true},
		{`x{2,3}`, "axb", 0, 0, 0, false},
		{`[^0-9]+`, "12ab34", 0, 2, 4, true},
		{`\s+`, "a \t\n b", 0, 1, 5, true},
		{`a+\d`, "baaa7", 0, 1, 5, true},
		{`\d+[a-z]x`, "34yx", 0, 0, 4, true},
		{`\d+$`, "12a34", 0, 3, 5, true},
		{"", "abc", 1, 1, 1, true},
		{`\d*`, "ab", 0, 0, 0, true},
		{`^$`, "", 0, 0, 0, true},
		{`^$`, "a", 0, 0, 0, false},
		{`ab`, "ab", 3, 0, 0, false},
	}
	for _, tc := range tests {
		p := parseSimplePattern(tc.src)
		if p == nil {
			t.Errorf("parseSimplePattern(%q) = nil", tc.src)
			continue
		}
		ms, me, ok := p.find(tc.target, tc.start)
		if ok != tc.ok || (ok && (ms != tc.ms || me != tc.me)) {
			t.Errorf("/%s/.find(%q, %d) = (%d, %d, %v), want (%d, %d, %v)",
				tc.src, tc.target, tc.start, ms, me, ok, tc.ms, tc.me, tc.ok)
		}
	}
}

func TestSimplePatternMatchSticky(t *testing.T) {
	p := parseSimplePattern(`a\d`)
	if end, ok := p.matchSticky("a1a2", 2); !ok || end != 4 {
		t.Errorf("matchSticky at 2 = (%d, %v), want (4, true)", end, ok)
	}
	if _, ok := p.matchSticky("a1xa2", 2); ok {
		t.Errorf("matchSticky at a gap succeeded")
	}
	p = parseSimplePattern(`^a`)
	if _, ok := p.matchSticky("aa", 1); ok {
		t.Errorf("anchored matchSticky at 1 succeeded")
	}
}

func TestSimplePatternCanMatchEmpty(t *testing.T) {
	tests := []struct {
		src   string
		empty bool
	}{
		{"", true},
		{`\d*`, true},
		{`a?[x-z]*`, true},
		{`\d+`, false},
		{`a?b`, false},
	}
	for _, tc := range tests {
		if got := parseSimplePattern(tc.src).canMatchEmpty(); got != tc.empty {
			t.Errorf("/%s/.canMatchEmpty() = %v, want %v", tc.src, got, tc.empty)
		}
	}
}

func TestCompileRegexpSimpleEligibility(t *testing.T) {
	tests := []struct {
		src, flags string
		simple     bool
	}{
		{`\d+`, "", true},
		{`\d+`, "g", true},
		{`\d+`, "y", true},
		{`\d+`, "m", true},
		{`^\d+`, "m", false},
		{`\d+$`, "m", false},
		{`ERROR`, "i", false},
		{`\d+`, "u", false},
		{`\d+`, "v", false},
		{`a.c`, "", false},
	}
	for _, tc := range tests {
		p, err := compileRegexp(tc.src, tc.flags)
		if err != nil {
			t.Fatalf("compileRegexp(%q, %q): %v", tc.src, tc.flags, err)
		}
		if got := p.simple != nil; got != tc.simple {
			t.Errorf("compileRegexp(%q, %q) simple = %v, want %v", tc.src, tc.flags, got, tc.simple)
		}
		if c := p.clone(); c.simple != p.simple {
			t.Errorf("clone of %q lost the simple pattern", tc.src)
		}
	}
}
