package jswani

import (
	"fmt"
	"strconv"
	"strings"
)

func isRegexpHexDigit(c rune) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func isRegexpASCIILetter(c rune) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isRegexpDecDigit(c rune) bool {
	return c >= '0' && c <= '9'
}

// decodeRegexpGroupName resolves \uXXXX and \u{...} escapes in a group
// name, since names are compared by their decoded value.
func decodeRegexpGroupName(s string) string {
	if !strings.Contains(s, "\\u") {
		return s
	}
	var b strings.Builder
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		if r[i] == '\\' && i+1 < len(r) && r[i+1] == 'u' {
			if i+2 < len(r) && r[i+2] == '{' {
				j := i + 3
				for j < len(r) && r[j] != '}' {
					j++
				}
				if j < len(r) {
					if v, err := strconv.ParseUint(string(r[i+3:j]), 16, 32); err == nil {
						b.WriteRune(rune(v))
						i = j
						continue
					}
				}
			} else {
				ok := true
				for k := 2; k <= 5; k++ {
					if i+k >= len(r) || !isRegexpHexDigit(r[i+k]) {
						ok = false
						break
					}
				}
				if ok {
					v, _ := strconv.ParseUint(string(r[i+2:i+6]), 16, 32)
					b.WriteRune(rune(v))
					i += 5
					continue
				}
			}
		}
		b.WriteRune(r[i])
	}
	return b.String()
}

// regexpGroupInfo scans the pattern and returns the number of capturing groups
// and the set of named group names.
func regexpGroupInfo(p []rune) (int, map[string]bool) {
	count := 0
	names := map[string]bool{}
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c == '\\':
			i++
		case inClass:
			if c == ']' {
				inClass = false
			}
		case c == '[':
			inClass = true
		case c == '(':
			if i+1 < len(p) && p[i+1] == '?' {
				if i+2 < len(p) {
					switch p[i+2] {
					case ':', '=', '!':
						continue
					case '<':
						if i+3 < len(p) && (p[i+3] == '=' || p[i+3] == '!') {
							continue
						}
						count++
						j := i + 3
						for j < len(p) && p[j] != '>' {
							j++
						}
						names[decodeRegexpGroupName(string(p[i+3:j]))] = true
						continue
					}
				}
				continue
			}
			count++
		}
	}
	return count, names
}

// validateUnicodeRegexp checks a pattern against the ECMAScript
// unicode-mode grammar restrictions. It returns a descriptive error
// for invalid patterns, nil for valid ones.
func validateUnicodeRegexp(pattern string) error {
	return validateUnicodeRegexpMode(pattern, false)
}

