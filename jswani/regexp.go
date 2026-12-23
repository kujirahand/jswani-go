package jswani

import (
	"fmt"
	"io"
	"sort"
	"sync"
	"unicode/utf16"

	"github.com/dlclark/regexp2/v2"

	"github.com/kujirahand/jswani-go/unistring"
)

type regexp2MatchCache struct {
	target String
	runes  []rune
	posMap []int
}

// Not goroutine-safe. Use regexp2Wrapper.cloneInto()
type regexp2Wrapper struct {
	rx    *regexp2.Regexp
	cache *regexp2MatchCache

	// groupNames caches the group names (read-only, shared with clones);
	// nil when the pattern has no named groups.
	groupNames     []string
	groupNamesDone bool
}

// emptyGroupNames is used as result.groups for patterns without named groups
// so that the per-match names lookup is not repeated.
var emptyGroupNames = []string{}

func (r *regexp2Wrapper) groupNamesFor(groupCount int) []string {
	if r.groupNamesDone {
		return r.groupNames
	}
	// The cache lives in each clone, so a regexp literal that is evaluated again starts empty. Look for a
	// named group first, so that a pattern without one does not allocate the names.
	named := false
	for i := 1; i < groupCount; i++ {
		if r.rx.GroupNameFromNumber(i) != "" {
			named = true
			break
		}
	}
	if named {
		names := make([]string, groupCount)
		for i := range groupCount {
			names[i] = r.rx.GroupNameFromNumber(i)
		}
		r.groupNames = names
	}
	r.groupNamesDone = true
	return r.groupNames
}

// Not goroutine-safe. Use regexpPattern.clone()
type regexpPattern struct {
	src string

	global, ignoreCase, multiline, dotAll, sticky, unicode bool

	unicodeSets bool

	regexp2Wrapper *regexp2Wrapper

	// simple is non-nil when the pattern can be matched by the
	// hand-written matcher in regexp_simple.go (Issue #217). It is
	// read-only and shared with clones.
	simple *simplePattern
}

// simpleTarget returns s as a byte string when the simple matcher can
// be used for it: the pattern is simple and s is pure ASCII, so byte
// offsets equal UTF-16 indexes.
func (p *regexpPattern) simpleTarget(s String) (string, bool) {
	if p.simple == nil {
		return "", false
	}
	a, u := devirtualizeString(s)
	if u != nil {
		return "", false
	}
	return string(a), true
}

// unicodeMode reports whether code-point (u or v flag) semantics apply.
func (p *regexpPattern) unicodeMode() bool { return p.unicode || p.unicodeSets }

type regexpResult struct {
	indexes []int
	groups  []string
}

func compileRegexp2(src string, multiline, dotAll, ignoreCase, unicode bool) (*regexp2Wrapper, error) {
	var opts = regexp2.ECMAScript
	if multiline {
		opts |= regexp2.Multiline
	}
	if dotAll {
		opts |= regexp2.Singleline
	}
	if ignoreCase {
		opts |= regexp2.IgnoreCase
	}
	if unicode {
		opts |= regexp2.Unicode
	}
	regexp2Pattern, err1 := regexp2.Compile(src, opts)
	if err1 != nil {
		return nil, fmt.Errorf("Invalid regular expression (regexp2): %s (%v)", src, err1)
	}

	return &regexp2Wrapper{rx: regexp2Pattern}, nil
}

func (p *regexpPattern) findSubmatchIndex(s String, start int) regexpResult {
	// Bypassing regexp2 leaves its match cache untouched. That cache only
	// holds the rune conversion of a target, keyed by target identity, so
	// it stays valid and later regexp2 calls behave the same.
	if str, ok := p.simpleTarget(s); ok {
		var ms, me int
		var found bool
		if p.sticky {
			// execRegexp (the only caller) rejects a sticky match that
			// does not start at start, so only that position is tried.
			ms = start
			me, found = p.simple.matchSticky(str, start)
		} else {
			ms, me, found = p.simple.find(str, start)
		}
		if !found {
			return regexpResult{}
		}
		// Simple patterns have no groups; regexp2 reports nil names then.
		return regexpResult{indexes: []int{ms, me}}
	}
	return p.regexp2Wrapper.findSubmatchIndex(s, start, p.unicodeMode(), true)
}

