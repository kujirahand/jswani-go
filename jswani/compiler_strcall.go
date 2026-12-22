package jswani

import (
	"sync/atomic"

	"github.com/kujirahand/jswani-go/unistring"
)

// stackStrCall fuses a method call on a local receiver whose method
// name belongs to the standard String.prototype methods (Issue #150):
//
//	loadRecv; getPropCallee(name); argLoads...; call(n)   (or callNum)
//
// When the receiver is a primitive string and the string inline
// cache resolves the callee to a standard method object, the call
// runs through Runtime.callStringMethod directly, skipping the
// callee push, the call instruction, the context push/pop and the
// FunctionCall plumbing. Every other case executes the original
// first instruction and continues with the untouched sequence, so
// the fusion is invisible unless it fires. As with the other stack
// fusions, only the first instruction is replaced; the originals
// stay in place, so a jump into the middle of the sequence runs
// them unchanged.
//
// The absorbed argument instructions are restricted to side-effect
// free loads (stack/stash slots, constants, numeric slots and
// register binary operations on readable operands), evaluated in
// order into a small array. A lexical load that hits the temporal
// dead zone starts the throw exactly like the original load would;
// the fused instruction then returns without touching the stack or
// the program counter, following the loadLocalSlot precedent.

var enableStackStrCall = true

// strCallArg is one absorbed load instruction, reduced to a pure
// read. kind selects the reader; idx holds the load's operand (for
// strArgLocal it is the operand of the mirrored load instruction,
// whose localSlotKind is in local).
type strCallArg struct {
	kind  uint8
	idx   int32
	local int32
	v     Value
	bin   *regBin
	elem  *getElemLocal
	glob  *loadGlobalCached
	sub   bool // strArgSlotBinConst: true for _sub, false for _add
}

const (
	strArgStack uint8 = iota
	strArgLocal
	strArgConst
	strArgNumSlot
	strArgRegBin
	strArgElem
	strArgGlobal
	strArgSlotBinConst // loadSlotBoxed(idx); loadVal(v); _sub or _add
)

// Read outcomes for strCallArg.read.
const (
	strReadOK = iota
	strReadFallback // not readable purely; run the original sequence
	strReadThrew    // a TDZ throw was started; return without touching anything
)

func (a *strCallArg) read(vm *vm) (Value, int) {
	switch a.kind {
	case strArgStack:
		return stackOperand(vm, loadStack(a.idx)), strReadOK
	case strArgLocal:
		v, ok := loadLocalSlot(vm, localSlotRef{idx: a.idx, kind: localSlotKind(a.local)})
		if !ok {
			return Value{}, strReadThrew
		}
		return v, strReadOK
	case strArgConst:
		return a.v, strReadOK
	case strArgNumSlot:
		return tmpValue(vm.numSlot(uint32(a.idx))), strReadOK
	case strArgRegBin:
		x, ok := a.bin.a.get(vm)
		if !ok {
			return Value{}, strReadFallback
		}
		y, ok := a.bin.b.get(vm)
		if !ok {
			return Value{}, strReadFallback
		}
		if isRegCompare(a.bin.op) {
			c, ok := regCompare(a.bin.op, x, y)
			if !ok {
				return Value{}, strReadFallback
			}
			return valBool(c), strReadOK
		}
		v, ok := regArith(a.bin.op, x, y)
		if !ok {
			return Value{}, strReadFallback
		}
		return v, strReadOK
	case strArgElem:
		// Only the plain-array-element prefix of getElemLocal.read:
		// its generic path can run user code (getters, ToPropertyKey),
		// so anything else falls back.
		recv, ok := loadLocalSlot(vm, a.elem.recv)
		if !ok {
			return Value{}, strReadThrew
		}
		key, ok := loadLocalSlot(vm, a.elem.idx)
		if !ok {
			return Value{}, strReadThrew
		}
		if arr, i, ok := plainArrayElem(recv, key); ok {
			return arr.values[i], strReadOK
		}
		return Value{}, strReadFallback
	case strArgGlobal:
		// Only the plain cached value of the global binding: a
		// getter or a lexical binding falls back, so the original
		// load runs any user code in its original position.
		if v, ok := a.glob.readCached(vm); ok {
			return v, strReadOK
		}
		return Value{}, strReadFallback
	case strArgSlotBinConst:
		return a.readSlotBinConst(vm)
	}
	return Value{}, strReadFallback
}

