package jswani

// Direct evaluation of standard Math methods (Issue #180, C1).
//
// A call whose callee resolves to one of the standard Math method
// objects of this Runtime can run the method body directly when every
// argument converts to a number without running user code: the
// generic path spends most of its time on the callee load, the call
// instruction and the FunctionCall plumbing, while the bodies are a
// few nanoseconds of math. The identity table below maps each
// standard method object to its kind; a call whose resolved callee is
// not in the table (replaced, deleted, user-defined, a getter, ...)
// never reaches this code and takes the generic path unchanged. The
// direct bodies mirror the math_* builtins statement for statement,
// restricted to argument kinds whose ToFloat is pure (numbers,
// booleans, null, undefined and strings); anything else reports
// not-handled and the caller falls back to the generic call, which
// performs the full conversions in the original order.

import (
	"math"

	"github.com/kujirahand/jswani-go/unistring"
)

type mathFuncKind uint8

const (
	mathFuncNone mathFuncKind = iota
	mathFuncAbs
	mathFuncAcos
	mathFuncAcosh
	mathFuncAsin
	mathFuncAsinh
	mathFuncAtan
	mathFuncAtanh
	mathFuncAtan2
	mathFuncCbrt
	mathFuncCeil
	mathFuncCos
	mathFuncCosh
	mathFuncExp
	mathFuncExpm1
	mathFuncFloor
	mathFuncFround
	mathFuncLog
	mathFuncLog1p
	mathFuncLog10
	mathFuncLog2
	mathFuncMax
	mathFuncMin
	mathFuncPow
	mathFuncRound
	mathFuncSign
	mathFuncSin
	mathFuncSinh
	mathFuncSqrt
	mathFuncTan
	mathFuncTanh
	mathFuncTrunc
)

var mathFuncNameKinds = []struct {
	name unistring.String
	kind mathFuncKind
}{
	{unistring.String("abs"), mathFuncAbs},
	{unistring.String("acos"), mathFuncAcos},
	{unistring.String("acosh"), mathFuncAcosh},
	{unistring.String("asin"), mathFuncAsin},
	{unistring.String("asinh"), mathFuncAsinh},
	{unistring.String("atan"), mathFuncAtan},
	{unistring.String("atanh"), mathFuncAtanh},
	{unistring.String("atan2"), mathFuncAtan2},
	{unistring.String("cbrt"), mathFuncCbrt},
	{unistring.String("ceil"), mathFuncCeil},
	{unistring.String("cos"), mathFuncCos},
	{unistring.String("cosh"), mathFuncCosh},
	{unistring.String("exp"), mathFuncExp},
	{unistring.String("expm1"), mathFuncExpm1},
	{unistring.String("floor"), mathFuncFloor},
	{unistring.String("fround"), mathFuncFround},
	{unistring.String("log"), mathFuncLog},
	{unistring.String("log1p"), mathFuncLog1p},
	{unistring.String("log10"), mathFuncLog10},
	{unistring.String("log2"), mathFuncLog2},
	{unistring.String("max"), mathFuncMax},
	{unistring.String("min"), mathFuncMin},
	{unistring.String("pow"), mathFuncPow},
	{unistring.String("round"), mathFuncRound},
	{unistring.String("sign"), mathFuncSign},
	{unistring.String("sin"), mathFuncSin},
	{unistring.String("sinh"), mathFuncSinh},
	{unistring.String("sqrt"), mathFuncSqrt},
	{unistring.String("tan"), mathFuncTan},
	{unistring.String("tanh"), mathFuncTanh},
	{unistring.String("trunc"), mathFuncTrunc},
}

var mathFuncNameSet = func() map[unistring.String]bool {
	m := make(map[unistring.String]bool, len(mathFuncNameKinds))
	for _, e := range mathFuncNameKinds {
		m[e.name] = true
	}
	return m
}()

