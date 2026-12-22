package jswani

import "strings"

// This file implements a small matcher for a restricted class of
// regular expressions (Issue #217). Patterns in that class are matched
// without the regexp2 engine when the target is a flat ASCII string,
// where one byte equals one UTF-16 code unit.
//
// A simple pattern is an optional '^', a sequence of elements and an
// optional '$'. An element is a literal run, a repeated literal byte or
// a character class with a greedy quantifier. Patterns are only
// accepted when greedy matching without backtracking gives exactly the
// match a backtracking engine would report (see checkGreedySafe).

// simpleClass is a byte membership table. Only ASCII entries matter,
// because the matcher only runs on ASCII targets.
type simpleClass struct {
	table [256]bool
}

func (c *simpleClass) addRange(lo, hi byte) {
	for ch := int(lo); ch <= int(hi); ch++ {
		c.table[ch] = true
	}
}

func (c *simpleClass) addDigits() { c.addRange('0', '9') }

func (c *simpleClass) addWord() {
	c.addRange('0', '9')
	c.addRange('A', 'Z')
	c.addRange('a', 'z')
	c.table['_'] = true
}

// addSpace adds the ASCII members of \s; the non-ASCII members cannot
// occur in an ASCII target.
func (c *simpleClass) addSpace() {
	for _, ch := range []byte{' ', '\t', '\n', '\v', '\f', '\r'} {
		c.table[ch] = true
	}
}

func (c *simpleClass) negate() {
	for i := range c.table {
		c.table[i] = !c.table[i]
	}
}

func newDigitClass() *simpleClass {
	c := new(simpleClass)
	c.addDigits()
	return c
}

func newWordClass() *simpleClass {
	c := new(simpleClass)
	c.addWord()
	return c
}

func newSpaceClass() *simpleClass {
	c := new(simpleClass)
	c.addSpace()
	return c
}

// simpleElem is one element of a simplePattern:
//   - litStr != "": a literal run matched as a whole (min == max == 1);
//   - cls != nil: a character class repeated min..max times;
//   - otherwise: the byte lit repeated min..max times.
//
// max == -1 means unbounded.
type simpleElem struct {
	lit      byte
	litStr   string
	cls      *simpleClass
	min, max int
}

func (e *simpleElem) matchesByte(ch byte) bool {
	if e.cls != nil {
		return e.cls.table[ch]
	}
	return ch == e.lit
}

// firstMatches reports whether e can start with ch.
func (e *simpleElem) firstMatches(ch byte) bool {
	if e.litStr != "" {
		return e.litStr[0] == ch
	}
	return e.matchesByte(ch)
}

// overlaps reports whether a byte matched by the repeated element e
// can also start the element next.
func (e *simpleElem) overlaps(next *simpleElem) bool {
	if e.cls == nil {
		return next.firstMatches(e.lit)
	}
	for ch := range 128 {
		if e.cls.table[ch] && next.firstMatches(byte(ch)) {
			return true
		}
	}
	return false
}

type simplePattern struct {
	elems []simpleElem

	anchorStart, anchorEnd bool
}

// simpleQuantifierLimit bounds the counts accepted in {n,m}; larger
// counts are left to regexp2, which clamps them.
const simpleQuantifierLimit = 1 << 16

// parseSimplePattern parses the original source of a RegExp and
// returns nil unless the pattern belongs to the simple class. It must
// only be called for patterns that compiled successfully, without the
// i, u, v flags, and without m when the pattern uses an anchor.
func parseSimplePattern(src string) *simplePattern {
	p := &simplePattern{}
	if strings.HasPrefix(src, "^") {
		p.anchorStart = true
		src = src[1:]
	}
	if strings.HasSuffix(src, "$") {
		// The '$' is an anchor only when it is not escaped.
		bs := 0
		for i := len(src) - 2; i >= 0 && src[i] == '\\'; i-- {
			bs++
		}
		if bs%2 != 0 {
			return nil
		}
		p.anchorEnd = true
		src = src[:len(src)-1]
	}

	var run []byte
	flush := func() {
		if len(run) > 0 {
			p.elems = append(p.elems, simpleElem{litStr: string(run), min: 1, max: 1})
			run = run[:0]
		}
	}
	i := 0
	for i < len(src) {
		var cls *simpleClass
		var lit byte
		ch := src[i]
		switch {
		case ch >= 0x80:
			return nil
		case ch == '[':
			c, n := parseSimpleClass(src[i:])
			if c == nil {
				return nil
			}
			cls = c
			i += n
		case ch == '\\':
			if i+1 >= len(src) {
				return nil
			}
			switch src[i+1] {
			case 'd':
				cls = newDigitClass()
				i += 2
			case 'w':
				cls = newWordClass()
				i += 2
			case 's':
				cls = newSpaceClass()
				i += 2
			default:
				b, n := parseSimpleCharEscape(src[i:])
				if n == 0 {
					return nil
				}
				lit = b
				i += n
			}
		case strings.IndexByte(".*+?()[]{}|\\$^", ch) >= 0:
			return nil
		default:
			lit = ch
			i++
		}

		min, max, n, ok := parseSimpleQuantifier(src[i:])
		if !ok {
			return nil
		}
		i += n
		switch {
		case cls != nil:
			flush()
			p.elems = append(p.elems, simpleElem{cls: cls, min: min, max: max})
		case n == 0:
			run = append(run, lit)
		default:
			flush()
			p.elems = append(p.elems, simpleElem{lit: lit, min: min, max: max})
		}
	}
	flush()
	if !p.checkGreedySafe() {
		return nil
	}
	return p
}