// simpleFindAllTarget is simpleTarget for the find-all hooks, which
// additionally require that the pattern cannot match empty, so the
// empty-match advancing of the regexp2 loops never comes into play.
func (p *regexpPattern) simpleFindAllTarget(s String) (string, bool) {
	if p.simple == nil || p.simple.canMatchEmpty() {
		return "", false
	}
	return p.simpleTarget(s)
}

func (p *regexpPattern) findAllSubmatchIndex(s String, start int, limit int, sticky bool) []regexpResult {
	if str, ok := p.simpleFindAllTarget(s); ok {
		if limit < 0 {
			limit = len(str) + 1
		}
		var flat []int
		p.simple.forEach(str, start, sticky, func(ms, me int) bool {
			flat = append(flat, ms, me)
			limit--
			return limit > 0
		})
		results := make([]regexpResult, len(flat)/2)
		for i := range results {
			results[i] = regexpResult{indexes: flat[2*i : 2*i+2 : 2*i+2]}
		}
		return results
	}
	return p.regexp2Wrapper.findAllSubmatchIndex(s, start, limit, sticky, p.unicodeMode())
}

// findAllMatchPairs is findAllSubmatchIndex reduced to the whole-match
// ranges, returned as flat start/end pairs (Issue #141). Callers that
// never look at capture groups (a global replace with a literal
// replacement string, a global match) can skip materialising a
// regexpResult per match. ok is false when a match reports capture
// groups; the caller must then use findAllSubmatchIndex instead.
func (p *regexpPattern) findAllMatchPairs(s String, start int, sticky bool) (pairs []int, ok bool) {
	if str, ok := p.simpleFindAllTarget(s); ok {
		var c matchPairCollector
		p.simple.forEach(str, start, sticky, c.add)
		return c.pairs(), true
	}
	return p.regexp2Wrapper.findAllMatchPairs(s, start, sticky, p.unicodeMode())
}

func (r *regexp2Wrapper) findAllMatchPairs(s String, start int, sticky, fullUnicode bool) ([]int, bool) {
	var c matchPairCollector
	ok := r.forEachMatchPair(s, start, sticky, fullUnicode, c.add)
	if !ok {
		return nil, false
	}
	return c.pairs(), true
}

// forEachMatchPair is the scan behind findAllMatchPairs, streaming
// each whole-match range to fn instead of collecting it (Issue
// #150). fn returns false to stop the scan early. The result is
// false only when a match reports capture groups, exactly like
// findAllMatchPairs.
func (p *regexpPattern) forEachMatchPair(s String, start int, sticky bool, fn func(mstart, mend int) bool) bool {
	if str, ok := p.simpleFindAllTarget(s); ok {
		p.simple.forEach(str, start, sticky, fn)
		return true
	}
	return p.regexp2Wrapper.forEachMatchPair(s, start, sticky, p.unicodeMode(), fn)
}

func (r *regexp2Wrapper) forEachMatchPair(s String, start int, sticky, fullUnicode bool, fn func(mstart, mend int) bool) bool {
	a, u := devirtualizeString(s)
	if u != nil {
		if fullUnicode {
			return r.forEachMatchPairUnicode(u, start, sticky, fn)
		}
		return r.forEachMatchPairUTF16(strUnicode(u), start, sticky, fn)
	}
	return r.forEachMatchPairUTF16(strASCII(a), start, sticky, fn)
}

// matchPairCollector gathers match ranges in bounded chunks, so
// collecting never copies ranges that are already stored (the
// pattern findAllSubmatchIndexUTF16 uses for its results). The
// chunks are flattened once, when the total count is known.
type matchPairCollector struct {
	chunks [][]int
	cur    []int
	count  int
}

