package tests

import "testing"

// TestRegexpFastpathSemantics pins the observable behaviour of the
// regexp paths whose internals change for issue #168: the flat
// match-pair collector behind String.prototype.match (chunk growth),
// the single-match rune conversion behind exec/test/search (buffer
// recycling across calls on one RegExp object), and the no-capture
// split path in RegExp.prototype[Symbol.split]. The expected values
// were verified against the unmodified engine; several split cases
// pin the engine's current empty-match handling, which this change
// must reproduce exactly.
func TestRegexpFastpathSemantics(t *testing.T) {
	tests := []struct{ name, body, want string }{
		// --- global match: pair collector growth and content ---
		{
			name: "matchManyMatchesCrossingChunks",
			body: `var s = "";
for (var i = 0; i < 600; i++) { s += "x" + (i % 10); }
var m = s.match(/\d/g);
var sum = 0;
for (var j = 0; j < m.length; j++) { sum += parseInt(m[j], 10); }
return m.length + "/" + sum + "/" + m[0] + "/" + m[599];`,
			want: "600/2700/0/9",
		},
		{
			name: "matchEmptyMatchesLongString",
			body: `var s = "";
for (var i = 0; i < 300; i++) { s += "a"; }
var m = s.match(/b*/g);
return m.length + "/" + String(m[0] === "") + "/" + String(m[300] === "");`,
			want: "301/true/true",
		},
		{
			name: "matchStickyGlobalStopsAtGap",
			body: `return JSON.stringify("a1b2a3".match(/a\d/gy));`,
			want: `["a1"]`,
		},
		{
			name: "matchStickyGlobalFull",
			body: `return JSON.stringify("a1a2a3".match(/a\d/gy));`,
			want: `["a1","a2","a3"]`,
		},
		{
			name: "matchGlobalNoMatchIsNull",
			body: `return String("abc".match(/z/g));`,
			want: "null",
		},
		{
			name: "matchNonGlobalProps",
			body: `var m = "a1".match(/\d/);
return m[0] + "/" + m.index + "/" + m.input + "/" + String(m.groups);`,
			want: "1/1/a1/undefined",
		},
		{
			name: "matchGlobalLegacyPropsFromLastMatch",
			body: `var m = "x1y22".match(/\d+/g);
return m.join(",") + "/" + RegExp.lastMatch;`,
			want: "1,22/22",
		},
		{
			name: "matchGlobalWithGroupsUsesGeneralPath",
			body: `return JSON.stringify("a1 b22".match(/(\d+)/g));`,
			want: `["1","22"]`,
		},

		// --- single-match conversion: one RegExp, many strings ---
		{
			name: "execInterleavedStrings",
			body: `var re = /(\d+)-(\d+)/;
var a = re.exec("a 12-34 b");
var b = re.exec("xx 5-6");
var c = re.exec("a 12-34 b");
return a[1] + "," + a[2] + "/" + b[1] + "," + b[2] + "/" + c[1] + "," + c[2] + "/" + c.index;`,
			want: "12,34/5,6/12,34/2",
		},
		{
			name: "testFailThenMatchInterleaved",
			body: `var re = /ERROR/;
return [re.test("ok"), re.test("an ERROR here"), re.test("ok"), re.test("ERROR again")].join(",");`,
			want: "false,true,false,true",
		},
		{
			name: "globalLastIndexAcrossStrings",
			body: `var re = /\d+/g;
var m1 = re.exec("a1 b22");
var r1 = m1[0] + "@" + re.lastIndex;
var m2 = re.exec("zz 333");
var r2 = m2[0] + "@" + m2.index + "/" + re.lastIndex;
var m3 = re.exec("q7");
return r1 + "/" + r2 + "/" + String(m3) + "/" + re.lastIndex;`,
			want: "1@2/333@3/6/null/0",
		},
		{
			name: "execUnicodeTargetNoUnicodeFlag",
			body: `var m = /llo (\d+)/.exec("héllo 42");
return m[0] + "/" + m[1] + "/" + m.index;`,
			want: "llo 42/42/2",
		},
		{
			name: "execUnicodeEndAnchor",
			body: `var m = /42$/.exec("héllo 42");
var n = /^héllo 42$/.exec("héllo 42");
return m[0] + "/" + m.index + "/" + n[0];`,
			want: "42/6/héllo 42",
		},
		{
			name: "execSurrogatePairIndex",
			body: `var m = /\d+/.exec("a😀b 123");
return m[0] + "/" + m.index;`,
			want: "123/5",
		},
		{
			name: "execConcatStringTarget",
			body: `var s = "ab" + "cd" + " 99";
var m = /(\d+)/.exec(s);
return m[0] + "/" + m.index;`,
			want: "99/5",
		},
		{
			name: "searchInterleaved",
			body: `var re = /\d+/;
return ["abc 123".search(re), "no digits".search(re), "abc 123".search(re)].join(",");`,
			want: "4,-1,4",
		},
		{
			name: "execLongerAfterShorter",
			body: `var re = /x+$/;
var a = re.exec("abx");
var b = re.exec("a much longer string with xxxxx");
var c = re.exec("abx");
return a[0] + "/" + b[0] + "/" + c[0];`,
			want: "x/xxxxx/x",
		},
		{
			name: "execNoMatchThenMatchSameObject",
			body: `var re = /z(\d)/;
var a = re.exec("nothing here");
var b = re.exec("with z7 inside");
return String(a) + "/" + b[0] + "/" + b[1];`,
			want: "null/z7/7",
		},
		{
			name: "testGlobalAdvancesAndResets",
			body: `var re = /\d/g;
var out = [];
out.push(re.test("a1b2"));
out.push(re.lastIndex);
out.push(re.test("a1b2"));
out.push(re.lastIndex);
out.push(re.test("a1b2"));
out.push(re.lastIndex);
return out.join(",");`,
			want: "true,2,true,4,false,0",
		},

		// --- split: no-capture patterns take the pair path ---
		{
			name: "splitBasicNoGroups",
			body: `return JSON.stringify("a1b22c333d".split(/\d+/));`,
			want: `["a","b","c","d"]`,
		},
		{
			name: "splitAtEdges",
			body: `return JSON.stringify("==a==b==".split(/=+/));`,
			want: `["","a","b",""]`,
		},
		{
			name: "splitEmptyMatchPattern",
			body: `return JSON.stringify("abc".split(/x*/));`,
			want: `["a","b","c"]`,
		},
		{
			name: "splitEmptyMatchPartial",
			body: `return JSON.stringify("ab".split(/b*/));`,
			want: `["a",""]`,
		},
		{
			name: "splitEmptyStringEmptyMatch",
			body: `return JSON.stringify("".split(/x*/));`,
			// Pins the engine's current behaviour for an empty
			// target whose pattern matches the empty string.
			want: `[]`,
		},
		{
			name: "splitEmptyStringNoMatch",
			body: `return JSON.stringify("".split(/,/));`,
			want: `[""]`,
		},
		{
			name: "splitNonCapturingEmptyPattern",
			body: `return JSON.stringify("abc".split(/(?:)/));`,
			want: `["a","b","c"]`,
		},
		{
			name: "splitWithLimit",
			body: `return JSON.stringify("a1b2c3d".split(/\d+/, 2));`,
			want: `["a","b"]`,
		},
		{
			name: "splitWithLimitZero",
			body: `return JSON.stringify("a1b2c3d".split(/\d+/, 0));`,
			want: `[]`,
		},
		{
			name: "splitCapturesWithLimit",
			body: `return JSON.stringify("a1b2c3d".split(/(\d)/, 3));`,
			want: `["a","1","b"]`,
		},
		{
			name: "splitNewlines",
			body: `return JSON.stringify("l1\nl2\nl3".split(/\n/));`,
			want: `["l1","l2","l3"]`,
		},
		{
			name: "splitUnicodeText",
			body: `return JSON.stringify("aäbäc".split(/ä/));`,
			want: `["a","b","c"]`,
		},
		{
			name: "splitCharClassRuns",
			body: `return JSON.stringify("one two  three".split(/\s+/));`,
			want: `["one","two","three"]`,
		},
		{
			name: "splitLegacyPropsStreamingPath",
			body: `"a1b2".split(/\d/);
return RegExp.lastMatch + "/" + RegExp.input + "/" + RegExp.leftContext + "/" + RegExp.rightContext;`,
			want: "2/a1b2/a1b/",
		},
		{
			name: "splitLegacyPropsWithLimit",
			body: `var r = "a1b2c3".split(/\d/, 1);
return JSON.stringify(r) + "/" + RegExp.lastMatch;`,
			// The legacy properties reflect the last match of
			// the whole scan even when the limit truncates the
			// fields, on both the streaming and collected paths.
			want: `["a"]/3`,
		},
		{
			name: "splitLegacyPropsGroupedPath",
			body: `var r = "a1b2c3".split(/(\d)/, 1);
return JSON.stringify(r) + "/" + RegExp.lastMatch + "/" + RegExp.$1;`,
			want: `["a"]/3/3`,
		},
		{
			name: "splitManyFields",
			body: `var s = "";
for (var i = 0; i < 400; i++) { s += "f" + i + ","; }
var parts = s.split(/,/);
return parts.length + "/" + parts[0] + "/" + parts[399] + "/" + parts[400];`,
			want: "401/f0/f399/",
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