// maxExactInt bounds the int operands of strArgSlotBinConst so that
// both operands and their sum or difference (at most 2^53 in
// magnitude) are exactly representable in float64.
const maxExactInt = 1 << 52

// readSlotBinConst evaluates `slot - c` or `slot + c` without the
// stack. Only the cases where float64 arithmetic produces exactly what
// _sub/_add would are handled: a float slot with a numeric constant,
// or an int slot with an int constant, both within ±2^52. Everything
// else (strings, BigInts, objects, undefined, large ints) falls back
// so the original instructions perform the coercion or the throw.
func (a *strCallArg) readSlotBinConst(vm *vm) (Value, int) {
	x := tmpValue(vm.numSlot(uint32(a.idx)))
	var xf, cf float64
	if f, ok := asFloat(x); ok {
		c, ok := numericFloat(a.v)
		if !ok {
			return Value{}, strReadFallback
		}
		xf, cf = f, c
	} else if i, ok := asInt(x); ok {
		c, ok := asInt(a.v)
		if !ok || i > maxExactInt || i < -maxExactInt || c > maxExactInt || c < -maxExactInt {
			return Value{}, strReadFallback
		}
		xf, cf = float64(i), float64(c)
	} else {
		return Value{}, strReadFallback
	}
	if a.sub {
		return floatToValue(xf - cf), strReadOK
	}
	return floatToValue(xf + cf), strReadOK
}

// absorbSlotBinConst matches `loadSlotBoxed; loadVal; _sub|_add` at
// code[j] and reduces it to one strArgSlotBinConst argument spanning
// three code slots.
func absorbSlotBinConst(code []instruction, j int) (strCallArg, bool) {
	if j+2 >= len(code) {
		return strCallArg{}, false
	}
	slot, ok := code[j].(loadSlotBoxed)
	if !ok {
		return strCallArg{}, false
	}
	c, ok := code[j+1].(loadVal)
	if !ok {
		return strCallArg{}, false
	}
	var isSub bool
	if _, ok := code[j+2].(_sub); ok {
		isSub = true
	} else if _, ok := code[j+2].(_add); !ok {
		return strCallArg{}, false
	}
	return strCallArg{kind: strArgSlotBinConst, idx: int32(slot.abs), v: c.v, sub: isSub}, true
}

type stackStrCall struct {
	orig instruction  // the replaced first instruction (stackCallee or a local load)
	recv strCallArg   // receiver reader mirroring the head load
	get  *getPropCallee
	args []strCallArg
	argc int
	// numTmp is the fused tmp of an absorbed callNum, or -1 for a
	// plain call.
	numTmp int32
	// span is the number of code slots from the head instruction
	// through the call instruction, inclusive.
	span int
	// memo memoises the last callee object that a runtime's method
	// table resolved at this call site, so the steady state is a
	// pointer comparison instead of a map lookup. Identity is exact:
	// a different callee object re-resolves through the table. A
	// Program may be shared between Runtimes and goroutines, so the
	// memo is only accessed atomically and a strCallMemo is never
	// modified after publication; keeping the object and its kind in
	// one entry also means the pair can never be observed torn, with
	// one callee's identity paired with another callee's kind.
	memo atomic.Pointer[strCallMemo]
	// spec is the method kind this call site is specialised for,
	// derived at fuse time from the property name (Issue #158). The
	// specialised body runs only when the callee resolved at run
	// time has exactly this kind; a swapped standard method (say
	// charCodeAt replaced by charAt) resolves to a different kind
	// and the generic fused path runs it instead. strMethodNone
	// disables the specialisation. Set once at fuse time and never
	// mutated, so sharing a Program between goroutines is safe.
	spec strMethodKind
}

// strSpecNameKinds maps property names to the method kinds that
// have a specialised body in execSpec (Issue #158). A name absent
// here keeps the generic fused path.
var strSpecNameKinds = map[unistring.String]strMethodKind{
	"charCodeAt": strMethodCharCodeAt,
	"startsWith": strMethodStartsWith,
	"endsWith":   strMethodEndsWith,
	"slice":      strMethodSlice,
	"substring":  strMethodSubstring,
	"trim":       strMethodTrim,
	"trimStart":  strMethodTrimStart,
	"trimEnd":    strMethodTrimEnd,
	"trimLeft":   strMethodTrimStart,
	"trimRight":  strMethodTrimEnd,
}