func (c *matchPairCollector) add(mstart, mend int) bool {
	if cap(c.cur)-len(c.cur) < 2 {
		if c.cur != nil {
			c.chunks = append(c.chunks, c.cur)
		}
		// Most find-all scans find only a handful of matches (a
		// global match over one line of text), so start with a
		// small chunk and double; the large scans (a whole document)
		// still reach the cap in a few steps (Issue #168).
		n := 32
		if s := cap(c.cur); s > 0 {
			n = min(s*2, 16384)
		}
		c.cur = make([]int, 0, n)
	}
	c.cur = append(c.cur, mstart, mend)
	c.count++
	return true
}

func (c *matchPairCollector) pairs() []int {
	if len(c.chunks) == 0 {
		return c.cur
	}
	out := make([]int, 0, c.count*2)
	for _, ch := range c.chunks {
		out = append(out, ch...)
	}
	return append(out, c.cur...)
}

func (r *regexp2Wrapper) forEachMatchPairUTF16(s String, start int, sticky bool, fn func(mstart, mend int) bool) bool {
	bp, runes := borrowRunes(s)
	defer runeBufPool.Put(bp)
	aborted := false
	err := r.rx.FindRunesMatches(runes, start, func(match regexp2.MatchView) bool {
		if match.GroupCount() > 1 {
			aborted = true
			return false
		}
		pos, length, _ := match.GroupRange(0)
		if sticky {
			if pos != start {
				return false
			}
			if length == 0 {
				start = advanceStringIndex(s, start, false)
			} else {
				start = pos + length
			}
		}
		return fn(pos, pos+length)
	})
	if err != nil {
		panic(rangeError(err.Error()))
	}
	return !aborted
}

func (r *regexp2Wrapper) forEachMatchPairUnicode(s unicodeString, start int, sticky bool, fn func(mstart, mend int) bool) bool {
	var posMap []int
	var runes []rune
	var mappedStart int
	var splitPair bool
	var savedRune rune
	if cache := r.cache; cache != nil && cache.posMap != nil && cache.target.SameAs(valStr(strUnicode(s))) {
		runes, posMap = cache.runes, cache.posMap
		mappedStart, splitPair = posMapReverseLookup(posMap, start)
	} else {
		posMap, runes, mappedStart, splitPair = buildPosMap(&lenientUtf16Decoder{utf16Reader: s.utf16Reader()}, s.Length(), start)
	}
	if splitPair {
		// temporarily set the rune at mappedStart to the second code point of the pair
		_, second := utf16.EncodeRune(runes[mappedStart])
		savedRune, runes[mappedStart] = runes[mappedStart], second
		defer func() { runes[mappedStart] = savedRune }()
	}
	aborted := false
	err := r.rx.FindRunesMatches(runes, mappedStart, func(match regexp2.MatchView) bool {
		if match.GroupCount() > 1 {
			aborted = true
			return false
		}
		startPos, length, _ := match.GroupRange(0)
		mStart, mEnd := posMap[startPos], posMap[startPos+length]
		if sticky {
			if mStart != start {
				return false
			}
			if mStart == mEnd {
				// Mirrors findAllSubmatchIndexUnicode, which also
				// advances by one code unit here.
				start = advanceStringIndex(strUnicode(s), start, false)
			} else {
				start = mEnd
			}
		}
		return fn(mStart, mEnd)
	})
	if err != nil {
		panic(rangeError(err.Error()))
	}
	return !aborted
}

// regexpPatternAlloc lets a cloned regexpPattern and its regexp2Wrapper share one allocation.
type regexpPatternAlloc struct {
	p regexpPattern
	w regexp2Wrapper
}

// clone creates a copy of the regexpPattern which can be used concurrently.
func (p *regexpPattern) clone() *regexpPattern {
	a := new(regexpPatternAlloc)
	ret := &a.p
	*ret = regexpPattern{
		src:        p.src,
		global:     p.global,
		ignoreCase: p.ignoreCase,
		multiline:  p.multiline,
		dotAll:     p.dotAll,
		sticky:     p.sticky,
		unicode:    p.unicode,

		unicodeSets: p.unicodeSets,

		simple: p.simple,
	}
	if p.regexp2Wrapper != nil {
		p.regexp2Wrapper.cloneInto(&a.w)
		ret.regexp2Wrapper = &a.w
	}
	return ret
}

type regexpObject struct {
	baseObject
	pattern *regexpPattern
	source  String

	standard bool
}

