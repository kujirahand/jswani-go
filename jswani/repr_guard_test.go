package jswani

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// This test is the permanent guard set for the value-representation
// migration (issue #37, completed at stage 7). It scans the non-test
// sources of this package and fails when comparison patterns that the
// stage-1 predicates (isUndefinedValue, isNullValue, identical,
// isFloatZeroValue, ...) replaced reappear.
//
// The scan is line-based: parenthesized, comment-separated or multi-line
// comparisons are not detected. The authoritative completeness check for
// stage 2 was a type-aware (go/types) audit run when the stage landed; this
// test is a ratchet against regressions in the common forms.
//
// Final form (stage 7): the guards that remain are the ones whose
// invariants are not enforced by the compiler — the sentinel and marker
// comparison pins below, and the representation-assertion cap
// (maxValueAssertions, tightened to the actual count when the migration
// completed). The stage-2 nil-comparison cap was removed at stage 7: since
// stage 6, Value is an incomparable struct, so a `value == nil` comparison
// no longer compiles at all, and the cap was counting ordinary Go nil
// checks (1,334 of them at removal time) unrelated to Value.

const (
	sentinelNames = `_undefined|_null|_negativeZero|_NaN|valueTrue|valueFalse|_positiveZero|_positiveInf|_negativeInf`
	markerNames   = `variadicMarker|yieldEmpty`
)

var (
	reSentinel = regexp.MustCompile(`(?:[=!]=\s*(?:` + sentinelNames + `)\b)|(?:\b(?:` + sentinelNames + `)\s*[=!]=)`)
	reMarker   = regexp.MustCompile(`(?:[=!]=\s*(?:` + markerNames + `)\b)|(?:\b(?:` + markerNames + `)\s*[=!]=)`)
	reNil      = regexp.MustCompile(`(?:[=!]=\s*nil\b)|(?:\bnil\s*[=!]=)`)
)

// maxMixedSentinelLines caps the lines that compare against a sentinel AND
// against nil in the same expression (e.g. `x != nil && x != _undefined`).
// Stage 2b is complete: no line may mix a sentinel comparison with a nil
// comparison. It must never be raised.
const maxMixedSentinelLines = 0

// sentinelAllowed lists files that may keep plain sentinel comparisons. The
// allowance is an exact-line pin: in runtime.go only the bodies of IsUndefined
// and IsNull themselves qualify, and a hit is allowed only when its trimmed
// line equals one of the lines in sentinelAllowedLines. The per-file count cap
// applies on top.
var sentinelAllowed = map[string]int{"runtime.go": 2}

// sentinelAllowedLines holds the exact trimmed lines allowed per file.
var sentinelAllowedLines = map[string][]string{
	"runtime.go": {"return isUndefinedValue(v)", "return isNullValue(v)"},
}

// sentinelSiteOK reports whether a sentinel hit is one of the pinned sites.
func sentinelSiteOK(file, line string) bool {
	return slices.Contains(sentinelAllowedLines[file], strings.TrimSpace(line))
}

// markerAllowed lists the pointer comparisons against yieldEmpty that are
// deliberately kept: a yieldMarker Value is a null-kind Value carrying the
// *yieldMarker pointer, so identical() (which is kind based for null) would
// treat every null value as yieldEmpty. Both sites therefore extract the
// *yieldMarker with asYieldPtr and compare pointers, not plain Values. The
// allowance is an exact-line pin (see markerSiteOK).
var markerAllowed = map[string]int{"func.go": 1, "vm.go": 1}

// markerAllowedLines holds the exact trimmed lines allowed per file.
var markerAllowedLines = map[string][]string{
	"func.go": {"if asYieldPtr(res) != yieldEmpty {"},
	"vm.go":   {"if y == yieldEmpty {"},
}

// markerSiteOK reports whether a marker hit is one of the pinned sites.
func markerSiteOK(file, line string) bool {
	return slices.Contains(markerAllowedLines[file], strings.TrimSpace(line))
}

type guardHit struct {
	file string
	line int
	text string
}

func (h guardHit) String() string {
	return fmt.Sprintf("%s:%d: %s", h.file, h.line, strings.TrimSpace(h.text))
}

func scanSources(t *testing.T, fn func(file string, lineNo int, line string)) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			fn(f, i+1, line)
		}
	}
}