// Outcomes of the specialised path in execSpec.
const (
	specDone = iota
	specDeclined // nothing observable happened; run the generic fused path
	specThrew    // a TDZ throw was started; return without touching anything
)

// execSpec attempts the specialised body for s.spec. It mirrors the
// generic fused path's safety discipline exactly: the receiver and
// every absorbed argument are read in order (a TDZ read starts its
// throw and aborts, a non-pure read declines), the callee is
// resolved through the same string IC and must resolve to exactly
// the specialised kind, and only then does the body run. Declining
// is always safe because the reads are pure: the generic path
// re-reads everything itself.
func (s *stackStrCall) execSpec(vm *vm) int {
	recv, st := s.recv.read(vm)
	if st == strReadThrew {
		return specThrew
	}
	if st != strReadOK {
		return specDeclined
	}
	str, isStr := asString(recv)
	if !isStr {
		return specDeclined
	}
	callee, ok := s.get.loadStrPrim(recv, vm.r)
	if !ok {
		return specDeclined
	}
	kind, ok := s.methodKind(vm.r, callee)
	if !ok || kind != s.spec {
		return specDeclined
	}
	var argv [4]Value
	for i := range s.args {
		v, st := s.args[i].read(vm)
		if st == strReadThrew {
			return specThrew
		}
		if st != strReadOK {
			return specDeclined
		}
		argv[i] = v
	}
	args := argv[:s.argc]
	var res Value
	switch kind {
	case strMethodCharCodeAt:
		pos, ok := strPosArg(strMethodArg(args, 0))
		if !ok {
			return specDeclined
		}
		if pos < 0 || pos >= int64(str.Length()) {
			res = _NaN
		} else {
			res = intToValue(int64(str.CharAt(toIntStrict(pos)) & 0xFFFF))
		}
	case strMethodStartsWith, strMethodEndsWith:
		r, ok := s.specStartsEnds(recv, str, args, kind == strMethodStartsWith)
		if !ok {
			return specDeclined
		}
		res = r
	case strMethodSlice, strMethodSubstring:
		r, ok := specSliceSubstring(str, args, kind == strMethodSubstring)
		if !ok {
			return specDeclined
		}
		res = r
	case strMethodTrim, strMethodTrimStart, strMethodTrimEnd:
		r, ok := specTrim(recv, kind)
		if !ok {
			return specDeclined
		}
		res = r
	default:
		return specDeclined
	}
	vm.push(res)
	vm.pc += s.span
	if s.numTmp >= 0 {
		vm.numCapture = 0
	}
	return specDone
}

// specSliceSubstring is the specialised slice/substring body: the
// same position conversions and clamping as the generic body in
// callStringMethod, with the argument gates unchanged (positions
// must be side-effect-free numbers or undefined).
func specSliceSubstring(str String, args []Value, substring bool) (Value, bool) {
	l := int64(str.Length())
	start, ok := strPosArg(strMethodArg(args, 0))
	if !ok {
		return Value{}, false
	}
	var end int64
	if arg1 := strMethodArg(args, 1); !isUndefinedValue(arg1) {
		e, ok := strPosArg(arg1)
		if !ok {
			return Value{}, false
		}
		end = e
	} else {
		end = l
	}
	if substring {
		if start < 0 {
			start = 0
		} else if start > l {
			start = l
		}
		if end < 0 {
			end = 0
		} else if end > l {
			end = l
		}
		if start > end {
			start, end = end, start
		}
		return valStr(str.Substring(toIntStrict(start), toIntStrict(end))), true
	}
	if start < 0 {
		start += l
		if start < 0 {
			start = 0
		}
	} else if start > l {
		start = l
	}
	if end < 0 {
		end += l
		if end < 0 {
			end = 0
		}
	} else if end > l {
		end = l
	}
	if end > start {
		return valStr(str.Substring(toIntStrict(start), toIntStrict(end))), true
	}
	return valStr(stringEmpty), true
}

