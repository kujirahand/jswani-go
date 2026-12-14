package jswani

// This handwritten P0 is deliberately test-only. It assumes numeric registers,
// plain arrays and no user callbacks; it is not a JavaScript compiler.
import (
	"math"
	"os"
	"testing"
)

type p0Frame struct {
	values [64]Value
	floats [64]float64
	raw    bool
	array  Value
}

func (f *p0Frame) get(i int) float64 {
	if f.raw {
		return f.floats[i]
	}
	v, ok := numericFloat(f.values[i])
	if !ok {
		panic("P0 requires Number operands")
	}
	return v
}
func (f *p0Frame) put(i int, v float64) {
	if f.raw {
		f.floats[i] = v
	} else {
		f.values[i] = valFloatRaw(v)
	}
}

// Every instruction returns to the ordinary vm.run dispatch and interrupt check.
// Registers are preallocated; there is no fusedTmp generation/epoch machinery.
// Opcodes n/w/r allocate/write/read a JS Array; l/L increment and branch on </<=.
type p0Op struct {
	f                 *p0Frame
	op                byte
	dst, a, b, target int
}

// The raw class accesses float registers directly, without per-operand Value
// guards or dynamic checks of the register class. Array operations are shared.
type p0RawOp struct{ *p0Op }

func (p *p0RawOp) exec(v *vm) {
	r := &p.f.floats
	switch p.op {
	case '=':
		r[p.dst] = r[p.a]
	case '+':
		r[p.dst] = r[p.a] + r[p.b]
	case '-':
		r[p.dst] = r[p.a] - r[p.b]
	case '*':
		r[p.dst] = r[p.a] * r[p.b]
	case '/':
		r[p.dst] = r[p.a] / r[p.b]
	case '%':
		r[p.dst] = math.Mod(r[p.a], r[p.b])
	case '<':
		if r[p.a] < r[p.b] {
			v.pc = p.target
			return
		}
	case '>':
		if r[p.a] > r[p.b] {
			v.pc = p.target
			return
		}
	case '!':
		if r[p.a] != r[p.b] {
			v.pc = p.target
			return
		}
	case 'j':
		v.pc = p.target
		return
	case 'l', 'L':
		r[p.dst] += r[p.a]
		if (p.op == 'l' && r[p.dst] < r[p.b]) || (p.op == 'L' && r[p.dst] <= r[p.b]) {
			v.pc = p.target
			return
		}
	default:
		p.p0Op.exec(v)
		return
	}
	v.pc++
}

func (p *p0Op) exec(v *vm) {
	f := p.f
	switch p.op {
	case '=':
		f.put(p.dst, f.get(p.a))
	case '+':
		f.put(p.dst, f.get(p.a)+f.get(p.b))
	case '-':
		f.put(p.dst, f.get(p.a)-f.get(p.b))
	case '*':
		f.put(p.dst, f.get(p.a)*f.get(p.b))
	case '/':
		f.put(p.dst, f.get(p.a)/f.get(p.b))
	case '%':
		f.put(p.dst, math.Mod(f.get(p.a), f.get(p.b)))
	case '<':
		if f.get(p.a) < f.get(p.b) {
			v.pc = p.target
			return
		}
	case '>':
		if f.get(p.a) > f.get(p.b) {
			v.pc = p.target
			return
		}
	case '!':
		if f.get(p.a) != f.get(p.b) {
			v.pc = p.target
			return
		}
	case 'j':
		v.pc = p.target
		return
	case 'l', 'L':
		f.put(p.dst, f.get(p.dst)+f.get(p.a))
		x, y := f.get(p.dst), f.get(p.b)
		if (p.op == 'l' && x < y) || (p.op == 'L' && x <= y) {
			v.pc = p.target
			return
		}
	case 'n':
		// Match new Array(integerLength), including the existing capacity policy.
		f.array = valObj(newArrayOfLength(v.r.newArrayObject(), int64(f.get(p.a))+1).val)
	case 'w':
		key := intToValue(int64(f.get(p.a)))
		value := valBoolRaw(f.get(p.b) != 0)
		if arr, i, ok := plainArrayElem(f.array, key); ok {
			arr.values[i] = value
		} else {
			o, _ := asObject(f.array)
			o.setOwn(toPropertyKey(key), value, false)
		}
	case 'r':
		key := intToValue(int64(f.get(p.a)))
		var value Value
		if arr, i, ok := plainArrayElem(f.array, key); ok {
			value = arr.values[i]
		} else {
			o, _ := asObject(f.array)
			value = nilSafe(o.get(toPropertyKey(key), f.array))
		}
		if value.ToBoolean() {
			f.put(p.dst, 1)
		} else {
			f.put(p.dst, 0)
		}
	}
	v.pc++
}