// parseSimpleCharEscape parses a single-character escape at the start
// of s (which begins with a backslash) and returns the byte and the
// number of source bytes consumed, or n == 0 when the escape is not
// supported.
func parseSimpleCharEscape(s string) (b byte, n int) {
	if len(s) < 2 {
		return 0, 0
	}
	switch s[1] {
	case 'n':
		return '\n', 2
	case 't':
		return '\t', 2
	case 'r':
		return '\r', 2
	case 'v':
		return '\v', 2
	case 'f':
		return '\f', 2
	case '0':
		// \0 followed by a digit is a legacy octal escape.
		if len(s) > 2 && s[2] >= '0' && s[2] <= '9' {
			return 0, 0
		}
		return 0, 2
	case '\\', '.', '/':
		return s[1], 2
	case 'x':
		if len(s) < 4 {
			return 0, 0
		}
		hi, ok1 := hexDigitValue(s[2])
		lo, ok2 := hexDigitValue(s[3])
		if !ok1 || !ok2 || hi >= 8 {
			return 0, 0
		}
		return byte(hi<<4 | lo), 4
	}
	return 0, 0
}

func hexDigitValue(ch byte) (int, bool) {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0'), true
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10, true
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10, true
	}
	return 0, false
}

// parseSimpleClass parses a bracket class at the start of s and returns
// it with the number of source bytes consumed, or nil when the class is
// not supported.
func parseSimpleClass(s string) (*simpleClass, int) {
	c := new(simpleClass)
	i := 1
	neg := false
	if i < len(s) && s[i] == '^' {
		neg = true
		i++
	}
	if i < len(s) && s[i] == ']' {
		// [] and [^] are left to regexp2.
		return nil, 0
	}
	for {
		if i >= len(s) {
			return nil, 0
		}
		ch := s[i]
		if ch == ']' {
			i++
			break
		}
		if ch >= 0x80 || ch == '[' {
			return nil, 0
		}
		var lo byte
		if ch == '\\' {
			if i+1 >= len(s) {
				return nil, 0
			}
			isClass := true
			switch s[i+1] {
			case 'd':
				c.addDigits()
			case 'w':
				c.addWord()
			case 's':
				c.addSpace()
			default:
				isClass = false
			}
			if isClass {
				i += 2
				// A class escape next to '-' has legacy semantics; leave it
				// to regexp2.
				if i+1 < len(s) && s[i] == '-' && s[i+1] != ']' {
					return nil, 0
				}
				continue
			}
			b, n := parseSimpleCharEscape(s[i:])
			if n == 0 {
				return nil, 0
			}
			lo = b
			i += n
		} else {
			lo = ch
			i++
		}
		hi := lo
		if i+1 < len(s) && s[i] == '-' && s[i+1] != ']' {
			i++
			ch = s[i]
			switch {
			case ch >= 0x80 || ch == '[':
				return nil, 0
			case ch == '\\':
				b, n := parseSimpleCharEscape(s[i:])
				if n == 0 {
					return nil, 0
				}
				hi = b
				i += n
			default:
				hi = ch
				i++
			}
			if hi < lo {
				return nil, 0
			}
		}
		c.addRange(lo, hi)
	}
	if neg {
		c.negate()
	}
	return c, i
}

