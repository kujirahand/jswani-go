package jswani

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const vMaxCodePoint rune = 0x10FFFF

// vRange is an inclusive code point range.
type vRange struct{ lo, hi rune }

// vRangeSet is a sorted list of disjoint, non-adjacent ranges.
type vRangeSet []vRange

func newVRangeSet(rs ...vRange) vRangeSet {
	s := append(vRangeSet(nil), rs...)
	sort.Slice(s, func(i, j int) bool { return s[i].lo < s[j].lo })
	out := s[:0]
	for _, r := range s {
		if n := len(out); n > 0 && r.lo <= out[n-1].hi+1 {
			if r.hi > out[n-1].hi {
				out[n-1].hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func (s vRangeSet) union(o vRangeSet) vRangeSet {
	all := make([]vRange, 0, len(s)+len(o))
	all = append(all, s...)
	all = append(all, o...)
	return newVRangeSet(all...)
}

func (s vRangeSet) complement() vRangeSet {
	var out vRangeSet
	next := rune(0)
	for _, r := range s {
		if r.lo > next {
			out = append(out, vRange{next, r.lo - 1})
		}
		next = r.hi + 1
	}
	if next <= vMaxCodePoint {
		out = append(out, vRange{next, vMaxCodePoint})
	}
	return out
}

func (s vRangeSet) intersect(o vRangeSet) vRangeSet {
	var out vRangeSet
	for i, j := 0, 0; i < len(s) && j < len(o); {
		lo, hi := max(s[i].lo, o[j].lo), min(s[i].hi, o[j].hi)
		if lo <= hi {
			out = append(out, vRange{lo, hi})
		}
		if s[i].hi < o[j].hi {
			i++
		} else {
			j++
		}
	}
	return out
}

func (s vRangeSet) subtract(o vRangeSet) vRangeSet {
	return s.intersect(o.complement())
}

var (
	vDigitSet = newVRangeSet(vRange{'0', '9'})
	vWordSet  = newVRangeSet(vRange{'0', '9'}, vRange{'A', 'Z'}, vRange{'a', 'z'}, vRange{'_', '_'})
	vSpaceSet = newVRangeSet(
		vRange{0x09, 0x0D}, vRange{0x20, 0x20}, vRange{0xA0, 0xA0}, vRange{0x1680, 0x1680},
		vRange{0x2000, 0x200A}, vRange{0x2028, 0x2029}, vRange{0x202F, 0x202F},
		vRange{0x205F, 0x205F}, vRange{0x3000, 0x3000}, vRange{0xFEFF, 0xFEFF})
)

// vClassNeedsSetOps scans the class starting at p[i] == '[' and reports
// whether it needs the set-operations engine (an unescaped && or --, or a
// negated nested class at any depth), plus the index just past the matching
// ']'.
func vClassNeedsSetOps(p []rune, i int) (needs bool, end int) {
	depth := 0
	for j := i; j < len(p); {
		switch c := p[j]; c {
		case '\\':
			if j+2 < len(p) && p[j+1] == 'q' && p[j+2] == '{' {
				// A string disjunction needs the set engine; skip its body.
				needs = true
				if _, e, err := scanVStringDisjunction(p, j+2); err == nil {
					j = e
					continue
				}
			}
			j = regexpEscapeEnd(p, j)
			continue
		case '[':
			depth++
			if depth >= 2 && j+1 < len(p) && p[j+1] == '^' {
				needs = true
			}
		case ']':
			depth--
			if depth == 0 {
				return needs, j + 1
			}
		case '&', '-':
			if j+1 < len(p) && p[j+1] == c {
				needs = true
				j += 2
				continue
			}
		}
		j++
	}
	return needs, len(p)
}

// expandVSetOps evaluates v-mode classes that use set operations or negated
// nested classes and rewrites them as plain classes. Other classes are
// copied verbatim.
func expandVSetOps(pattern string, ignoreCase bool) (string, error) {
	if !strings.ContainsAny(pattern, "[") {
		return pattern, nil
	}
	p := []rune(pattern)
	var b strings.Builder
	for i := 0; i < len(p); {
		switch p[i] {
		case '\\':
			end := regexpEscapeEnd(p, i)
			b.WriteString(string(p[i:end]))
			i = end
		case '[':
			needs, end := vClassNeedsSetOps(p, i)
			if !needs {
				b.WriteString(string(p[i:end]))
				i = end
				continue
			}
			ps := &vSetParser{p: p, pos: i, ignoreCase: ignoreCase}
			set, err := ps.parseClass()
			if err != nil {
				return "", err
			}
			writeVSet(&b, set)
			i = ps.pos
		default:
			b.WriteRune(p[i])
			i++
		}
	}
	return b.String(), nil
}

type vSetParser struct {
	p          []rune
	pos        int
	ignoreCase bool
}

// closeUnderFold returns the set closed under unicode.SimpleFold orbits: every
// code point of s together with all of its case-folding equivalents.
func (s vRangeSet) closeUnderFold() vRangeSet {
	out := append(vRangeSet(nil), s...)
	for _, r := range s {
		for c := r.lo; c <= r.hi; c++ {
			for f := unicode.SimpleFold(c); f != c; f = unicode.SimpleFold(f) {
				out = append(out, vRange{f, f})
			}
		}
	}
	return newVRangeSet(out...)
}

var errVSetSyntax = fmt.Errorf("invalid character class")

func (ps *vSetParser) at(i int) rune {
	if i < len(ps.p) {
		return ps.p[i]
	}
	return -1
}

// parseClass parses the class at ps.pos (a '[') and returns its set.
func (ps *vSetParser) parseClass() (vSet, error) {
	ps.pos++
	negated := false
	if ps.at(ps.pos) == '^' {
		negated = true
		ps.pos++
	}
	var sides []vSet
	var cur vSet
	op := rune(0)
	for {
		c := ps.at(ps.pos)
		switch {
		case c == -1:
			return vSet{}, errVSetSyntax
		case c == ']':
			ps.pos++
			sides = append(sides, cur)
			if ps.ignoreCase {
				// Canonicalize each side before the operators apply.
				for k := range sides {
					sides[k] = sides[k].canonical()
				}
			}
			res := sides[0]
			for _, s := range sides[1:] {
				if op == '&' {
					res = res.intersect(s)
				} else {
					res = res.subtract(s)
				}
			}
			if negated {
				if len(res.strs) > 0 {
					return vSet{}, fmt.Errorf("negated character class may contain strings")
				}
				res = vSet{chars: res.chars.complement()}
			}
			return res, nil
		case (c == '&' || c == '-') && ps.at(ps.pos+1) == c:
			if op != 0 && op != c {
				return vSet{}, errVSetSyntax
			}
			op = c
			sides = append(sides, cur)
			cur = vSet{}
			ps.pos += 2
		case c == '[':
			s, err := ps.parseClass()
			if err != nil {
				return vSet{}, err
			}
			cur = cur.union(s)
		case c == '\\' && strings.ContainsRune("dDsSwW", ps.at(ps.pos+1)):
			cur = cur.union(vSet{chars: vClassEscapeSet(ps.at(ps.pos + 1))})
			ps.pos += 2
		case c == '\\' && ps.at(ps.pos+1) == 'q' && ps.at(ps.pos+2) == '{':
			alts, end, err := scanVStringDisjunction(ps.p, ps.pos+2)
			if err != nil {
				return vSet{}, err
			}
			ps.pos = end
			var s vSet
			for _, alt := range alts {
				if len(alt) == 1 {
					s.chars = s.chars.union(newVRangeSet(vRange{alt[0], alt[0]}))
				} else {
					s.strs = appendVString(s.strs, encodeVString(alt))
				}
			}
			cur = cur.union(s)
		default:
			lo, err := ps.parseChar()
			if err != nil {
				return vSet{}, err
			}
			hi := lo
			if ps.at(ps.pos) == '-' && ps.at(ps.pos+1) != '-' {
				ps.pos++
				if ps.at(ps.pos) == '[' || ps.at(ps.pos) == ']' || ps.at(ps.pos) == -1 {
					return vSet{}, errVSetSyntax
				}
				if ps.at(ps.pos) == '\\' && strings.ContainsRune("dDsSwWq", ps.at(ps.pos+1)) {
					return vSet{}, errVSetSyntax
				}
				if hi, err = ps.parseChar(); err != nil {
					return vSet{}, err
				}
				if lo > hi {
					return vSet{}, errVSetSyntax
				}
			}
			cur = cur.union(vSet{chars: newVRangeSet(vRange{lo, hi})})
		}
	}
}

// vSet is the value of a class: a set of characters plus a set of strings
// whose length is not one code point (deduplicated, first-seen order).
type vSet struct {
	chars vRangeSet
	strs  []string
}

// appendVString appends s unless it is already present.
func appendVString(strs []string, s string) []string {
	for _, x := range strs {
		if x == s {
			return strs
		}
	}
	return append(strs, s)
}

func (s vSet) union(o vSet) vSet {
	out := vSet{chars: s.chars.union(o.chars), strs: append([]string(nil), s.strs...)}
	for _, x := range o.strs {
		out.strs = appendVString(out.strs, x)
	}
	return out
}

func (s vSet) intersect(o vSet) vSet {
	out := vSet{chars: s.chars.intersect(o.chars)}
	for _, x := range s.strs {
		if slices.Contains(o.strs, x) {
			out.strs = append(out.strs, x)
		}
	}
	return out
}

func (s vSet) subtract(o vSet) vSet {
	out := vSet{chars: s.chars.subtract(o.chars)}
	for _, x := range s.strs {
		if !slices.Contains(o.strs, x) {
			out.strs = append(out.strs, x)
		}
	}
	return out
}

// canonical closes the characters under case folding and replaces every code
// point of each string by the minimum of its SimpleFold orbit.
func (s vSet) canonical() vSet {
	out := vSet{chars: s.chars.closeUnderFold()}
	for _, x := range s.strs {
		rs := decodeVString(x)
		for k, r := range rs {
			m := r
			for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
				m = min(m, f)
			}
			rs[k] = m
		}
		out.strs = appendVString(out.strs, encodeVString(rs))
	}
	return out
}

// encodeVString stores code points as a Go string. Lone surrogates are kept
// as three-byte sequences (WTF-8) instead of being replaced by U+FFFD.
func encodeVString(rs []rune) string {
	var b []byte
	for _, r := range rs {
		if r >= 0xD800 && r <= 0xDFFF {
			b = append(b, byte(0xE0|r>>12), byte(0x80|(r>>6)&0x3F), byte(0x80|r&0x3F))
		} else {
			b = utf8.AppendRune(b, r)
		}
	}
	return string(b)
}

// decodeVString is the inverse of encodeVString.
func decodeVString(s string) []rune {
	var rs []rune
	for i := 0; i < len(s); {
		if s[i] == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 {
			rs = append(rs, rune(s[i]&0x0F)<<12|rune(s[i+1]&0x3F)<<6|rune(s[i+2]&0x3F))
			i += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		rs = append(rs, r)
		i += size
	}
	return rs
}

func vClassEscapeSet(e rune) vRangeSet {
	switch e {
	case 'd':
		return vDigitSet
	case 'D':
		return vDigitSet.complement()
	case 's':
		return vSpaceSet
	case 'S':
		return vSpaceSet.complement()
	case 'w':
		return vWordSet
	}
	return vWordSet.complement()
}

// parseChar parses a single character (plain or escaped) at ps.pos.
func (ps *vSetParser) parseChar() (rune, error) {
	c := ps.at(ps.pos)
	if c == -1 {
		return 0, errVSetSyntax
	}
	if c != '\\' {
		ps.pos++
		return c, nil
	}
	e := ps.at(ps.pos + 1)
	if e == -1 {
		return 0, errVSetSyntax
	}
	end := regexpEscapeEnd(ps.p, ps.pos)
	body := ps.p[ps.pos+2 : end]
	ps.pos = end
	hexVal := func(s []rune) (rune, error) {
		v, err := strconv.ParseUint(string(s), 16, 32)
		if err != nil || v > uint64(vMaxCodePoint) {
			return 0, errVSetSyntax
		}
		return rune(v), nil
	}
	switch e {
	case 'p', 'P', 'q':
		return 0, fmt.Errorf("\\%c is not supported in a v-mode class that needs set evaluation", e)
	case 'b':
		return 8, nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case 'f':
		return '\f', nil
	case 'v':
		return 0x0B, nil
	case '0':
		return 0, nil
	case 'x':
		// regexpEscapeEnd only consumed the 'x'; read two hex digits.
		if ps.pos+2 > len(ps.p) {
			return 0, errVSetSyntax
		}
		v, err := hexVal(ps.p[ps.pos : ps.pos+2])
		ps.pos += 2
		return v, err
	case 'u':
		if len(body) > 0 && body[0] == '{' {
			if len(body) < 3 || body[len(body)-1] != '}' {
				return 0, errVSetSyntax
			}
			return hexVal(body[1 : len(body)-1])
		}
		if ps.pos+4 > len(ps.p) {
			return 0, errVSetSyntax
		}
		v, err := hexVal(ps.p[ps.pos : ps.pos+4])
		ps.pos += 4
		return v, err
	case 'c':
		x := ps.at(ps.pos)
		if x == -1 {
			return 0, errVSetSyntax
		}
		ps.pos++
		return x & 0x1F, nil
	}
	return e, nil
}

func writeVAtom(b *strings.Builder, cp rune) {
	switch {
	case cp == '\\' || cp == ']' || cp == '[' || cp == '^' || cp == '-':
		b.WriteByte('\\')
		b.WriteRune(cp)
	case cp >= 0xD800 && cp <= 0xDFFF:
		// Use the brace form for surrogates: adjacent 😀 escapes
		// would be combined by regexp2 into the single code point U+1F600.
		fmt.Fprintf(b, "\\u{%X}", cp)
	case cp < 0x20 || cp == 0x7F:
		fmt.Fprintf(b, "\\u%04X", cp)
	case cp > 0xFFFF:
		fmt.Fprintf(b, "\\u{%X}", cp)
	default:
		b.WriteRune(cp)
	}
}

func writeVRanges(b *strings.Builder, s vRangeSet) {
	for _, r := range s {
		writeVAtom(b, r.lo)
		if r.hi != r.lo {
			b.WriteByte('-')
			writeVAtom(b, r.hi)
		}
	}
}

// writeVSet emits a class value: a plain class when it has no strings,
// otherwise a non-capturing group. Strings are emitted longest first so that
// the alternation prefers the longest match, as \q{...} requires; the
// character class follows the multi-character strings.
func writeVSet(b *strings.Builder, s vSet) {
	if len(s.strs) == 0 {
		writeVClass(b, s.chars)
		return
	}
	strs := slices.Clone(s.strs)
	lens := make(map[string]int, len(strs))
	for _, x := range strs {
		lens[x] = len(decodeVString(x))
	}
	slices.SortStableFunc(strs, func(a, c string) int { return lens[c] - lens[a] })
	b.WriteString("(?:")
	first := true
	sep := func() {
		if !first {
			b.WriteByte('|')
		}
		first = false
	}
	charsDone := len(s.chars) == 0
	for _, x := range strs {
		if !charsDone && lens[x] < 2 {
			sep()
			writeVClass(b, s.chars)
			charsDone = true
		}
		sep()
		for _, cp := range decodeVString(x) {
			writeVLiteral(b, cp)
		}
	}
	if !charsDone {
		sep()
		writeVClass(b, s.chars)
	}
	b.WriteByte(')')
}

// writeVLiteral emits one code point as a literal outside a class.
func writeVLiteral(b *strings.Builder, cp rune) {
	switch {
	case strings.ContainsRune("\\.+*?()[]{}^$|", cp):
		b.WriteByte('\\')
		b.WriteRune(cp)
	case cp >= 0xD800 && cp <= 0xDFFF:
		fmt.Fprintf(b, "\\u{%X}", cp)
	case cp < 0x20 || cp == 0x7F:
		fmt.Fprintf(b, "\\u%04X", cp)
	default:
		b.WriteRune(cp)
	}
}

// writeVClass emits the set as one plain class, using the negated form when
// the complement is smaller.
func writeVClass(b *strings.Builder, s vRangeSet) {
	if comp := s.complement(); len(comp) < len(s) {
		b.WriteString("[^")
		writeVRanges(b, comp)
	} else {
		b.WriteByte('[')
		writeVRanges(b, s)
	}
	b.WriteByte(']')
}