type p0Assembler struct {
	f      *p0Frame
	code   []instruction
	labels map[string]int
	fix    map[*p0Op]string
	next   int
}

func newP0(raw bool) *p0Assembler {
	return &p0Assembler{f: &p0Frame{raw: raw}, labels: map[string]int{}, fix: map[*p0Op]string{}}
}
func (a *p0Assembler) reg(value float64) int { i := a.next; a.next++; a.f.put(i, value); return i }
func (a *p0Assembler) emit(op byte, dst, x, y int) {
	a.append(&p0Op{f: a.f, op: op, dst: dst, a: x, b: y})
}
func (a *p0Assembler) append(p *p0Op) {
	if a.f.raw {
		a.code = append(a.code, &p0RawOp{p})
	} else {
		a.code = append(a.code, p)
	}
}
func (a *p0Assembler) mark(name string) { a.labels[name] = len(a.code) }
func (a *p0Assembler) branch(op byte, x, y int, label string) {
	p := &p0Op{f: a.f, op: op, a: x, b: y}
	a.append(p)
	a.fix[p] = label
}

func (a *p0Assembler) loop(op byte, dst, step, limit int, label string) {
	p := &p0Op{f: a.f, op: op, dst: dst, a: step, b: limit}
	a.append(p)
	a.fix[p] = label
}
func (a *p0Assembler) finish() *Program {
	for p, l := range a.fix {
		var ok bool
		p.target, ok = a.labels[l]
		if !ok {
			panic(l)
		}
	}
	return &Program{code: a.code}
}

// p0Mandelbrot emits the complete 400x400 benchmark, including checksum math.
// The source's tail-byte path is unreachable because 400 is divisible by eight.
func p0Mandelbrot(raw bool) (*Program, *p0Frame, int) {
	a := newP0(raw)
	z, o, two, size, limit, maxIter, half, mul, mod, eight := a.reg(0), a.reg(1), a.reg(2), a.reg(400), a.reg(4), a.reg(50), a.reg(1.5), a.reg(31), a.reg(1000000007), a.reg(8)
	y, x, ci, cr, zr, zi, tr, ti, i, bits, nb, sum, tmp, t1, t2, escaped := a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0)
	a.emit('=', y, z, 0)
	a.emit('=', sum, z, 0)
	a.mark("y")
	a.branch('<', y, size, "row")
	a.branch('j', 0, 0, "end")
	a.mark("row")
	a.emit('*', ci, two, y)
	a.emit('/', ci, ci, size)
	a.emit('-', ci, ci, o)
	a.emit('=', bits, z, 0)
	a.emit('=', nb, z, 0)
	a.emit('=', x, z, 0)
	a.mark("x")
	a.branch('<', x, size, "pixel")
	a.emit('+', y, y, o)
	a.branch('j', 0, 0, "y")
	a.mark("pixel")
	a.emit('*', cr, two, x)
	a.emit('/', cr, cr, size)
	a.emit('-', cr, cr, half)
	a.emit('=', zr, z, 0)
	a.emit('=', zi, z, 0)
	a.emit('=', escaped, z, 0)
	a.emit('=', i, z, 0)
	a.mark("iter")
	a.emit('*', t1, zr, zr)
	a.emit('*', t2, zi, zi)
	a.emit('-', tr, t1, t2)
	a.emit('+', tr, tr, cr)
	a.emit('*', ti, two, zr)
	a.emit('*', ti, ti, zi)
	a.emit('+', zi, ti, ci)
	a.emit('=', zr, tr, 0)
	a.emit('*', t1, zr, zr)
	a.emit('*', t2, zi, zi)
	a.emit('+', tmp, t1, t2)
	a.branch('>', tmp, limit, "escape")
	a.loop('l', i, o, maxIter, "iter")
	a.branch('j', 0, 0, "done")
	a.mark("escape")
	a.emit('=', escaped, o, 0)
	a.mark("done")
	a.emit('*', bits, bits, two)
	a.emit('-', tmp, o, escaped)
	a.emit('+', bits, bits, tmp)
	a.emit('+', nb, nb, o)
	a.branch('!', nb, eight, "next")
	a.emit('*', sum, sum, mul)
	a.emit('+', sum, sum, bits)
	a.emit('%', sum, sum, mod)
	a.emit('=', bits, z, 0)
	a.emit('=', nb, z, 0)
	a.mark("next")
	a.emit('+', x, x, o)
	a.branch('j', 0, 0, "x")
	a.mark("end")
	return a.finish(), a.f, sum
}