// specTrim is the specialised trim/trimStart/trimEnd body for flat
// ASCII receivers: the same byte scan as the ASCII path of
// trimString (the ASCII whitespace bytes are exact there because
// the remaining WhitespaceChars entries are non-ASCII code points,
// which a flat ASCII string cannot contain). Any other receiver
// representation declines to the generic path, which handles
// Unicode strings and ropes through devirtualizeString.
func specTrim(recv Value, kind strMethodKind) (Value, bool) {
	if recv.kind() != kindASCII {
		return Value{}, false
	}
	str := string(asASCIIPayload(recv))
	if kind != strMethodTrimEnd {
		i := 0
		for i < len(str) && isASCIIWhitespace(str[i]) {
			i++
		}
		str = str[i:]
	}
	if kind != strMethodTrimStart {
		j := len(str)
		for j > 0 && isASCIIWhitespace(str[j-1]) {
			j--
		}
		str = str[:j]
	}
	return valStr(strASCII(asciiString(str))), true
}

// specStartsEnds is the specialised startsWith/endsWith body. The
// argument gates are the same as in callStringMethod (the search
// value must already be a string, the position a side-effect-free
// number or undefined); anything else declines. When both strings
// are flat ASCII the comparison runs on the raw payloads, which is
// exact because ASCII bytes are their own code units; otherwise it
// falls back to the code-unit loop of the generic body.
func (s *stackStrCall) specStartsEnds(recv Value, str String, args []Value, start bool) (Value, bool) {
	searchVal := strMethodArg(args, 0)
	search, ok := asString(searchVal)
	if !ok {
		return Value{}, false
	}
	l := int64(str.Length())
	var pos int64
	posGiven := false
	if posArg := strMethodArg(args, 1); !isUndefinedValue(posArg) {
		p, ok := strPosArg(posArg)
		if !ok {
			return Value{}, false
		}
		pos, posGiven = p, true
	}
	if start {
		startPos := int64(0)
		if posGiven {
			startPos = min(max(pos, 0), l)
		}
		from := toIntStrict(startPos)
		if recv.kind() == kindASCII && searchVal.kind() == kindASCII {
			rp := asASCIIPayload(recv)
			sp := asASCIIPayload(searchVal)
			if from+len(sp) > len(rp) {
				return valueFalse, true
			}
			return valBool(string(rp[from:from+len(sp)]) == string(sp)), true
		}
		searchLength := search.Length()
		if int64(searchLength+from) > l {
			return valueFalse, true
		}
		for i := 0; i < searchLength; i++ {
			if str.CharAt(from+i) != search.CharAt(i) {
				return valueFalse, true
			}
		}
		return valueTrue, true
	}
	endPos := l
	if posGiven {
		endPos = min(max(pos, 0), l)
	}
	end := toIntStrict(endPos)
	if recv.kind() == kindASCII && searchVal.kind() == kindASCII {
		rp := asASCIIPayload(recv)
		sp := asASCIIPayload(searchVal)
		from := end - len(sp)
		if from < 0 {
			return valueFalse, true
		}
		return valBool(string(rp[from:end]) == string(sp)), true
	}
	searchLength := search.Length()
	from := end - searchLength
	if from < 0 {
		return valueFalse, true
	}
	for i := 0; i < searchLength; i++ {
		if str.CharAt(from+i) != search.CharAt(i) {
			return valueFalse, true
		}
	}
	return valueTrue, true
}

// strCallMemo is an immutable memoised resolution of one callee
// object to its fast-path method kind.
type strCallMemo struct {
	obj  *Object
	kind strMethodKind
}

// methodKind resolves a callee to its fast-path method kind,
// memoising the last hit in the instruction.
func (s *stackStrCall) methodKind(r *Runtime, callee Value) (strMethodKind, bool) {
	obj, ok := asObject(callee)
	if !ok {
		return strMethodNone, false
	}
	if m := s.memo.Load(); m != nil && m.obj == obj {
		return m.kind, true
	}
	kind, ok := r.strMethodKindOf(callee)
	if ok {
		s.memo.Store(&strCallMemo{obj: obj, kind: kind})
	}
	return kind, ok
}