func (r *regexp2Wrapper) findSubmatchIndex(s String, start int, fullUnicode, doCache bool) regexpResult {
	if fullUnicode {
		return r.findSubmatchIndexUnicode(s, start, doCache)
	}
	return r.findSubmatchIndexUTF16(s, start, doCache)
}

// fillRunes converts s to UTF-16 code units in buf, growing buf if
// needed, and returns the filled slice. It is the conversion
// borrowRunes performs, but into a caller-owned buffer so the
// single-match path can recycle one buffer across calls instead of
// converting into a fresh allocation every time (Issue #168).
// devirtualizeString flattens every representation, so the result
// is identical to s.utf16Runes().
func fillRunes(buf []rune, s String) []rune {
	a, u := devirtualizeString(s)
	var n int
	if u != nil {
		n = len(u) - 1
	} else {
		n = len(a)
	}
	if cap(buf) < n {
		buf = make([]rune, n)
	} else {
		buf = buf[:n]
	}
	if u == nil {
		for i := range a {
			buf[i] = rune(a[i])
		}
	} else {
		for i, ch := range u[1:] {
			buf[i] = rune(ch)
		}
	}
	return buf
}

func (r *regexp2Wrapper) findSubmatchIndexUTF16(s String, start int, doCache bool) regexpResult {
	var runes []rune
	var stale *regexp2MatchCache
	if cache := r.cache; cache != nil && cache.posMap == nil && cache.target.SameAs(valStr(s)) {
		runes = cache.runes
	} else {
		// Recycle the previous cache entry's conversion buffer
		// instead of converting into a fresh allocation: the
		// entry is replaced by this call in every outcome. The
		// entry is detached (kept in stale) before the refill so
		// a panic during matching cannot leave a live entry
		// pointing at runes that no longer belong to its target;
		// it is reinstalled, with its struct reused, when the
		// new conversion is stored below (Issue #168).
		if r.cache != nil {
			stale = r.cache
			r.cache = nil
			runes = fillRunes(stale.runes, s)
		} else {
			runes = fillRunes(nil, s)
		}
	}
	var result regexpResult
	// Using FindRunesMatches with a one-shot callback instead of
	// FindRunesMatchStartingAt keeps the match state inside regexp2's runner
	// pool, avoiding the per-call Match and match text allocations.
	// A match is observable as a non-empty result.indexes.
	err := r.rx.FindRunesMatches(runes, start, func(match regexp2.MatchView) bool {
		groupCount := match.GroupCount()
		result = regexpResult{
			indexes: make([]int, 0, groupCount<<1),
		}
		for i := range groupCount {
			// GroupRange avoids materialising Group objects; note that on a
			// match owned by the runner (see FindRunesMatches) Groups() would
			// not even report group 0 as captured.
			if startPos, length, ok := match.GroupRange(i); ok {
				result.indexes = append(result.indexes, startPos, startPos+length)
			} else {
				result.indexes = append(result.indexes, -1, 0)
			}
		}
		result.groups = r.groupNamesFor(groupCount)
		return false
	})
	if err != nil {
		panic(rangeError(err.Error()))
	}
	if doCache {
		// The conversion is a pure function of the target, so it
		// is cached whether or not the string matched; the next
		// call on a different string recycles the buffer above.
		// (Previously a non-match cleared the cache, which made
		// exec/test/search loops over distinct strings convert —
		// and allocate — on every call.)
		if stale != nil {
			r.cache = stale
		} else if r.cache == nil {
			r.cache = new(regexp2MatchCache)
		}
		*r.cache = regexp2MatchCache{
			target: s,
			runes:  runes,
		}
	} else {
		r.cache = nil
	}
	return result
}