var mathFuncKindByName = func() map[unistring.String]mathFuncKind {
	m := make(map[unistring.String]mathFuncKind, len(mathFuncNameKinds))
	for _, e := range mathFuncNameKinds {
		m[e.name] = e.kind
	}
	return m
}()

// mathMethodKindOf reports whether the callee of a Math.<name> call
// is one of this Runtime's standard Math method objects, and if so
// which method it is. The identity table is filled lazily, one
// method at a time (see captureMathMethod): building it eagerly
// would materialise every Math method the first time the Math
// object is created, even for programs that call only one of them
// (or none).
func (r *Runtime) mathMethodKindOf(name unistring.String, callee Value) (mathFuncKind, bool) {
	obj, ok := asObject(callee)
	if !ok {
		return mathFuncNone, false
	}
	if kind, ok := r.mathMethodTable[obj]; ok {
		return kind, true
	}
	if r.captureMathMethod(name, obj) {
		return r.mathMethodTable[obj], true
	}
	return mathFuncNone, false
}

// captureMathMethod records obj as the standard method for name if
// it provably is the value the Math object was created with. That is
// provable only while the Math object is still in its templated,
// never-written state: propGen counts every own-property assignment,
// definition and deletion, so propGen == 0 means the value stored
// under name is exactly the object the template factory created. The
// check itself never materialises anything: if the property has not
// been read yet, capture simply fails and a later call retries. Once
// user code has written to the Math object, a value read from it can
// no longer be told apart from a replacement, so no new entries are
// captured; entries captured earlier stay valid because they are
// keyed on the object itself, not on the property (assigning
// Math.sqrt = Math.abs keeps resolving the abs object to its own
// kind, exactly like the generic path would call it).
func (r *Runtime) captureMathMethod(name unistring.String, obj *Object) bool {
	kind, ok := mathFuncKindByName[name]
	if !ok {
		return false
	}
	mathObj := r.global.Math
	if mathObj == nil {
		return false
	}
	o, ok := mathObj.self.(*templatedObject)
	if !ok || o.tmpl != getMathTemplate() || o.propGen != 0 {
		return false
	}
	v, exists := o.ownGet(name)
	if !exists {
		return false
	}
	// Template factories store methods as property values; unwrap
	// to the function object itself, declining anything accessor-like.
	if p, ok := asProp(v); ok {
		if p.getterFunc != nil || p.accessor {
			return false
		}
		v = nilSafe(p.value)
	}
	stored, ok := asObject(v)
	if !ok || stored != obj {
		return false
	}
	if r.mathMethodTable == nil {
		r.mathMethodTable = make(map[*Object]mathFuncKind, 8)
	}
	r.mathMethodTable[obj] = kind
	return true
}

func mathPureKind(v Value) bool {
	switch v.kind() {
	case kindInt, kindFloat, kindBool, kindNull, kindUndefined,
		kindASCII, kindUnicode, kindConcat, kindImported:
		return true
	default:
		return false
	}
}

func mathFloatArg(v Value) (float64, bool) {
	if mathPureKind(v) {
		return v.ToFloat(), true
	}
	return 0, false
}

