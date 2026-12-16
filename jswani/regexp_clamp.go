package jswani

import "strings"

const regexpMaxQuantifier = "2147483647"

// clampDigits returns digits unchanged if its value fits in regexp2's limit,
// otherwise the limit itself.
func clampDigits(digits string) string {
	s := strings.TrimLeft(digits, "0")
	if len(s) > len(regexpMaxQuantifier) || (len(s) == len(regexpMaxQuantifier) && s > regexpMaxQuantifier) {
		return regexpMaxQuantifier
	}
	return digits
}

// digitsGreater reports whether the non-negative integer written as a
// is greater than the one written as b. The comparison is done on the
// digit strings so arbitrarily long inputs cannot overflow.
func digitsGreater(a, b string) bool {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) > len(b)
	}
	return a > b
}

func scanDigits(r []rune, i int) int {
	for i < len(r) && r[i] >= '0' && r[i] <= '9' {
		i++
	}
	return i
}

// clampRegexpQuantifiers clamps quantifier counts above 2147483647 in
// {n}, {n,} and {n,m} to 2147483647. Other braces are left untouched.
// The original string is returned when nothing was clamped.
func clampRegexpQuantifiers(pattern string) string {
	r := []rune(pattern)
	var sb strings.Builder
	changed := false
	inClass := false
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case c == '\\':
			sb.WriteRune(c)
			i++
			if i < len(r) {
				sb.WriteRune(r[i])
				i++
			}
		case inClass:
			if c == ']' {
				inClass = false
			}
			sb.WriteRune(c)
			i++
		case c == '[':
			inClass = true
			sb.WriteRune(c)
			i++
		case c == '{':
			j := scanDigits(r, i+1)
			if j == i+1 {
				sb.WriteRune(c)
				i++
				break
			}
			first := string(r[i+1 : j])
			second, hasComma, hasSecond := "", false, false
			k := j
			if k < len(r) && r[k] == ',' {
				hasComma = true
				k++
				e := scanDigits(r, k)
				if e > k {
					hasSecond = true
					second = string(r[k:e])
				}
				k = e
			}
			if k >= len(r) || r[k] != '}' {
				sb.WriteRune(c)
				i++
				break
			}
			if hasSecond && digitsGreater(first, second) {
				// An out-of-order range must stay a syntax error;
				// clamping both bounds to the same value would
				// silently accept it.
				sb.WriteString(string(r[i : k+1]))
				i = k + 1
				break
			}
			nf := clampDigits(first)
			ns := second
			if hasSecond {
				ns = clampDigits(second)
			}
			if nf != first || ns != second {
				changed = true
			}
			sb.WriteByte('{')
			sb.WriteString(nf)
			if hasComma {
				sb.WriteByte(',')
				sb.WriteString(ns)
			}
			sb.WriteByte('}')
			i = k + 1
		default:
			sb.WriteRune(c)
			i++
		}
	}
	if !changed {
		return pattern
	}
	return sb.String()
}