func (r *regexp2Wrapper) findSubmatchIndexUnicode(s String, start int, doCache bool) regexpResult {
	var runes []rune
	var posMap []int
	var mappedStart int
	var splitPair bool
	var savedRune rune
	if cache := r.cache; cache != nil && cache.posMap != nil && cache.target.SameAs(valStr(s)) {
		runes, posMap = cache.runes, cache.posMap
		mappedStart, splitPair = posMapReverseLookup(posMap, start)
	} else {
		posMap, runes, mappedStart, splitPair = buildPosMap(&lenientUtf16Decoder{utf16Reader: s.utf16Reader()}, s.Length(), start)
	}
	if splitPair {
		// temporarily set the rune at mappedStart to the second code point of the pair
		_, second := utf16.EncodeRune(runes[mappedStart])
		savedRune, runes[mappedStart] = runes[mappedStart], second
		defer func() { runes[mappedStart] = savedRune }()
	}
	var result regexpResult
	matched := false
	// Using FindRunesMatches with a one-shot callback instead of
	// FindRunesMatchStartingAt keeps the match state inside regexp2's runner
	// pool, avoiding the per-call Match and match text allocations.
	err := r.rx.FindRunesMatches(runes, mappedStart, func(match regexp2.MatchView) bool {
		matched = true
		groupCount := match.GroupCount()
		result = regexpResult{
			indexes: make([]int, 0, groupCount<<1),
		}
		for i := range groupCount {
			// GroupRange avoids materialising Group objects; note that on a
			// match owned by the runner (see FindRunesMatches) Groups() would
			// not even report group 0 as captured.
			if startPos, length, ok := match.GroupRange(i); ok {
				result.indexes = append(result.indexes, posMap[startPos], posMap[startPos+length])
			} else {
				result.indexes = append(result.indexes, -1, 0)
			}
		}
		result.groups = r.groupNamesFor(groupCount)
		return false
	})
	if err != nil {
		panic(rangeError(err.Error()))
	}
	if doCache && matched {
		if r.cache == nil {
			r.cache = new(regexp2MatchCache)
		}
		*r.cache = regexp2MatchCache{
			target: s,
			runes:  runes,
			posMap: posMap,
		}
	} else {
		r.cache = nil
	}
	return result
}

// runeBufPool recycles the []rune conversion buffers used by the
// find-all paths. A buffer is only borrowed for the duration of one
// FindRunesMatches call: the callback records indexes, never the runes
// themselves, and no JavaScript runs while a buffer is borrowed, so
// reuse cannot change observable behaviour.
var runeBufPool = sync.Pool{New: func() any { b := make([]rune, 0, 64); return &b }}

// borrowRunes converts s to UTF-16 runes in a pooled buffer and
// returns the pool handle (to be Put back unchanged — taking the
// address of a local slice instead would allocate on every call) and
// the borrowed runes. devirtualizeString flattens every
// representation (including concat and imported strings) to ASCII or
// unicode, so the conversion always succeeds.
func borrowRunes(s String) (*[]rune, []rune) {
	a, u := devirtualizeString(s)
	var n int
	if u != nil {
		n = len(u) - 1
	} else {
		n = len(a)
	}
	bp := runeBufPool.Get().(*[]rune)
	if cap(*bp) < n {
		*bp = make([]rune, n)
	}
	runes := (*bp)[:n]
	if u == nil {
		for i := range a {
			runes[i] = rune(a[i])
		}
	} else {
		for i, ch := range u[1:] {
			runes[i] = rune(ch)
		}
	}
	return bp, runes
}