// p0NSieve retains JS Array allocation and ordinary dense-array guards/fallbacks.
// Only the fixed Number locals and control flow are handwritten registers.
func p0NSieve(raw bool) (*Program, *p0Frame, int) {
	a := newP0(raw)
	z, o, two, m, rep, total, count, i, k, flag, which, thirtyTwo, forty, twenty, ten := a.reg(0), a.reg(1), a.reg(2), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(0), a.reg(32), a.reg(40000), a.reg(20000), a.reg(10000)
	a.emit('=', total, z, 0)
	a.emit('=', rep, z, 0)
	a.mark("rep")
	a.branch('<', rep, thirtyTwo, "repeat")
	a.branch('j', 0, 0, "end")
	a.mark("repeat")
	a.emit('=', which, z, 0)
	a.mark("which")
	a.emit('=', m, forty, 0)
	a.branch('!', which, z, "second")
	a.branch('j', 0, 0, "alloc")
	a.mark("second")
	a.emit('=', m, twenty, 0)
	a.branch('!', which, o, "third")
	a.branch('j', 0, 0, "alloc")
	a.mark("third")
	a.emit('=', m, ten, 0)
	a.mark("alloc")
	a.emit('n', 0, m, 0)
	a.emit('=', i, two, 0)
	a.mark("init")
	a.emit('w', 0, i, o)
	a.loop('L', i, o, m, "init")
	a.mark("sieve")
	a.emit('=', i, two, 0)
	a.emit('=', count, z, 0)
	a.mark("scan")
	a.branch('>', i, m, "sum")
	a.emit('r', flag, i, 0)
	a.branch('!', flag, z, "prime")
	a.branch('j', 0, 0, "next")
	a.mark("prime")
	a.emit('+', k, i, i)
	a.branch('>', k, m, "count")
	a.mark("clear")
	a.emit('w', 0, k, z)
	a.loop('L', k, i, m, "clear")
	a.mark("count")
	a.emit('+', count, count, o)
	a.mark("next")
	a.emit('+', i, i, o)
	a.branch('j', 0, 0, "scan")
	a.mark("sum")
	a.emit('+', total, total, count)
	a.emit('+', which, which, o)
	a.branch('>', which, two, "nextrep")
	a.branch('j', 0, 0, "which")
	a.mark("nextrep")
	a.emit('+', rep, rep, o)
	a.branch('j', 0, 0, "rep")
	a.mark("end")
	return a.finish(), a.f, total
}

func TestIssue91P0(t *testing.T) {
	for _, c := range []struct {
		name  string
		build func(bool) (*Program, *p0Frame, int)
		want  float64
	}{{"Mandelbrot", p0Mandelbrot, 274590562}, {"NSieve", p0NSieve, 246208}} {
		for _, raw := range []bool{false, true} {
			t.Run(c.name+map[bool]string{false: "/Value", true: "/Raw"}[raw], func(t *testing.T) {
				p, f, result := c.build(raw)
				r := New()
				for j := 0; j < 2; j++ {
					r.vm.prg = p
					r.vm.pc = 0
					r.vm.run()
					if got := f.get(result); got != c.want {
						t.Fatalf("got %v want %v", got, c.want)
					}
				}
			})
		}
	}
}

func TestIssue91P0Interrupt(t *testing.T) {
	p, _, _ := p0Mandelbrot(false)
	r := New()
	r.vm.prg = p
	r.vm.pc = 0
	r.Interrupt("p0-interrupt")
	defer func() {
		v := recover()
		err, ok := v.(*InterruptedError)
		if !ok || err.Value() != "p0-interrupt" {
			t.Fatalf("unexpected interrupt: %v", v)
		}
	}()
	r.vm.run()
	t.Fatal("interrupt was not observed")
}

func BenchmarkIssue91P0(b *testing.B) {
	for _, c := range []struct {
		name, file string
		build      func(bool) (*Program, *p0Frame, int)
		want       float64
	}{{"Mandelbrot", "mandelbrot.js", p0Mandelbrot, 274590562}, {"NSieve", "nsieve.js", p0NSieve, 246208}} {
		b.Run(c.name, func(b *testing.B) {
			b.Run("Current", func(b *testing.B) {
				src, err := os.ReadFile("../benchmarks/" + c.file)
				if err != nil {
					b.Fatal(err)
				}
				p, err := Compile(c.file, string(src), false)
				if err != nil {
					b.Fatal(err)
				}
				r := New()
				b.ReportAllocs()
				b.ResetTimer()
				for j := 0; j < b.N; j++ {
					if _, err := r.RunProgram(p); err != nil {
						b.Fatal(err)
					}
				}
			})
			for _, raw := range []bool{false, true} {
				b.Run(map[bool]string{false: "Value", true: "Raw"}[raw], func(b *testing.B) {
					p, f, result := c.build(raw)
					r := New()
					b.ReportAllocs()
					b.ResetTimer()
					for j := 0; j < b.N; j++ {
						r.vm.prg = p
						r.vm.pc = 0
						r.vm.run()
						if f.get(result) != c.want {
							b.Fatal("wrong checksum")
						}
					}
				})
			}
		})
	}
}
