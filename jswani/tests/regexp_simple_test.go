package tests

import "testing"

// regexpSimpleLogLines declares three deterministic log lines in the
// format of benchmarks/string-regexp.js, plus their "\n"-joined text.
const regexpSimpleLogLines = `var L0 = "2026-01-05 INFO user123 action=login status=200 duration=45ms";
var L1 = "2026-01-06 ERROR user7 action=update status=503 duration=1200ms";
var L2 = "2026-01-07 WARN user42 action=view status=404 duration=8ms";
var lines = [L0, L1, L2];
var text = lines.join("\n");
`

// TestRegexpSimpleBypass pins the observable behaviour of the simple
// RegExp matcher added for issue #217 (regexp_simple.go). It covers
// patterns that take the bypass (literals, \d classes, bracket classes
// and anchors on ASCII targets), patterns that must fall back to the
// generic engine (groups, i/m flags, '.', non-ASCII targets, patterns
// that can match empty), and lastIndex handling for g and y regexps.
// All expected values follow ECMAScript semantics.
func TestRegexpSimpleBypass(t *testing.T) {
	tests := []struct{ name, body, want string }{
		// --- log-line patterns from the benchmark ---
		{
			name: "logTestError",
			body: `var re = /ERROR/;
return lines.map(function (l) { return re.test(l); }).join(",");`,
			want: "false,true,false",
		},
		{
			name: "logTestServerStatus",
			body: `var re = /status=5\d\d/;
return lines.map(function (l) { return re.test(l); }).join(",") + "/" +
  re.test("status=5x0") + "/" + re.test("status=50") + "/" + re.test("xstatus=599y");`,
			want: "false,true,false/false/false/true",
		},
		{
			name: "logExecAnchoredGroups",
			body: `var re = /^(\d{4})-(\d{2})-(\d{2}) (INFO|WARN|ERROR) (user\d+) action=(\w+) status=(\d+) duration=(\d+)ms$/;
var out = [];
for (var i = 0; i < lines.length; i++) {
  var m = re.exec(lines[i]);
  out.push(m.length + ":" + m.index + ":" + m.slice(1).join(","));
}
out.push(String(re.exec("2026-01-05 DEBUG user1 action=x status=1 duration=1ms")));
out.push(String(re.exec(" " + L0)));
return out.join("|");`,
			want: "9:0:2026,01,05,INFO,user123,login,200,45|" +
				"9:0:2026,01,06,ERROR,user7,update,503,1200|" +
				"9:0:2026,01,07,WARN,user42,view,404,8|null|null",
		},
		{
			name: "logMatchDigitsGlobal",
			body: `return lines.map(function (l) { return JSON.stringify(l.match(/\d+/g)); }).join("|");`,
			want: `["2026","01","05","123","200","45"]|` +
				`["2026","01","06","7","503","1200"]|` +
				`["2026","01","07","42","404","8"]`,
		},
		{
			name: "logMatchUsersOnJoinedText",
			body: `var m = text.match(/user\d+/g);
return m.length + ":" + m.join(",");`,
			want: "3:user123,user7,user42",
		},
		{
			name: "logReplaceUserGroup",
			body: `return lines.map(function (l) { return l.replace(/user(\d+)/, "U-$1"); }).join("|");`,
			want: "2026-01-05 INFO U-123 action=login status=200 duration=45ms|" +
				"2026-01-06 ERROR U-7 action=update status=503 duration=1200ms|" +
				"2026-01-07 WARN U-42 action=view status=404 duration=8ms",
		},
		{
			name: "logSplitSpaceOrEquals",
			body: `var out = [];
for (var i = 0; i < lines.length; i++) {
  var f = lines[i].split(/[ =]+/);
  out.push(f.length + ":" + f.join("|"));
}
out.push(JSON.stringify("a = b  =c".split(/[ =]+/)));
return out.join("/");`,
			want: "9:2026-01-05|INFO|user123|action|login|status|200|duration|45ms/" +
				"9:2026-01-06|ERROR|user7|action|update|status|503|duration|1200ms/" +
				"9:2026-01-07|WARN|user42|action|view|status|404|duration|8ms/" +
				`["a","b","c"]`,
		},
		{
			name: "logSplitNewline",
			body: `var parts = text.split(/\n/);
return parts.length + ":" + String(parts[1] === L1) + ":" +
  JSON.stringify("a\n\nb\n".split(/\n/));`,
			want: `3:true:["a","","b",""]`,
		},
		{
			name: "logSearch",
			body: `return lines.map(function (l) {
  return l.search(/status/) + "," + l.search(/ms$/) + "," + l.length;
}).join("|") + "|" + "x ms y".search(/ms$/) + "|" + "nothing".search(/status/);`,
			want: "37,59,61|37,61,63|35,56,58|-1|-1",
		},

		// --- lastIndex behaviour ---
		{
			name: "globalExecLoopIndexes",
			body: `var re = /\d+/g;
var s = "a1bb22ccc333";
var out = [];
var m;
while ((m = re.exec(s)) !== null) {
  out.push(m[0] + "@" + m.index + ":" + re.lastIndex);
}
return out.join(",") + "/" + re.lastIndex;`,
			want: "1@1:2,22@4:6,333@9:12/0",
		},
		{
			name: "globalLiteralExecLoop",
			body: `var re = /ab/g;
var s = "xabab_ab";
var out = [];
var m;
while ((m = re.exec(s)) !== null) {
  out.push(m.index + ":" + re.lastIndex);
}
return out.join(",") + "/" + re.lastIndex;`,
			want: "1:3,3:5,6:8/0",
		},
		{
			name: "stickyExecSequence",
			body: `var re = /ab/y;
var s = "ababxab";
var out = [];
function step() {
  var m = re.exec(s);
  out.push(m === null ? "null:" + re.lastIndex : m[0] + "@" + m.index + ":" + re.lastIndex);
}
step(); step(); step(); step();
re.lastIndex = 5; step(); step();
return out.join(",");`,
			want: "ab@0:2,ab@2:4,null:0,ab@0:2,ab@5:7,null:0",
		},
		{
			name: "stickyClassFailResets",
			body: `var re = /\d+/y;
var s = "12a34";
var out = [];
var m = re.exec(s); out.push(m[0] + ":" + re.lastIndex);
m = re.exec(s); out.push(String(m) + ":" + re.lastIndex);
re.lastIndex = 3;
m = re.exec(s); out.push(m[0] + "@" + m.index + ":" + re.lastIndex);
out.push(re.test(s) + ":" + re.lastIndex);
return out.join(",");`,
			want: "12:2,null:0,34@3:5,false:0",
		},
		{
			name: "stickyAnchoredOnlyAtZero",
			body: `var re = /^ab/y;
re.lastIndex = 2;
var a = re.exec("abab");
var li = re.lastIndex;
var b = re.exec("abab");
return String(a) + ":" + li + "," + b[0] + ":" + re.lastIndex;`,
			want: "null:0,ab:2",
		},
		{
			name: "stickyGlobalMatch",
			body: `return JSON.stringify("1234a56".match(/\d\d/gy)) + "/" +
  JSON.stringify("ab12".match(/\d\d/gy));`,
			want: `["12","34"]/null`,
		},

		// --- patterns that must not bypass but must still work ---
		{
			name: "ignoreCaseFallback",
			body: `var re = /ERROR/i;
return re.test("2026 error x") + "," + "an Error here".match(re)[0] + "," +
  "an Error here".search(re) + "," + re.test("ERR OR");`,
			want: "true,Error,3,false",
		},
		{
			name: "multilineAnchorFallback",
			body: `var re = /^ERROR/m;
var m = re.exec("INFO a\nERROR b");
return re.test("INFO a\nERROR b") + "," + m.index + "," + re.test("INFO ERROR") + "," +
  "1ms\n2ms x".search(/ms$/m) + "," + "1ms\n2ms x".search(/ms$/);`,
			want: "true,7,false,1,-1",
		},
		{
			name: "unicodeTargetFallback",
			body: `var s = "温度23度と5";
var m = /\d+/.exec(s);
var g = /\d+/g;
var out = [];
var x;
while ((x = g.exec(s)) !== null) { out.push(x[0] + "@" + x.index + ":" + g.lastIndex); }
return m[0] + "@" + m.index + "," + JSON.stringify(s.match(/\d+/g)) + "," + s.search(/\d+/) + "," +
  out.join(";") + "," + "ユーザーuser12".match(/user\d+/).index + "," +
  JSON.stringify("é=1 ü=2".split(/[ =]+/));`,
			want: `23@2,["23","5"],2,23@2:4;5@6:7,4,["é","1","ü","2"]`,
		},
		{
			name: "dotPatternFallback",
			body: `return JSON.stringify("abc a\nc axc".match(/a.c/g)) + "," +
  /a.c/.test("a\nc") + "," + "zzabc".search(/a.c/);`,
			want: `["abc","axc"],false,2`,
		},

		// --- patterns that can match empty use the generic find-all path ---
		{
			name: "emptyMatchGlobalMatch",
			body: `return JSON.stringify("a12b".match(/\d*/g)) + "/" +
  JSON.stringify("12".match(/\d*/g)) + "/" + JSON.stringify("".match(/\d*/g));`,
			want: `["","12","",""]/["12",""]/[""]`,
		},
		{
			name: "emptyMatchSplit",
			body: `return JSON.stringify("a12b".split(/\d*/)) + "/" +
  JSON.stringify("abc".split(/x*/)) + "/" + JSON.stringify("a1b22c".split(/\d?/));`,
			want: `["a","b"]/["a","b","c"]/["a","b","","c"]`,
		},
		{
			name: "emptyMatchReplaceAndExec",
			body: `var m = "ab12".match(/\d*/);
return "a1b".replace(/\d*/g, "-") + "," + JSON.stringify(m[0]) + "@" + m.index;`,
			want: `-a--b-,""@0`,
		},

		// --- start offsets honoured by the simple matcher ---
		{
			name: "globalExecAfterManualLastIndex",
			body: `var re = /user\d+/g;
var s = "user1 user22 user333";
var out = [];
function step(li) {
  re.lastIndex = li;
  var m = re.exec(s);
  out.push(m === null ? "null:" + re.lastIndex : m[0] + "@" + m.index + ":" + re.lastIndex);
}
step(1); step(6); step(12); step(18); step(100);
return out.join(",");`,
			want: "user22@6:12,user22@6:12,user333@13:20,null:0,null:0",
		},
		{
			name: "globalTestAfterManualLastIndex",
			body: `var re = /ERROR/g;
re.lastIndex = 12;
var a = re.test(L1);
var liA = re.lastIndex;
re.lastIndex = 11;
var b = re.test(L1);
return a + ":" + liA + "," + b + ":" + re.lastIndex;`,
			want: "false:0,true:16",
		},
		{
			name: "globalAnchoredAfterManualLastIndex",
			body: `var re = /^user\d+/g;
re.lastIndex = 1;
var a = re.exec("user1 user2");
var li = re.lastIndex;
var b = re.exec("user1 user2");
return String(a) + ":" + li + "," + b[0] + ":" + re.lastIndex;`,
			want: "null:0,user1:5",
		},
		{
			name: "globalMatchAndReplaceIgnoreInitialLastIndex",
			body: `var re = /\d+/g;
re.lastIndex = 3;
var m = "12 34".match(re);
var liM = re.lastIndex;
re.lastIndex = 2;
var r = "a1a1".replace(re, "x");
return JSON.stringify(m) + ":" + liM + "," + r + ":" + re.lastIndex;`,
			want: `["12","34"]:0,axax:0`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := runBody(t, regexpSimpleLogLines+tc.body); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