func (r *regexp2Wrapper) findAllSubmatchIndexUTF16(s String, start, limit int, sticky bool) []regexpResult {
	bp, runes := borrowRunes(s)
	defer runeBufPool.Put(bp)
	if limit < 0 {
		limit = len(runes) + 1
	}
	est := len(runes)/8 + 2
	if est > 256 {
		est = 256
	}
	if limit > 0 && limit < est {
		est = limit
	}
	// A compiled pattern has a fixed number of capture slots. Keep ranges
	// in bounded chunks so growth never copies already collected offsets.
	var chunks [][]int
	var flat []int
	var names []string
	var width, count int
	err := r.rx.FindRunesMatches(runes, start, func(match regexp2.MatchView) bool {
		pos, length, _ := match.GroupRange(0)
		if sticky {
			if pos != start {
				return false
			}
			if length == 0 {
				start = advanceStringIndex(s, start, false)
			} else {
				start = pos + length
			}
		}
		if width == 0 {
			groups := match.GroupCount()
			width = 2 * groups
			if groups > 1 {
				names = r.groupNamesFor(groups)
				if names == nil {
					names = emptyGroupNames
				}
			}
		}
		if cap(flat)-len(flat) < width {
			if len(flat) > 0 {
				chunks = append(chunks, flat)
			}
			flat = make([]int, 0, max(width, min(est*width, 8192)))
			est = min(est*2, 4096)
		}
		flat = append(flat, pos, pos+length)
		for i := 1; i < width/2; i++ {
			if p, n, ok := match.GroupRange(i); ok {
				flat = append(flat, p, p+n)
			} else {
				flat = append(flat, -1, 0)
			}
		}
		count++
		limit--
		return limit > 0
	})
	if err != nil {
		panic(rangeError(err.Error()))
	}
	// Allocate the slice headers once, after the match count is known.
	results := make([]regexpResult, count)
	if len(chunks) > 0 {
		chunks = append(chunks, flat)
		flat = nil
	}
	for i := range results {
		if len(flat) == 0 {
			flat = chunks[0]
			chunks = chunks[1:]
		}
		results[i] = regexpResult{indexes: flat[:width:width], groups: names}
		flat = flat[width:]
	}
	return results
}

func buildPosMap(rd io.RuneReader, l, start int) (posMap []int, runes []rune, mappedStart int, splitPair bool) {
	posMap = make([]int, 0, l+1)
	curPos := 0
	runes = make([]rune, 0, l)
	startFound := false
	for {
		if !startFound {
			if curPos == start {
				mappedStart = len(runes)
				startFound = true
			}
			if curPos > start {
				// start position splits a surrogate pair
				mappedStart = len(runes) - 1
				splitPair = true
				startFound = true
			}
		}
		rn, size, err := rd.ReadRune()
		if err != nil {
			break
		}
		runes = append(runes, rn)
		posMap = append(posMap, curPos)
		curPos += size
	}
	posMap = append(posMap, curPos)
	return
}

func posMapReverseLookup(posMap []int, pos int) (int, bool) {
	mapped := sort.SearchInts(posMap, pos)
	if mapped < len(posMap) && posMap[mapped] != pos {
		return mapped - 1, true
	}
	return mapped, false
}

func (r *regexp2Wrapper) findAllSubmatchIndexUnicode(s unicodeString, start, limit int, sticky bool) []regexpResult {
	var posMap []int
	var runes []rune
	var mappedStart int
	var splitPair bool
	var savedRune rune
	if cache := r.cache; cache != nil && cache.posMap != nil && cache.target.SameAs(valStr(strUnicode(s))) {
		runes, posMap = cache.runes, cache.posMap
		mappedStart, splitPair = posMapReverseLookup(posMap, start)
	} else {
		posMap, runes, mappedStart, splitPair = buildPosMap(&lenientUtf16Decoder{utf16Reader: s.utf16Reader()}, s.Length(), start)
	}
	if splitPair {
		// temporarily set the rune at mappedStart to the second code point of the pair
		_, second := utf16.EncodeRune(runes[mappedStart])
		savedRune, runes[mappedStart] = runes[mappedStart], second
		defer func() { runes[mappedStart] = savedRune }()
	}
	if limit < 0 {
		limit = len(s) + 1
	}
	est := len(runes)/8 + 2
	if est > 256 {
		est = 256
	}
	results := make([]regexpResult, 0, est)
	flat := make([]int, 0, est*2)
	var names []string
	err := r.rx.FindRunesMatches(runes, mappedStart, func(match regexp2.MatchView) bool {
		var result regexpResult
		if groupCount := match.GroupCount(); groupCount > 1 {
			if names == nil {
				names = r.groupNamesFor(groupCount)
				if names == nil {
					names = emptyGroupNames
				}
			}
			base := len(flat)
			for i := range groupCount {
				if startPos, length, ok := match.GroupRange(i); ok {
					flat = append(flat, posMap[startPos], posMap[startPos+length])
				} else {
					flat = append(flat, -1, 0)
				}
			}
			result.indexes = flat[base:len(flat):len(flat)]
			result.groups = names
		} else {
			base := len(flat)
			startPos, length, _ := match.GroupRange(0)
			flat = append(flat, posMap[startPos], posMap[startPos+length])
			result.indexes = flat[base:len(flat):len(flat)]
		}

		if sticky && len(result.indexes) > 1 {
			if result.indexes[0] != start {
				return false
			}
			if result.indexes[0] == result.indexes[1] {
				start = advanceStringIndex(strUnicode(s), start, false)
			} else {
				start = result.indexes[1]
			}
		}

		results = append(results, result)
		limit--
		return limit > 0
	})
	if err != nil {
		panic(rangeError(err.Error()))
	}
	return results
}