// validateUnicodeRegexpMode is validateUnicodeRegexp with an extra
// unicodeSets mode: the v-mode class set operations (&&, --, negated nested
// classes) are implemented by the translation layer (expandVSetOps); only
// \q{...} and property escapes inside set operations remain unsupported
// (the engine reports those). The syntax characters that v mode reserves
// inside classes are rejected instead of being silently given the legacy
// meaning.
func validateUnicodeRegexpMode(pattern string, unicodeSets bool) error {
	p := []rune(pattern)
	n := len(p)
	groupCount, names := regexpGroupInfo(p)

	inClass := false
	depth := 0
	quantifiable := false
	afterQuantifier := false

	at := func(i int) rune {
		if i < n {
			return p[i]
		}
		return -1
	}

	// v-mode class tracking: the kind of the previous class element, whether
	// the next element ends a range, the previous unescaped character (for
	// reserved doubled punctuators) and whether the class start was seen.
	const (
		elemNone = iota
		elemSingle
		elemClassEscape
		elemRangeDone
	)
	const noPrevChar rune = -2
	elemKind := elemNone
	rangeEndPending := false
	prevChar := noPrevChar
	classStart := false
	// Set-operation tracking: operands accumulated in the current operator
	// side, whether that side contains a completed range, and the operator
	// of the current level (0 none, 1 intersection, 2 subtraction).
	sideOperands := 0
	sideHasRange := false
	opKind := 0
	// negated: the current level's '^' was consumed. sideStrings: the current
	// operator side may contain strings (a \q alternative whose length is not
	// one code point, or a nested class that may contain strings). sideVals
	// holds the completed sides' values. levelStrings is the folded
	// may-contain-strings value of the class checkLevelEnd last verified.
	negated := false
	sideStrings := false
	var sideVals []bool
	levelStrings := false
	errSetOp := fmt.Errorf("invalid set operation in character class")
	// savedLevels holds the enclosing class levels' state while a nested
	// class (v mode) is being validated.
	type classLevel struct {
		elemKind        int
		rangeEndPending bool
		prevChar        rune
		classStart      bool
		sideOperands    int
		sideHasRange    bool
		opKind          int
		negated         bool
		sideStrings     bool
		sideVals        []bool
	}
	var savedLevels []classLevel
	setElem := func(kind int) {
		if rangeEndPending {
			kind = elemRangeDone
			rangeEndPending = false
		}
		elemKind = kind
	}
	// recordElem records a class element and accounts for it as an operand
	// of the current operator side (a range end completes a range instead).
	recordElem := func(kind int) {
		if rangeEndPending {
			sideHasRange = true
		} else {
			sideOperands++
		}
		setElem(kind)
	}
	// checkLevelEnd verifies the final operator side of a closing class.
	checkLevelEnd := func() error {
		switch opKind {
		case 1:
			levelStrings = sideStrings
			for _, v := range sideVals {
				levelStrings = levelStrings && v
			}
		case 2:
			levelStrings = len(sideVals) > 0 && sideVals[0]
		default:
			levelStrings = sideStrings
		}
		if negated && levelStrings {
			return fmt.Errorf("negated character class may contain strings")
		}
		if opKind != 0 && (sideOperands != 1 || sideHasRange) {
			return errSetOp
		}
		return nil
	}
	// setOperator accepts an operator at the current position.
	setOperator := func(kind int) error {
		if rangeEndPending || sideOperands != 1 || sideHasRange || (opKind != 0 && opKind != kind) {
			return errSetOp
		}
		opKind = kind
		sideVals = append(sideVals, sideStrings)
		sideStrings = false
		sideOperands = 0
		sideHasRange = false
		elemKind = elemNone
		prevChar = noPrevChar
		classStart = false
		return nil
	}

	for i := 0; i < n; i++ {
		c := p[i]
		if c == '\\' {
			i++
			if i >= n {
				return fmt.Errorf("backslash at end of pattern")
			}
			e := p[i]
			switch {
			case isRegexpDecDigit(e):
				if e == '0' {
					if isRegexpDecDigit(at(i + 1)) {
						return fmt.Errorf("invalid decimal escape")
					}
				} else {
					j := i
					for j < n && isRegexpDecDigit(p[j]) {
						j++
					}
					if inClass {
						return fmt.Errorf("invalid class escape")
					}
					v, err := strconv.Atoi(string(p[i:j]))
					if err != nil || v > groupCount {
						return fmt.Errorf("invalid escape")
					}
					i = j - 1
				}
			case isRegexpASCIILetter(e):
				valid := false
				letters := "bBcdDfnrsStuvwWxkpP"
				if inClass && unicodeSets {
					letters += "q"
				}
				for _, l := range letters {
					if e == l && !(inClass && e == 'B') {
						valid = true
						break
					}
				}
				if !valid {
					return fmt.Errorf("invalid escape")
				}
				switch e {
				case 'c':
					if !isRegexpASCIILetter(at(i + 1)) {
						return fmt.Errorf("invalid unicode escape")
					}
					i++
				case 'x':
					if !isRegexpHexDigit(at(i+1)) || !isRegexpHexDigit(at(i+2)) {
						return fmt.Errorf("invalid escape")
					}
					i += 2
				case 'u':
					if at(i+1) == '{' {
						j := i + 2
						for j < n && isRegexpHexDigit(p[j]) {
							j++
						}
						if j == i+2 || at(j) != '}' {
							return fmt.Errorf("invalid Unicode escape")
						}
						v, err := strconv.ParseUint(string(p[i+2:j]), 16, 64)
						if err != nil || v > 0x10FFFF {
							return fmt.Errorf("invalid Unicode escape")
						}
						i = j
					} else {
						for k := 1; k <= 4; k++ {
							if !isRegexpHexDigit(at(i + k)) {
								return fmt.Errorf("invalid Unicode escape")
							}
						}
						i += 4
					}
				case 'k':
					if inClass {
						// \k is only a named reference outside classes.
						return fmt.Errorf("invalid escape")
					}
					if at(i+1) != '<' {
						return fmt.Errorf("invalid named reference")
					}
					j := i + 2
					for j < n && p[j] != '>' {
						j++
					}
					if j >= n || !names[decodeRegexpGroupName(string(p[i+2:j]))] {
						return fmt.Errorf("invalid named capture referenced")
					}
					i = j
				case 'q':
					if at(i+1) != '{' {
						return fmt.Errorf("invalid class string disjunction")
					}
					alts, end, err := scanVStringDisjunction(p, i+1)
					if err != nil {
						return err
					}
					for _, alt := range alts {
						if len(alt) != 1 {
							sideStrings = true
						}
					}
					i = end - 1
				case 'p', 'P':
					if at(i+1) != '{' {
						return fmt.Errorf("invalid property name")
					}
					j := i + 2
					for j < n && p[j] != '}' {
						j++
					}
					if j >= n || j == i+2 {
						return fmt.Errorf("invalid property name")
					}
					i = j
				}
			default:
				ok := false
				for _, s := range "^$\\.*+?()[]{}|/" {
					if e == s {
						ok = true
						break
					}
				}
				if inClass && e == '-' {
					ok = true
				}
				if inClass && unicodeSets && strings.ContainsRune("&!#%,:;<=>@`~", e) {
					ok = true
				}
				if !ok {
					return fmt.Errorf("invalid escape")
				}
			}
			if inClass && unicodeSets {
				if strings.ContainsRune("dDsSwWpPq", e) {
					recordElem(elemClassEscape)
				} else {
					recordElem(elemSingle)
				}
				prevChar = noPrevChar
				classStart = false
			}
			quantifiable = true
			afterQuantifier = false
			continue
		}

		if inClass {
			if c == ']' && unicodeSets && len(savedLevels) > 0 {
				// A nested class closes: it is a non-single element of the
				// enclosing level.
				if err := checkLevelEnd(); err != nil {
					return err
				}
				top := savedLevels[len(savedLevels)-1]
				savedLevels = savedLevels[:len(savedLevels)-1]
				elemKind, rangeEndPending, prevChar, classStart = top.elemKind, top.rangeEndPending, top.prevChar, top.classStart
				sideOperands, sideHasRange, opKind = top.sideOperands, top.sideHasRange, top.opKind
				negated, sideStrings, sideVals = top.negated, top.sideStrings || levelStrings, top.sideVals
				recordElem(elemClassEscape)
				prevChar = noPrevChar
				classStart = false
			} else if c == ']' {
				if unicodeSets {
					if err := checkLevelEnd(); err != nil {
						return err
					}
				}
				inClass = false
				quantifiable = true
				afterQuantifier = false
				elemKind = elemNone
				rangeEndPending = false
				prevChar = noPrevChar
			} else if unicodeSets {
				switch c {
				case '[':
					savedLevels = append(savedLevels, classLevel{elemKind, rangeEndPending, prevChar, classStart, sideOperands, sideHasRange, opKind, negated, sideStrings, sideVals})
					elemKind = elemNone
					rangeEndPending = false
					prevChar = noPrevChar
					classStart = true
					sideOperands = 0
					sideHasRange = false
					opKind = 0
					negated = false
					sideStrings = false
					sideVals = nil
					continue
				case '(', ')', '{', '}', '/', '|':
					return fmt.Errorf("unescaped syntax character in class set")
				case '&':
					if at(i+1) == '&' {
						// ClassIntersection forbids a third '&' right after '&&'.
						if at(i+2) == '&' {
							return errSetOp
						}
						if err := setOperator(1); err != nil {
							return err
						}
						i++
						continue
					}
				case '-':
					if at(i+1) == '-' {
						if err := setOperator(2); err != nil {
							return err
						}
						i++
						continue
					}
					next := at(i + 1)
					if elemKind != elemSingle || next == -1 || next == ']' ||
						next == '[' || (next == '\\' && strings.ContainsRune("dDsSwWpPq", at(i+2))) {
						return fmt.Errorf("invalid character class range")
					}
					rangeEndPending = true
					prevChar = c
					classStart = false
					continue
				case '!', '#', '$', '%', '*', '+', ',', '.', ':', ';', '<', '=', '>', '?', '@', '^', '`', '~':
					if prevChar == c {
						return fmt.Errorf("reserved double punctuator in class set")
					}
				}
				if classStart && c == '^' {
					// The negation caret is not a class atom and must not
					// count as the first half of a doubled punctuator.
					classStart = false
					negated = true
					continue
				}
				prevChar = c
				classStart = false
				recordElem(elemSingle)
			}
			continue
		}

		switch c {
		case '[':
			inClass = true
			afterQuantifier = false
			elemKind = elemNone
			rangeEndPending = false
			prevChar = noPrevChar
			classStart = true
			sideOperands = 0
			sideHasRange = false
			opKind = 0
			negated = false
			sideStrings = false
			sideVals = nil
		case ']':
			return fmt.Errorf("lone quantifier brackets")
		case '{':
			if !quantifiable {
				return fmt.Errorf("nothing to repeat")
			}
			j := i + 1
			for j < n && isRegexpDecDigit(p[j]) {
				j++
			}
			if j == i+1 {
				return fmt.Errorf("incomplete quantifier")
			}
			minStr := string(p[i+1 : j])
			if at(j) == ',' {
				j++
				k := j
				for j < n && isRegexpDecDigit(p[j]) {
					j++
				}
				if j > k {
					lo, err1 := strconv.ParseFloat(minStr, 64)
					hi, err2 := strconv.ParseFloat(string(p[k:j]), 64)
					if err1 != nil || err2 != nil || lo > hi {
						return fmt.Errorf("numbers out of order in {} quantifier")
					}
				}
			}
			if at(j) != '}' {
				return fmt.Errorf("incomplete quantifier")
			}
			i = j
			quantifiable = false
			afterQuantifier = true
		case '}':
			return fmt.Errorf("lone quantifier brackets")
		case '(':
			depth++
			quantifiable = false
			afterQuantifier = false
			if at(i+1) == '?' {
				switch at(i + 2) {
				case ':', '=', '!':
					i += 2
				case '<':
					if at(i+3) == '=' || at(i+3) == '!' {
						i += 3
					} else {
						j := i + 3
						for j < n && p[j] != '>' {
							j++
						}
						if j >= n || j == i+3 {
							return fmt.Errorf("invalid capture group name")
						}
						i = j
					}
				}
			}
		case ')':
			depth--
			if depth < 0 {
				return fmt.Errorf("unmatched ')'")
			}
			quantifiable = true
			afterQuantifier = false
		case '*', '+':
			quantifiable = false
			afterQuantifier = true
		case '?':
			// A '?' right after a quantifier is the lazy marker.
			afterQuantifier = !afterQuantifier
			quantifiable = false
		case '|', '^', '$':
			quantifiable = false
			afterQuantifier = false
		default:
			quantifiable = true
			afterQuantifier = false
		}
	}
	if inClass {
		return fmt.Errorf("unterminated character class")
	}
	if depth != 0 {
		return fmt.Errorf("unterminated group")
	}
	return nil
}

