package jswani

import (
	"reflect"
	"testing"
)

func TestStackCmpFalse(t *testing.T) {
	r := New()
	obj, err := r.RunString(`({valueOf(){return 2}})`)
	if err != nil {
		t.Fatal(err)
	}
	vals := []Value{valInt(1), valInt(2), _NaN, _negativeZero, _undefined, obj, r.ToValue("2")}
	for _, cmp := range []instruction{op_lt, op_lte, op_gt, op_gte, op_strict_eq, op_strict_neq} {
		p := Program{code: []instruction{cmp, jneP(6)}}
		p.fuseStackConsumers()
		if _, ok := p.code[0].(*stackCmpFalse); !ok || p.code[1] != jneP(6) {
			t.Fatalf("bad pair for %T", cmp)
		}
		for _, a := range vals {
			for _, b := range vals {
				run := func(ins instruction) int {
					m := vm{r: r, stack: valueStack{a, b}, sp: 2}
					ins.exec(&m)
					if m.pc == 1 {
						p.code[1].exec(&m)
					}
					if m.sp != 0 {
						t.Fatal("unbalanced comparison")
					}
					return m.pc
				}
				if run(cmp) != run(p.code[0]) {
					t.Fatalf("branch mismatch for %T: %v %v", cmp, a, b)
				}
			}
		}
	}
}

func TestNumericRightOperand(t *testing.T) {
	for _, first := range []instruction{
		loadVal{v: valInt(2)},
		captureNum{inner: loadStack(1), tmp: 1},
		captureNum{inner: loadStack1(1), tmp: 1},
		captureNum{inner: loadStackLex(1), tmp: 1},
		captureNum{inner: loadStack1Lex(1), tmp: 1},
		captureNum{inner: loadStash(1 << 24), tmp: 1},
		captureNum{inner: loadStashLex(1 << 24), tmp: 1},
	} {
		for _, op := range []instruction{_nAdd{0}, _nSub{0}, _nMul{0}, _nDiv{0}} {
			code := []instruction{first, _toNum{idx: 1}, op}
			specialiseNumeric(code)
			if _, constant := first.(loadVal); constant {
				if _, ok := code[0].(*constBinary); !ok {
					t.Fatalf("constant fusion missed %T", op)
				}
			} else if _, ok := code[0].(captureBinary); !ok {
				t.Fatalf("capture fusion missed %T", op)
			}
			run := func(ins instruction) *vm {
				m := &vm{
					r: New(), stack: valueStack{_undefined, valInt(2)}, sp: 2,
					stash:    &stash{outer: &stash{values: []Value{valInt(3)}}},
					fusedTmp: []Value{valFloatRaw(7)},
				}
				ins.exec(m)
				for m.pc < 3 {
					code[m.pc].exec(m)
				}
				return m
			}
			a, b := run(first), run(code[0])
			if b.pc != 3 || b.sp != a.sp || len(b.stack) != 2 || !reflect.DeepEqual(numSpecDescribe(a.fusedTmp), numSpecDescribe(b.fusedTmp)) {
				t.Fatalf("different temporary or stack state for %T %T", first, op)
			}
		}
	}
}

func TestCachedArithmeticStore(t *testing.T) {
	src := `(function(){
        function change(o,x,y){o.v=x+y; o.v=x-y}
        var a={v:0}, log=[];
        change(a,2,1);change(a,7,2);
        log.push(a.v);
        Object.defineProperty(a,"v",{set(v){log.push(v)}});
        change(a,9,3);
        change(a,"4",2);
        try {change(a,{valueOf(){throw 99}},1)}catch(e){log.push(e)}
        return log.join(",");
    })()`
	p := MustCompile("store.js", src, false)
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*arithSetProp); ok {
				n++
			}
		}
	})
	if n < 2 {
		t.Fatalf("only %d fused stores", n)
	}
	v, err := New().RunProgram(p)
	if err != nil || v.String() != "5,12,6,42,2,99" {
		t.Fatalf("%v, %v", v, err)
	}
}

func TestNativeNumericReentry(t *testing.T) {
	r := New()
	if err := r.Set("nested", func(call FunctionCall) Value {
		v, err := r.RunString(`(function(a,b){var z=a*b+1;return z*z+3})(2,3)`)
		if err != nil {
			panic(err)
		}
		return v
	}); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`(function(a,b){return (a*b+1)*nested()+a*b})(4,5)`)
	if err != nil || v.ToInteger() != 1112 {
		t.Fatalf("%v, %v", v, err)
	}
}

func TestNumericRightOperandMismatch(t *testing.T) {
	code := []instruction{captureNum{inner: loadStack(1), tmp: 1}, _toNum{idx: 1}, _nAdd{idx: 1}}
	specialiseNumeric(code)
	if _, ok := code[0].(captureLocal); !ok {
		t.Fatal("unrelated arithmetic was absorbed")
	}
	m := &vm{stack: valueStack{_undefined, valInt(8)}, sp: 2}
	code[0].exec(m)
	if m.pc != 2 || m.sp != 2 || len(m.stack) != 2 || tmpValue(m.fusedTmp[1]).ToInteger() != 8 {
		t.Fatal("incorrect direct load")
	}
}