func (s *stackStrCall) exec(vm *vm) {
	if s.spec != strMethodNone {
		if st := s.execSpec(vm); st != specDeclined {
			return
		}
	}
	recv, st := s.recv.read(vm)
	if st == strReadThrew {
		return
	}
	if st == strReadOK {
		if _, isStr := asString(recv); isStr {
			if callee, ok := s.get.loadStrPrim(recv, vm.r); ok {
				if kind, ok := s.methodKind(vm.r, callee); ok {
					var argv [4]Value
					handled := true
					for i := range s.args {
						v, st := s.args[i].read(vm)
						if st == strReadThrew {
							return
						}
						if st != strReadOK {
							handled = false
							break
						}
						argv[i] = v
					}
					if handled {
						if res, done := vm.r.callStringMethod(kind, recv, argv[:s.argc]); done {
							vm.push(res)
							vm.pc += s.span
							if s.numTmp >= 0 {
								// The result stays on the stack for
								// the absorbed _toNum, exactly as
								// with callNum when the callee
								// completes synchronously; _toNum
								// performs the capture and advances
								// pc past itself. numCapture is
								// cleared like callNum clears it.
								vm.numCapture = 0
							}
							return
						}
					}
				}
			}
		}
	}
	s.orig.exec(vm)
}

// absorbStrCallArg reduces one instruction to pure argument reads,
// or reports false when the instruction is not an absorbable load.
// Most loads yield one argument in one code slot; a loadStackPair
// yields two arguments over two slots, and a regBin spans its own
// slot plus the slots of the original instructions it replaced.
func absorbStrCallArg(ins instruction) (out []strCallArg, slots int, ok bool) {
	switch a := ins.(type) {
	case loadStack:
		return []strCallArg{{kind: strArgStack, idx: int32(a)}}, 1, true
	case loadStackLex:
		return []strCallArg{{kind: strArgLocal, idx: int32(a), local: int32(localStackLex)}}, 1, true
	case loadStack1:
		return []strCallArg{{kind: strArgLocal, idx: int32(a), local: int32(localStack1)}}, 1, true
	case loadStack1Lex:
		return []strCallArg{{kind: strArgLocal, idx: int32(a), local: int32(localStack1Lex)}}, 1, true
	case loadStash:
		return []strCallArg{{kind: strArgLocal, idx: int32(a), local: int32(localStash)}}, 1, true
	case loadStashLex:
		return []strCallArg{{kind: strArgLocal, idx: int32(a), local: int32(localStashLex)}}, 1, true
	case loadVal:
		return []strCallArg{{kind: strArgConst, v: a.v}}, 1, true
	case loadSlotBoxed:
		return []strCallArg{{kind: strArgNumSlot, idx: int32(a.abs)}}, 1, true
	case loadStackPair:
		return []strCallArg{
			{kind: strArgStack, idx: int32(a.a)},
			{kind: strArgStack, idx: int32(a.b)},
		}, 2, true
	case *regBin:
		if a.store {
			return nil, 0, false
		}
		return []strCallArg{{kind: strArgRegBin, bin: a}}, 1 + int(a.skip), true
	case *getElemLocal:
		return []strCallArg{{kind: strArgElem, elem: a}}, 1, true
	case *loadGlobalCached:
		return []strCallArg{{kind: strArgGlobal, glob: a}}, 1, true
	}
	return nil, 0, false
}