func evalMathPure(kind mathFuncKind, args []Value) (Value, bool) {
	switch kind {
	case mathFuncAtan2:
		y, ok := mathFloatArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		x, ok := mathFloatArg(strMethodArg(args, 1))
		if !ok {
			return Value{}, false
		}
		return floatToValue(math.Atan2(y, x)), true

	case mathFuncMax:
		// Every argument is converted before the NaN shortcut: the
		// generic builtin coerces all arguments even when an early
		// one is NaN, so an impure argument anywhere in the list
		// must decline the direct evaluation, not be skipped by a
		// NaN that precedes it. Pure conversions are unobservable,
		// so converting all of them first changes nothing else.
		result := math.Inf(-1)
		nan := false
		for _, arg := range args {
			n, ok := mathFloatArg(arg)
			if !ok {
				return Value{}, false
			}
			if math.IsNaN(n) {
				nan = true
				continue
			}
			result = math.Max(result, n)
		}
		if nan {
			return _NaN, true
		}
		return floatToValue(result), true

	case mathFuncMin:
		result := math.Inf(1)
		nan := false
		for _, arg := range args {
			n, ok := mathFloatArg(arg)
			if !ok {
				return Value{}, false
			}
			if math.IsNaN(n) {
				nan = true
				continue
			}
			result = math.Min(result, n)
		}
		if nan {
			return _NaN, true
		}
		return floatToValue(result), true

	case mathFuncPow:
		x := strMethodArg(args, 0)
		y := strMethodArg(args, 1)
		if !mathPureKind(x) || !mathPureKind(y) {
			return Value{}, false
		}
		return pow(x, y), true

	case mathFuncRound:
		f, ok := mathFloatArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		if math.IsNaN(f) {
			return _NaN, true
		}
		if f == 0 && math.Signbit(f) {
			return _negativeZero, true
		}
		t := math.Trunc(f)
		if f >= 0 {
			if f-t >= 0.5 {
				return floatToValue(t + 1), true
			}
		} else if t-f > 0.5 {
			return floatToValue(t - 1), true
		}
		return floatToValue(t), true

	case mathFuncSign:
		num, ok := mathFloatArg(strMethodArg(args, 0))
		if !ok {
			return Value{}, false
		}
		if math.IsNaN(num) {
			return _NaN, true
		}
		if num == 0 {
			if math.Signbit(num) {
				return _negativeZero, true
			}
			return _positiveZero, true
		}
		if num > 0 {
			return intToValue(1), true
		}
		return intToValue(-1), true

	case mathFuncTrunc:
		arg := strMethodArg(args, 0)
		if _, ok := asInt(arg); ok {
			return arg, true
		}
		f, ok := mathFloatArg(arg)
		if !ok {
			return Value{}, false
		}
		return floatToValue(math.Trunc(f)), true
	}

	f, ok := mathFloatArg(strMethodArg(args, 0))
	if !ok {
		return Value{}, false
	}

	switch kind {
	case mathFuncAbs:
		return floatToValue(math.Abs(f)), true
	case mathFuncAcos:
		return floatToValue(math.Acos(f)), true
	case mathFuncAcosh:
		return floatToValue(math.Acosh(f)), true
	case mathFuncAsin:
		return floatToValue(math.Asin(f)), true
	case mathFuncAsinh:
		return floatToValue(math.Asinh(f)), true
	case mathFuncAtan:
		return floatToValue(math.Atan(f)), true
	case mathFuncAtanh:
		return floatToValue(math.Atanh(f)), true
	case mathFuncCbrt:
		return floatToValue(math.Cbrt(f)), true
	case mathFuncCeil:
		return floatToValue(math.Ceil(f)), true
	case mathFuncCos:
		return floatToValue(math.Cos(f)), true
	case mathFuncCosh:
		return floatToValue(math.Cosh(f)), true
	case mathFuncExp:
		return floatToValue(math.Exp(f)), true
	case mathFuncExpm1:
		return floatToValue(math.Expm1(f)), true
	case mathFuncFloor:
		return floatToValue(math.Floor(f)), true
	case mathFuncFround:
		return floatToValue(float64(float32(f))), true
	case mathFuncLog:
		return floatToValue(math.Log(f)), true
	case mathFuncLog1p:
		return floatToValue(math.Log1p(f)), true
	case mathFuncLog10:
		return floatToValue(math.Log10(f)), true
	case mathFuncLog2:
		return floatToValue(math.Log2(f)), true
	case mathFuncSin:
		return floatToValue(math.Sin(f)), true
	case mathFuncSinh:
		return floatToValue(math.Sinh(f)), true
	case mathFuncSqrt:
		return floatToValue(math.Sqrt(f)), true
	case mathFuncTan:
		return floatToValue(math.Tan(f)), true
	case mathFuncTanh:
		return floatToValue(math.Tanh(f)), true
	default:
		return Value{}, false
	}
}