func TestReprGuardSentinelComparisons(t *testing.T) {
	hits := map[string][]guardHit{}
	mixed := 0
	var mixedHits []guardHit
	scanSources(t, func(file string, n int, line string) {
		if !reSentinel.MatchString(line) {
			return
		}
		h := guardHit{file, n, line}
		if reNil.MatchString(line) {
			mixed++
			mixedHits = append(mixedHits, h)
			return
		}
		if !sentinelSiteOK(file, line) {
			t.Errorf("%s: sentinel comparison outside the pinned sites; use isUndefinedValue / isNullValue / identical / isFloatZeroValue instead", h)
		}
		hits[file] = append(hits[file], h)
	})
	for file, hs := range hits {
		if len(hs) > sentinelAllowed[file] {
			t.Errorf("%s: %d comparison(s) against a sentinel constant (allowed %d); use isUndefinedValue / isNullValue / identical / isFloatZeroValue instead:\n  %s",
				file, len(hs), sentinelAllowed[file], joinHits(hs))
		}
	}
	if mixed > maxMixedSentinelLines {
		t.Errorf("%d lines mix a sentinel comparison with a nil comparison (cap %d); use the stage-1 predicates:\n  %s",
			mixed, maxMixedSentinelLines, joinHits(mixedHits))
	}
}

func TestReprGuardMarkerComparisons(t *testing.T) {
	hits := map[string][]guardHit{}
	scanSources(t, func(file string, n int, line string) {
		if reMarker.MatchString(line) {
			if !markerSiteOK(file, line) {
				t.Errorf("%s:%d: marker comparison outside the pinned sites; use identical() for Value operands: %s", file, n, strings.TrimSpace(line))
			}
			hits[file] = append(hits[file], guardHit{file, n, line})
		}
	})
	for file, hs := range hits {
		if len(hs) > markerAllowed[file] {
			t.Errorf("%s: %d comparison(s) against variadicMarker/yieldEmpty (allowed %d); use identical() for Value operands:\n  %s",
				file, len(hs), markerAllowed[file], joinHits(hs))
		}
	}
}

func joinHits(hs []guardHit) string {
	parts := make([]string, len(hs))
	for i, h := range hs {
		parts[i] = h.String()
	}
	return strings.Join(parts, "\n  ")
}

// Stage 3 of issue #37 replaced type switches and type assertions on Value
// with the stage-1 accessors (asObject, asInt, asFloat, asString, asProp,
// asBigInt, asSymbol, asBool) and kindOf. reValueAssert matches the assertion
// spellings that operate on representation types. This is a line-based
// ratchet like the stage-2 guards above: it counts every spelling in the
// non-test sources (including the accessors' own bodies in value_kind.go and
// the stage-5 files vm.go / vm_numeric.go) and caps the total.
//
// Final form (stage 7): the cap is a permanent guard, set to the actual
// count (79) when the migration completed. Most of the remaining spellings
// are compiler type switches over AST nodes and instruction types, which
// never operated on the Value representation (the pattern over-matches
// `.(type)`); the Value-related remainder is the accessor bodies, the
// Object-impl switches, and the deliberate residuals recorded in
// docs/value-representation.md. The cap must never be raised; a new
// Value-related spelling needs an accessor or a recorded reason instead.
var reValueAssert = regexp.MustCompile(`\.\((?:type|\*?Object|valueInt|valueFloat|\*?valueProperty|\*?valueBigInt|\*?Symbol|valueBool|String|valueUndefined|valueNull|asciiString|unicodeString|\*?concatString|\*?importedString|\*?mappedProperty|\*?yieldMarker|valueUnresolved)\)`)

const maxValueAssertions = 79

func TestReprGuardValueAssertions(t *testing.T) {
	total := 0
	scanSources(t, func(file string, n int, line string) {
		// These exact switches inspect instruction or object-implementation
		// interfaces, never Value. Keep the representation cap unchanged and
		// continue counting every other assertion, including in these files.
		trimmed := strings.TrimSpace(line)
		if file == "compiler_numeric_block.go" && (trimmed == "switch code[start].(type) {" || trimmed == "switch t := code[pc].(type) {" || trimmed == "switch l := t.inner.(type) {") {
			return
		}
		if file == "vm_set_add.go" && trimmed == "switch t := p.self.(type) {" {
			return
		}
		if file == "compiler_strcall.go" && (trimmed == "switch a := ins.(type) {" || trimmed == "switch h := code[i].(type) {" || trimmed == "switch c := code[j].(type) {") {
			return
		}
		total += len(reValueAssert.FindAllString(line, -1))
	})
	if total > maxValueAssertions {
		t.Errorf("%d type switches/assertions on representation types (cap %d); use the stage-1 accessors (asObject / asInt / asFloat / asString / asProp / asBigInt / asSymbol / asBool) and kindOf instead",
			total, maxValueAssertions)
	}
}