// parseSimpleQuantifier parses an optional greedy quantifier at the
// start of s. n is the number of bytes consumed (0 when there is no
// quantifier, with min == max == 1). ok is false for lazy quantifiers
// and for braces that are not a supported quantifier.
func parseSimpleQuantifier(s string) (min, max, n int, ok bool) {
	if s == "" {
		return 1, 1, 0, true
	}
	switch s[0] {
	case '+':
		min, max, n = 1, -1, 1
	case '*':
		min, max, n = 0, -1, 1
	case '?':
		min, max, n = 0, 1, 1
	case '{':
		i := 1
		min, i = parseSimpleCount(s, i)
		if min < 0 {
			return 0, 0, 0, false
		}
		max = min
		if i < len(s) && s[i] == ',' {
			i++
			if i < len(s) && s[i] == '}' {
				max = -1
			} else {
				max, i = parseSimpleCount(s, i)
				if max < 0 || max < min {
					return 0, 0, 0, false
				}
			}
		}
		if i >= len(s) || s[i] != '}' {
			return 0, 0, 0, false
		}
		n = i + 1
	default:
		return 1, 1, 0, true
	}
	if n < len(s) && s[n] == '?' {
		return 0, 0, 0, false
	}
	return min, max, n, true
}

// parseSimpleCount parses a decimal count starting at s[i]. It returns
// -1 when there are no digits or the count exceeds simpleQuantifierLimit.
func parseSimpleCount(s string, i int) (int, int) {
	start := i
	v := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		v = v*10 + int(s[i]-'0')
		if v > simpleQuantifierLimit {
			return -1, i
		}
		i++
	}
	if i == start {
		return -1, i
	}
	return v, i
}

// checkGreedySafe reports whether greedy matching without backtracking
// is exact. For every variable-length element, no byte it matches may
// start any element that can follow it directly, i.e. the next element
// and, while those can match empty, the ones after it. Then stopping a
// repetition early can never let the rest of the pattern match.
func (p *simplePattern) checkGreedySafe() bool {
	for i := range p.elems {
		e := &p.elems[i]
		if e.min == e.max {
			continue
		}
		for j := i + 1; j < len(p.elems); j++ {
			next := &p.elems[j]
			if e.overlaps(next) {
				return false
			}
			if next.min > 0 {
				break
			}
		}
	}
	return true
}

// canMatchEmpty reports whether the pattern can produce an empty match.
func (p *simplePattern) canMatchEmpty() bool {
	for i := range p.elems {
		if p.elems[i].min > 0 {
			return false
		}
	}
	return true
}

// matchAt matches the pattern starting exactly at pos and returns the
// end of the match.
func (p *simplePattern) matchAt(s string, pos int) (end int, ok bool) {
	for i := range p.elems {
		e := &p.elems[i]
		if e.litStr != "" {
			if !strings.HasPrefix(s[pos:], e.litStr) {
				return 0, false
			}
			pos += len(e.litStr)
			continue
		}
		n := 0
		for pos < len(s) && (e.max < 0 || n < e.max) && e.matchesByte(s[pos]) {
			pos++
			n++
		}
		if n < e.min {
			return 0, false
		}
	}
	if p.anchorEnd && pos != len(s) {
		return 0, false
	}
	return pos, true
}

// matchSticky matches the pattern starting exactly at start, honouring
// '^' (which, without the m flag, only matches at position 0).
func (p *simplePattern) matchSticky(s string, start int) (end int, ok bool) {
	if start > len(s) || (p.anchorStart && start != 0) {
		return 0, false
	}
	return p.matchAt(s, start)
}

// forEach streams successive matches to fn, like the find-all loops of
// regexp2Wrapper: each search resumes at the end of the previous match,
// and with sticky every match must start exactly there. It must only
// be used when the pattern cannot match empty, so every match advances.
func (p *simplePattern) forEach(s string, start int, sticky bool, fn func(ms, me int) bool) {
	for {
		var ms, me int
		var ok bool
		if sticky {
			ms = start
			me, ok = p.matchSticky(s, start)
		} else {
			ms, me, ok = p.find(s, start)
		}
		if !ok || !fn(ms, me) {
			return
		}
		start = me
	}
}

// find returns the leftmost match starting at or after start.
func (p *simplePattern) find(s string, start int) (ms, me int, ok bool) {
	if start > len(s) {
		return 0, 0, false
	}
	if p.anchorStart {
		if start != 0 {
			return 0, 0, false
		}
		me, ok = p.matchAt(s, 0)
		return 0, me, ok
	}
	var lead string
	if len(p.elems) > 0 {
		lead = p.elems[0].litStr
	}
	for pos := start; pos <= len(s); pos++ {
		if lead != "" {
			k := strings.Index(s[pos:], lead)
			if k < 0 {
				return 0, 0, false
			}
			pos += k
		}
		if me, ok = p.matchAt(s, pos); ok {
			return pos, me, true
		}
	}
	return 0, 0, false
}