// fuseStackStrCallAt tries to fuse the sequence starting at code[i].
func fuseStackStrCallAt(code []instruction, i int) {
	var head instruction
	var recv strCallArg
	var get *getPropCallee
	if i+1 >= len(code) {
		return
	}
	switch h := code[i].(type) {
	case stackCallee:
		g, ok := code[i+1].(*getPropCallee)
		if !ok || g != h.get {
			return
		}
		head, get = h, g
		recv = strCallArg{kind: strArgStack, idx: int32(h.recv)}
	case loadStackLex, loadStack1, loadStack1Lex, loadStash, loadStashLex:
		g, ok := code[i+1].(*getPropCallee)
		if !ok {
			return
		}
		r, _, ok := absorbStrCallArg(h)
		if !ok || len(r) != 1 {
			return
		}
		head, get, recv = h, g, r[0]
	case *getElemLocal:
		g, ok := code[i+1].(*getPropCallee)
		if !ok {
			return
		}
		head, get = h, g
		recv = strCallArg{kind: strArgElem, elem: h}
	default:
		return
	}
	if !strMethodNameSet[get.name] {
		return
	}
	j := i + 2
	var args []strCallArg
	for j < len(code) && len(args) < 4 {
		a, slots, ok := absorbStrCallArg(code[j])
		if !ok || len(args)+len(a) > 4 {
			break
		}
		args = append(args, a...)
		j += slots
	}
	if j >= len(code) {
		return
	}
	numTmp := int32(-1)
	switch c := code[j].(type) {
	case call:
		if int(c) != len(args) {
			return
		}
	case callNum:
		if int(c.numargs) != len(args) {
			return
		}
		numTmp = int32(c.tmp)
	default:
		return
	}
	code[i] = &stackStrCall{
		orig:   head,
		recv:   recv,
		get:    get,
		args:   args,
		argc:   len(args),
		numTmp: numTmp,
		span:   j - i + 1,
		spec:   strSpecNameKinds[get.name],
	}
}

// concatChain3 is a fused `a + b + c` for the frequent string
// concatenation chain shape (Issue #150): two _add instructions with
// one pure load between them. When all three operands are flat ASCII
// strings at run time, the result is built with a single allocation
// instead of an intermediate string plus a second concatenation.
// Anything else replays the original first _add and lets the rest of
// the original sequence run.
type concatChain3 struct {
	mid  strCallArg
	orig _add
	span int32
}

func (c *concatChain3) exec(vm *vm) {
	// Inspect the two stacked operands first: they are already
	// computed, so this is free, and when either is not a flat ASCII
	// string (the numeric chains this shape also matches) the
	// original _add runs with its original evaluation order intact.
	// Only when both are ASCII strings — where the first _add is a
	// pure concatenation that cannot run user code — is the middle
	// load read ahead of it.
	x := vm.stack[vm.sp-2]
	y := vm.stack[vm.sp-1]
	if x.kind() != kindASCII || y.kind() != kindASCII {
		c.orig.exec(vm)
		return
	}
	z, st := c.mid.read(vm)
	if st == strReadThrew {
		return
	}
	if st != strReadOK || z.kind() != kindASCII {
		c.orig.exec(vm)
		return
	}
	xs, ys, zs := asASCIIPayload(x), asASCIIPayload(y), asASCIIPayload(z)
	total := len(xs) + len(ys) + len(zs)
	if total < 0 || uint64(total) >= uint64(1)<<31 {
		c.orig.exec(vm)
		return
	}
	vm.stack[vm.sp-2] = valStr(strASCII(asciiString(string(xs) + string(ys) + string(zs))))
	vm.sp--
	vm.pc += int(c.span)
}

// fuseConcatChainAt rewrites code[i] when it starts the shape
// [_add][pure load][_add]. A jump into the middle lands on original
// instructions and stays correct, exactly as in fuseStackStrCallAt.
func fuseConcatChainAt(code []instruction, i int) {
	if _, ok := code[i].(_add); !ok {
		return
	}
	mid, slots, ok := absorbStrCallArg(code[i+1])
	if !ok || len(mid) != 1 {
		return
	}
	// Fuse only when the third operand is a string literal. The
	// shape also matches numeric chains (a + b + c on numbers),
	// which are far more common in numeric code; fusing those would
	// put an extra dispatch in front of every numeric add for no
	// benefit. A literal third operand is the classic
	// prefix + value + "suffix" string shape.
	if mid[0].kind != strArgConst || mid[0].v.kind() != kindASCII {
		return
	}
	j := i + 1 + slots
	if j >= len(code) {
		return
	}
	if _, ok := code[j].(_add); !ok {
		return
	}
	code[i] = &concatChain3{mid: mid[0], span: int32(j - i + 1)}
}

// fuseStackStrCalls runs over finalised code, after
// fuseStackConsumers has formed the stackCallee heads.
func (p *Program) fuseStackStrCalls() {
	if !enableStackStrCall {
		return
	}
	code := p.code
	for i := 0; i+1 < len(code); i++ {
		fuseStackStrCallAt(code, i)
		if i+2 < len(code) {
			fuseConcatChainAt(code, i)
		}
	}
}
