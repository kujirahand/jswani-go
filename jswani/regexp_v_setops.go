package jswani

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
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
			writeVClass(&b, set)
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
func (ps *vSetParser) parseClass() (vRangeSet, error) {
	ps.pos++
	negated := false
	if ps.at(ps.pos) == '^' {
		negated = true
		ps.pos++
	}
	var sides []vRangeSet
	var cur vRangeSet
	op := rune(0)
	for {
		c := ps.at(ps.pos)
		switch {
		case c == -1:
			return nil, errVSetSyntax
		case c == ']':
			ps.pos++
			sides = append(sides, cur)
			if ps.ignoreCase {
				// Canonicalize each side before the operators apply.
				for k := range sides {
					sides[k] = sides[k].closeUnderFold()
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
				res = res.complement()
			}
			return res, nil
		case (c == '&' || c == '-') && ps.at(ps.pos+1) == c:
			if op != 0 && op != c {
				return nil, errVSetSyntax
			}
			op = c
			sides = append(sides, cur)
			cur = nil
			ps.pos += 2
		case c == '[':
			s, err := ps.parseClass()
			if err != nil {
				return nil, err
			}
			cur = cur.union(s)
		case c == '\\' && strings.ContainsRune("dDsSwW", ps.at(ps.pos+1)):
			cur = cur.union(vClassEscapeSet(ps.at(ps.pos + 1)))
			ps.pos += 2
		default:
			lo, err := ps.parseChar()
			if err != nil {
				return nil, err
			}
			hi := lo
			if ps.at(ps.pos) == '-' && ps.at(ps.pos+1) != '-' {
				ps.pos++
				if ps.at(ps.pos) == '[' || ps.at(ps.pos) == ']' || ps.at(ps.pos) == -1 {
					return nil, errVSetSyntax
				}
				if ps.at(ps.pos) == '\\' && strings.ContainsRune("dDsSwW", ps.at(ps.pos+1)) {
					return nil, errVSetSyntax
				}
				if hi, err = ps.parseChar(); err != nil {
					return nil, err
				}
				if lo > hi {
					return nil, errVSetSyntax
				}
			}
			cur = cur.union(newVRangeSet(vRange{lo, hi}))
		}
	}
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
