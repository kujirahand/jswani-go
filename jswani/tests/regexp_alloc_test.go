package tests

import "testing"

// TestRegexpAllocSemantics pins the observable behaviour of the regexp
// paths whose allocation strategy changed for issue #82: group-name
// information is now cached per compiled pattern and shared between
// matches (instead of being rebuilt for every match), and find-all
// results are preallocated. Named groups must still appear in exec
// results, replace callbacks and matchAll; unnamed patterns must keep
// groups === undefined; repeated and interleaved use of several
// patterns must not leak names between patterns.
func TestRegexpAllocSemantics(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{
			name: "execUnnamedGroupsUndefined",
			body: `var m = /(a)(b)?/.exec("a");
return String(m[1]) + "/" + String(m[2]) + "/" + String(m.groups);`,
			want: "a/undefined/undefined",
		},
		{
			name: "execNamedGroups",
			body: `var m = /(?<year>\d{4})-(?<month>\d{2})/.exec("2026-01");
return m.groups.year + "/" + m.groups.month + "/" + m[0];`,
			want: "2026/01/2026-01",
		},
		{
			name: "execNamedGroupNotParticipating",
			body: `var m = /(?<a>x)|(?<b>y)/.exec("y");
return String(m.groups.a) + "/" + String(m.groups.b);`,
			want: "undefined/y",
		},
		{
			name: "namedGroupsSharedAcrossMatches",
			body: `var re = /(?<n>\d+)/g;
var a = re.exec("a1 b22");
var b = re.exec("a1 b22");
return a.groups.n + "/" + b.groups.n + "/" + String(a.groups === b.groups);`,
			// groups objects are distinct per exec result even though the
			// underlying name list is shared.
			want: "1/22/false",
		},
		{
			name: "interleavedPatternsNoNameLeak",
			body: `var r1 = /(?<x>a)/;
var r2 = /(b)/;
var m1 = r1.exec("a");
var m2 = r2.exec("b");
var m3 = r1.exec("a");
return String(m1.groups.x) + "/" + String(m2.groups) + "/" + String(m3.groups.x);`,
			want: "a/undefined/a",
		},
		{
			name: "matchGlobalNoGroups",
			body: `return "a1 b22 c333".match(/\d+/g).join(",");`,
			want: "1,22,333",
		},
		{
			name: "matchAllNamedAndUnnamed",
			body: `var out = [];
for (var m of "x1 y2".matchAll(/(?<ch>[a-z])(?<n>\d)/g)) { out.push(m.groups.ch + m.groups.n); }
for (var m2 of "x1 y2".matchAll(/([a-z])(\d)/g)) { out.push(String(m2.groups) + ":" + m2[1] + m2[2]); }
return out.join(",");`,
			want: "x1,y2,undefined:x1,undefined:y2",
		},
		{
			name: "replaceFunctionGroupsArg",
			body: `return "2026-01".replace(/(?<y>\d+)-(?<m>\d+)/, function(all, y, m, off, s, groups) {
  return groups.y + "/" + groups.m;
});`,
			want: "2026/01",
		},
		{
			name: "replaceNamedRef",
			body: `return "2026-01".replace(/(?<y>\d+)-(?<m>\d+)/, "$<m>/$<y>");`,
			want: "01/2026",
		},
		{
			name: "replaceUnnamedStillWorksAfterNamed",
			body: `var a = "id=42".replace(/(?<k>\w+)=(?<v>\d+)/, "$<k>:$<v>");
var b = "id=42".replace(/(\w+)=(\d+)/, "$1:$2");
return a + "/" + b;`,
			want: "id:42/id:42",
		},
		{
			name: "splitWithCaptures",
			body: `return "a1b2c".split(/(\d)/).join(",");`,
			want: "a,1,b,2,c",
		},
		{
			name: "splitNoMatch",
			body: `return "abc".split(/z/).join(",") + "/" + "abc".split(/z/).length;`,
			want: "abc/1",
		},
		{
			name: "searchAndTest",
			body: `return String("hello 123".search(/\d+$/)) + "/" + String(/ERROR/.test("an ERROR here")) + "/" + String(/ERROR/.test("ok"));`,
			want: "6/true/false",
		},
		{
			name: "unicodeNamedGroup",
			body: `var m = /(?<word>\p{L}+)/u.exec("héllo");
return m.groups.word;`,
			want: "héllo",
		},
		{
			name: "unicodeFindAll",
			body: `return "héllo wörld".match(/\p{L}+/gu).join(",");`,
			want: "héllo,wörld",
		},
		{
			name: "stickyFindAllViaMatchAll",
			body: `var out = [];
for (var m of "a1a2".matchAll(/a\d/gy)) { out.push(m[0]); }
return out.join(",");`,
			want: "a1,a2",
		},
		{
			name: "emptyMatchGlobal",
			body: `return "abc".match(/x*/g).join("|");`,
			want: "|||",
		},
		{
			name: "literalInLoopFreshGroups",
			body: `var out = [];
for (var i = 0; i < 3; i++) {
  var m = /(?<d>\d)/.exec("v" + i);
  out.push(m.groups.d);
}
return out.join(",");`,
			want: "0,1,2",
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