func (r *regexp2Wrapper) findAllSubmatchIndex(s String, start, limit int, sticky, fullUnicode bool) []regexpResult {
	a, u := devirtualizeString(s)
	if u != nil {
		if fullUnicode {
			return r.findAllSubmatchIndexUnicode(u, start, limit, sticky)
		}
		return r.findAllSubmatchIndexUTF16(strUnicode(u), start, limit, sticky)
	}
	return r.findAllSubmatchIndexUTF16(strASCII(a), start, limit, sticky)
}

// cloneInto makes ret a copy of r which can be used concurrently.
func (r *regexp2Wrapper) cloneInto(ret *regexp2Wrapper) {
	*ret = regexp2Wrapper{
		rx:             r.rx,
		groupNames:     r.groupNames,
		groupNamesDone: r.groupNamesDone,
	}
}

func (r *Runtime) createRegexpGroupsObj(valueArray []Value, groupNames []string) *Object {
	var groups *baseObject
	for index := 1; index < len(valueArray); index++ {
		if index < len(groupNames) {
			name := groupNames[index]
			if name == "" {
				continue
			} else if groups == nil {
				groups = r.newBaseObject(nil, classObject)
			}
			groups.setOwnStr(unistring.NewFromString(name), valueArray[index], false)
		}
	}
	if groups != nil {
		return groups.val
	}
	return nil
}

func createRegexpGroupsMap(result regexpResult) (groups map[unistring.String]int) {
	if len(result.groups) > 0 {
		groups = make(map[unistring.String]int)
		for i := 1; i < len(result.groups); i++ {
			if group := result.groups[i]; group != "" {
				idx := i * 2
				if idx < len(result.indexes)-1 {
					groups[unistring.NewFromString(group)] = idx
				}
			}
		}
	}
	return
}

func (r *regexpObject) execResultToArray(target String, result regexpResult) Value {
	captureCount := len(result.indexes) >> 1
	valueArray := make([]Value, captureCount)
	matchIndex := result.indexes[0]
	valueArray[0] = valStr(target.Substring(result.indexes[0], result.indexes[1]))
	lowerBound := 0
	for index := 1; index < captureCount; index++ {
		offset := index << 1
		if result.indexes[offset] >= 0 && result.indexes[offset+1] >= lowerBound {
			valueArray[index] = valStr(target.Substring(result.indexes[offset], result.indexes[offset+1]))
			lowerBound = result.indexes[offset]
		} else {
			valueArray[index] = _undefined
		}
	}
	match := r.val.runtime.newArrayValues(valueArray)
	match.self.setOwnStr("input", valStr(target), false)
	match.self.setOwnStr("index", intToValue(int64(matchIndex)), false)

	groups := r.val.runtime.createRegexpGroupsObj(valueArray, result.groups)

	var groupsVal Value
	if groups != nil {
		groupsVal = valObj(groups)
	} else {
		groupsVal = _undefined
	}
	match.self.defineOwnPropertyStr("groups", PropertyDescriptor{
		Value:        groupsVal,
		Writable:     FLAG_TRUE,
		Configurable: FLAG_TRUE,
		Enumerable:   FLAG_TRUE,
	}, false)

	return valObj(match)
}

func (r *regexpObject) getLastIndex() int64 {
	lastIndex := toLength(r.getStr("lastIndex", Value{}))
	if !r.pattern.global && !r.pattern.sticky {
		return 0
	}
	return lastIndex
}

