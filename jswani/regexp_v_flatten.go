package jswani

import "strings"

// regexpEscapeEnd returns the index just past the escape sequence that
// starts at p[i] (a backslash). Braced and bracketed bodies of \p{...},
// \P{...}, \u{...} and \k<...> are part of the escape.
func regexpEscapeEnd(p []rune, i int) int {
	if i+1 >= len(p) {
		return len(p)
	}
	end := i + 2
	var opener, closer rune
	switch p[i+1] {
	case 'p', 'P', 'u':
		opener, closer = '{', '}'
	case 'k':
		opener, closer = '<', '>'
	default:
		return end
	}
	if end >= len(p) || p[end] != opener {
		return end
	}
	for end < len(p) && p[end] != closer {
		end++
	}
	if end < len(p) {
		end++
	}
	return end
}

// flattenVClass parses the class starting at p[i] == '[' and returns its
// flattened body (without the outer brackets and without a leading '^'),
// whether it was negated, the index just past the closing ']' and whether
// the class was terminated.
func flattenVClass(p []rune, i int) (body string, negated bool, next int, ok bool) {
	var b strings.Builder
	j := i + 1
	if j < len(p) && p[j] == '^' {
		negated = true
		j++
	}
	for j < len(p) {
		switch p[j] {
		case '\\':
			end := regexpEscapeEnd(p, j)
			b.WriteString(string(p[j:end]))
			j = end
		case '[':
			nbody, nneg, nnext, nok := flattenVClass(p, j)
			if !nok {
				return "", false, len(p), false
			}
			if nneg {
				// Not spliceable: keep the nested construct unchanged. This branch is
				// currently unreachable because flattenVClassUnions skips every class
				// that vClassNeedsSetOps reports, which includes classes containing
				// negated nested classes.
				b.WriteString(string(p[j:nnext]))
			} else {
				b.WriteString(nbody)
			}
			j = nnext
		case ']':
			out := b.String()
			// Invariant: a non-negated body never starts with a bare '^',
			// otherwise an empty nested class such as [[]^a] would turn
			// into the negated class [^a] after splicing.
			if !negated && strings.HasPrefix(out, "^") {
				out = `\` + out
			}
			return out, negated, j + 1, true
		default:
			b.WriteRune(p[j])
			j++
		}
	}
	return "", false, len(p), false
}

// flattenVClassUnions rewrites nested character classes in union position
// (v flag) by splicing their contents into the enclosing class, so that
// [[[0-9]]] becomes [0-9]. The pattern must already have been validated.
func flattenVClassUnions(pattern string) string {
	if strings.Count(pattern, "[") < 2 {
		return pattern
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
			if needs, end := vClassNeedsSetOps(p, i); needs {
				b.WriteString(string(p[i:end]))
				i = end
				continue
			}
			body, negated, next, ok := flattenVClass(p, i)
			if !ok {
				b.WriteString(string(p[i:]))
				return b.String()
			}
			b.WriteByte('[')
			if negated {
				b.WriteByte('^')
			}
			b.WriteString(body)
			b.WriteByte(']')
			i = next
		default:
			b.WriteRune(p[i])
			i++
		}
	}
	return b.String()
}