// scanVStringDisjunction scans the body of a v-mode \q{...} class string
// disjunction. open is the index of '{'; end is the index just past the
// closing '}'. Each alternative is returned as its decoded code points.
func scanVStringDisjunction(p []rune, open int) (alts [][]rune, end int, err error) {
	errBad := fmt.Errorf("invalid class string disjunction")
	n := len(p)
	at := func(i int) rune {
		if i < n {
			return p[i]
		}
		return -1
	}
	hexRun := func(from, count int) (rune, bool) {
		var v rune
		for k := 0; k < count; k++ {
			d := at(from + k)
			if !isRegexpHexDigit(d) {
				return 0, false
			}
			x, _ := strconv.ParseUint(string(d), 16, 8)
			v = v<<4 | rune(x)
		}
		return v, true
	}
	var cur []rune
	// prevPlain is the previous unescaped plain character, or -1 after an
	// escape or '|'.
	prevPlain := rune(-1)
	i := open + 1
	for {
		if i >= n {
			return nil, n, fmt.Errorf("unterminated class string disjunction")
		}
		c := p[i]
		prev := prevPlain
		prevPlain = -1
		switch {
		case c == '}':
			alts = append(alts, cur)
			return alts, i + 1, nil
		case c == '|':
			alts = append(alts, cur)
			cur = nil
			i++
		case c == '\\':
			e := at(i + 1)
			switch {
			case e == -1:
				return nil, n, errBad
			case strings.ContainsRune("nrtfvb", e):
				cur = append(cur, map[rune]rune{'n': '\n', 'r': '\r', 't': '\t', 'f': '\f', 'v': 0x0B, 'b': 8}[e])
				i += 2
			case e == '0':
				if isRegexpDecDigit(at(i + 2)) {
					return nil, n, errBad
				}
				cur = append(cur, 0)
				i += 2
			case e == 'x':
				v, ok := hexRun(i+2, 2)
				if !ok {
					return nil, n, errBad
				}
				cur = append(cur, v)
				i += 4
			case e == 'u' && at(i+2) == '{':
				j := i + 3
				for j < n && isRegexpHexDigit(p[j]) {
					j++
				}
				if j == i+3 || at(j) != '}' {
					return nil, n, errBad
				}
				v, perr := strconv.ParseUint(string(p[i+3:j]), 16, 64)
				if perr != nil || v > 0x10FFFF {
					return nil, n, errBad
				}
				cur = append(cur, rune(v))
				i = j + 1
			case e == 'u':
				v, ok := hexRun(i+2, 4)
				if !ok {
					return nil, n, errBad
				}
				i += 6
				if v >= 0xD800 && v <= 0xDBFF && at(i) == '\\' && at(i+1) == 'u' {
					if lo, ok := hexRun(i+2, 4); ok && lo >= 0xDC00 && lo <= 0xDFFF {
						v = 0x10000 + (v-0xD800)<<10 + (lo - 0xDC00)
						i += 6
					}
				}
				cur = append(cur, v)
			case e == 'c':
				if !isRegexpASCIILetter(at(i + 2)) {
					return nil, n, errBad
				}
				cur = append(cur, at(i+2)&0x1F)
				i += 3
			case isRegexpASCIILetter(e) || isRegexpDecDigit(e):
				return nil, n, errBad
			case strings.ContainsRune("^$\\.*+?()[]{}|/&-!#%,:;<=>@`~", e):
				cur = append(cur, e)
				i += 2
			default:
				return nil, n, errBad
			}
		case c == '-':
			return nil, n, fmt.Errorf("unescaped '-' is not allowed in \\q")
		case strings.ContainsRune("()[]{}/", c), c == '&' && at(i+1) == '&':
			return nil, n, errBad
		default:
			if prev == c && strings.ContainsRune("!#$%&*+,.:;<=>?@^`~", c) {
				return nil, n, fmt.Errorf("reserved double punctuator in class string")
			}
			prevPlain = c
			cur = append(cur, c)
			i++
		}
	}
}