// updateRegExpLegacyProps records a successful match in the realm's legacy
// RegExp state (RegExp.$1-$9, input, lastMatch, lastParen, leftContext,
// rightContext). It must only be called for successful matches; failed
// matches leave the previous values untouched.
func (r *Runtime) updateRegExpLegacyProps(target String, result regexpResult) {
	if len(result.indexes) < 2 {
		return
	}
	start, end := result.indexes[0], result.indexes[1]
	r.regexpLegacy.input = target
	r.regexpLegacy.lastMatch = target.Substring(start, end)
	r.regexpLegacy.leftContext = target.Substring(0, start)
	r.regexpLegacy.rightContext = target.Substring(end, target.Length())
	lastParen := stringEmpty
	captureCount := len(result.indexes) >> 1
	for i := 0; i < len(r.regexpLegacy.captures); i++ {
		capture := stringEmpty
		if i+1 < captureCount {
			offset := (i + 1) << 1
			if result.indexes[offset] >= 0 && result.indexes[offset+1] >= result.indexes[offset] {
				capture = target.Substring(result.indexes[offset], result.indexes[offset+1])
				lastParen = capture
			}
		}
		r.regexpLegacy.captures[i] = capture
	}
	r.regexpLegacy.lastParen = lastParen
}

func legacyString(s String) String {
	if s.IsZero() {
		return stringEmpty
	}
	return s
}

func (r *regexpObject) execRegexp(target String) (match bool, result regexpResult) {
	index := r.getLastIndex()
	if index >= 0 && index <= int64(target.Length()) {
		result = r.pattern.findSubmatchIndex(target, int(index))
	}
	match = len(result.indexes) > 0 && (!r.pattern.sticky || int64(result.indexes[0]) == index)
	if match {
		r.val.runtime.updateRegExpLegacyProps(target, result)
	}

	if r.pattern.global || r.pattern.sticky {
		var newLastIndex int64
		if match {
			newLastIndex = int64(result.indexes[1])
		}
		r.setOwnStr("lastIndex", intToValue(newLastIndex), true)
	}

	return
}

func (r *regexpObject) exec(target String) Value {
	match, result := r.execRegexp(target)
	if match {
		return r.execResultToArray(target, result)
	}
	return _null
}

func (r *regexpObject) test(target String) bool {
	match, _ := r.execRegexp(target)
	return match
}

func (r *regexpObject) clone() *regexpObject {
	r1 := r.val.runtime.newRegexpObject(r.prototype)
	r1.source = r.source
	r1.pattern = r.pattern

	return r1
}

func (r *regexpObject) init() {
	r.baseObject.init()
	r.standard = true
	r._putProp("lastIndex", intToValue(0), true, false, false)
}

func (r *regexpObject) setProto(proto *Object, throw bool) bool {
	res := r.baseObject.setProto(proto, throw)
	if res {
		r.standard = false
	}
	return res
}

func (r *regexpObject) defineOwnPropertyStr(name unistring.String, desc PropertyDescriptor, throw bool) bool {
	res := r.baseObject.defineOwnPropertyStr(name, desc, throw)
	if res {
		r.standard = false
	}
	return res
}

func (r *regexpObject) defineOwnPropertySym(name *Symbol, desc PropertyDescriptor, throw bool) bool {
	res := r.baseObject.defineOwnPropertySym(name, desc, throw)
	if res && r.standard {
		switch name {
		case SymMatch, SymMatchAll, SymSearch, SymSplit, SymReplace:
			r.standard = false
		}
	}
	return res
}

func (r *regexpObject) deleteStr(name unistring.String, throw bool) bool {
	res := r.baseObject.deleteStr(name, throw)
	if res {
		r.standard = false
	}
	return res
}

func (r *regexpObject) setOwnStr(name unistring.String, value Value, throw bool) bool {
	res := r.baseObject.setOwnStr(name, value, throw)
	if res && r.standard && name == "exec" {
		r.standard = false
	}
	return res
}

func (r *regexpObject) setOwnSym(name *Symbol, value Value, throw bool) bool {
	res := r.baseObject.setOwnSym(name, value, throw)
	if res && r.standard {
		switch name {
		case SymMatch, SymMatchAll, SymSearch, SymSplit, SymReplace:
			r.standard = false
		}
	}
	return res
}
