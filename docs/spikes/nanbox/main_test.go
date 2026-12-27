package main

import (
	"math"
	"testing"
	"unsafe"
)

// ---- current representation (mirrors jswani value_repr.go) ----
var kindAnchor [8]byte

const (
	kindInt = iota
	kindFloat
)

type Value struct {
	_    [0]func()
	p    unsafe.Pointer
	bits uint64
}

func anchorOf(k int) unsafe.Pointer { return unsafe.Pointer(&kindAnchor[k]) }

func (v Value) kind() int {
	if d := uintptr(v.p) - uintptr(unsafe.Pointer(&kindAnchor)); d < uintptr(len(kindAnchor)) {
		return int(d)
	}
	return int(v.bits & 0xff)
}

func valInt(i int64) Value     { return Value{p: anchorOf(kindInt), bits: uint64(i)} }
func valFloat(f float64) Value { return Value{p: anchorOf(kindFloat), bits: math.Float64bits(f)} }

func (v Value) toFloat() float64 {
	if v.kind() == kindInt {
		return float64(int64(v.bits))
	}
	return math.Float64frombits(v.bits)
}

// ---- NaN-boxed representation ----
const nanTagBase = 0x7ff8000000000000
const tagInt32 = nanTagBase | (1 << 48) // 0x7ff9....

func boxFloat(f float64) float64 { return f }
func boxInt32(i int32) float64 {
	return math.Float64frombits(tagInt32 | uint64(uint32(i)))
}
func unbox(f float64) float64 {
	b := math.Float64bits(f)
	if b&0xffff000000000000 == 0x7ff9000000000000 {
		return float64(int32(uint32(b)))
	}
	return f
}

const n = 1 << 20

// Keep the computed result observable outside the timed region.
var benchSink float64

func mixedValue(i int) float64 {
	if i%3 == 0 {
		return float64(i)
	}
	return float64(i) * 0.5
}

func makeCurArray() []Value {
	vs := make([]Value, n)
	for i := range vs {
		if i%3 == 0 {
			vs[i] = valInt(int64(i))
		} else {
			vs[i] = valFloat(mixedValue(i))
		}
	}
	return vs
}

func makeNanArray() []float64 {
	vs := make([]float64, n)
	for i := range vs {
		if i%3 == 0 {
			vs[i] = boxInt32(int32(i))
		} else {
			vs[i] = boxFloat(mixedValue(i))
		}
	}
	return vs
}

func makeRawArray() []float64 {
	vs := make([]float64, n)
	for i := range vs {
		vs[i] = mixedValue(i)
	}
	return vs
}

func sumCur(vs []Value) float64 {
	s := 0.0
	for i := range vs {
		s += vs[i].toFloat() * 1.0000001
	}
	return s
}

func sumNan(vs []float64) float64 {
	s := 0.0
	for i := range vs {
		s += unbox(vs[i]) * 1.0000001
	}
	return s
}

func sumRaw(vs []float64) float64 {
	s := 0.0
	for i := range vs {
		s += vs[i] * 1.0000001
	}
	return s
}

func BenchmarkCurArray(b *testing.B) {
	vs := makeCurArray()
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		sink = sumCur(vs)
	}
	b.StopTimer()
	benchSink = sink
}

func BenchmarkNanArray(b *testing.B) {
	vs := makeNanArray()
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		sink = sumNan(vs)
	}
	b.StopTimer()
	benchSink = sink
}

func BenchmarkRawArray(b *testing.B) {
	vs := makeRawArray()
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		sink = sumRaw(vs)
	}
	b.StopTimer()
	benchSink = sink
}

func TestMixedArrayParity(t *testing.T) {
	cur, nan, raw := makeCurArray(), makeNanArray(), makeRawArray()
	for i := range raw {
		want := mixedValue(i)
		if cur[i].toFloat() != want || unbox(nan[i]) != want || raw[i] != want {
			t.Fatalf("input mismatch at %d", i)
		}
	}
	// Independent closed-form sum: half of sum(0..n-1), plus
	// half of the sum of multiples of three.
	m := (n - 1) / 3
	want := (float64(n)*float64(n-1)/4 + 3*float64(m)*float64(m+1)/4) * 1.0000001
	gotRaw, gotCur, gotNan := sumRaw(raw), sumCur(cur), sumNan(nan)
	tol := 1e-10 * want
	if !(math.Abs(gotRaw-want) <= tol) || !(math.Abs(gotCur-gotRaw) <= tol) || !(math.Abs(gotNan-gotRaw) <= tol) {
		t.Fatalf("array checksum mismatch: raw=%g cur=%g nan=%g want~%g", gotRaw, gotCur, gotNan, want)
	}
}

// ---- NBody-like kernel: bodies with 7 numeric fields ----
type bodyCur struct{ f [7]Value }
type bodyNan struct{ f [7]float64 }
type bodyRaw struct{ x, y, z, vx, vy, vz, m float64 }

func nbodyStepCur(bs []bodyCur) {
	for i := range bs {
		bi := &bs[i]
		for j := i + 1; j < len(bs); j++ {
			bj := &bs[j]
			dx := bi.f[0].toFloat() - bj.f[0].toFloat()
			dy := bi.f[1].toFloat() - bj.f[1].toFloat()
			dz := bi.f[2].toFloat() - bj.f[2].toFloat()
			d2 := dx*dx + dy*dy + dz*dz
			mag := 1.0 / (d2 * math.Sqrt(d2))
			bi.f[3] = valFloat(bi.f[3].toFloat() - dx*bj.f[6].toFloat()*mag)
			bi.f[4] = valFloat(bi.f[4].toFloat() - dy*bj.f[6].toFloat()*mag)
			bi.f[5] = valFloat(bi.f[5].toFloat() - dz*bj.f[6].toFloat()*mag)
			bj.f[3] = valFloat(bj.f[3].toFloat() + dx*bi.f[6].toFloat()*mag)
			bj.f[4] = valFloat(bj.f[4].toFloat() + dy*bi.f[6].toFloat()*mag)
			bj.f[5] = valFloat(bj.f[5].toFloat() + dz*bi.f[6].toFloat()*mag)
		}
	}
}

func nbodyStepNan(bs []bodyNan) {
	for i := range bs {
		bi := &bs[i]
		for j := i + 1; j < len(bs); j++ {
			bj := &bs[j]
			dx := unbox(bi.f[0]) - unbox(bj.f[0])
			dy := unbox(bi.f[1]) - unbox(bj.f[1])
			dz := unbox(bi.f[2]) - unbox(bj.f[2])
			d2 := dx*dx + dy*dy + dz*dz
			mag := 1.0 / (d2 * math.Sqrt(d2))
			bi.f[3] = boxFloat(unbox(bi.f[3]) - dx*unbox(bj.f[6])*mag)
			bi.f[4] = boxFloat(unbox(bi.f[4]) - dy*unbox(bj.f[6])*mag)
			bi.f[5] = boxFloat(unbox(bi.f[5]) - dz*unbox(bj.f[6])*mag)
			bj.f[3] = boxFloat(unbox(bj.f[3]) + dx*unbox(bi.f[6])*mag)
			bj.f[4] = boxFloat(unbox(bj.f[4]) + dy*unbox(bi.f[6])*mag)
			bj.f[5] = boxFloat(unbox(bj.f[5]) + dz*unbox(bi.f[6])*mag)
		}
	}
}

func nbodyStepRaw(bs []bodyRaw) {
	for i := range bs {
		bi := &bs[i]
		for j := i + 1; j < len(bs); j++ {
			bj := &bs[j]
			dx := bi.x - bj.x
			dy := bi.y - bj.y
			dz := bi.z - bj.z
			d2 := dx*dx + dy*dy + dz*dz
			mag := 1.0 / (d2 * math.Sqrt(d2))
			bi.vx -= dx * bj.m * mag
			bi.vy -= dy * bj.m * mag
			bi.vz -= dz * bj.m * mag
			bj.vx += dx * bi.m * mag
			bj.vy += dy * bi.m * mag
			bj.vz += dz * bi.m * mag
		}
	}
}

const nbodies = 2000

func makeCurBodies(count int) []bodyCur {
	bs := make([]bodyCur, count)
	for i := range bs {
		for k := 0; k < 7; k++ {
			bs[i].f[k] = valFloat(float64(i + k))
		}
	}
	return bs
}

func makeNanBodies(count int) []bodyNan {
	bs := make([]bodyNan, count)
	for i := range bs {
		for k := 0; k < 7; k++ {
			bs[i].f[k] = boxFloat(float64(i + k))
		}
	}
	return bs
}

func makeRawBodies(count int) []bodyRaw {
	bs := make([]bodyRaw, count)
	for i := range bs {
		bs[i] = bodyRaw{float64(i), float64(i + 1), float64(i + 2), float64(i + 3), float64(i + 4), float64(i + 5), float64(i + 6)}
	}
	return bs
}

func BenchmarkNBodyCur(b *testing.B) {
	bs := makeCurBodies(nbodies)
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		nbodyStepCur(bs)
	}
	b.StopTimer()
	s := 0.0
	for _, body := range bs {
		s += body.f[3].toFloat() + body.f[4].toFloat() + body.f[5].toFloat()
	}
	benchSink = s
}

func BenchmarkNBodyNan(b *testing.B) {
	bs := makeNanBodies(nbodies)
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		nbodyStepNan(bs)
	}
	b.StopTimer()
	s := 0.0
	for _, body := range bs {
		s += unbox(body.f[3]) + unbox(body.f[4]) + unbox(body.f[5])
	}
	benchSink = s
}

func BenchmarkNBodyRaw(b *testing.B) {
	bs := makeRawBodies(nbodies)
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		nbodyStepRaw(bs)
	}
	b.StopTimer()
	s := 0.0
	for _, body := range bs {
		s += body.vx + body.vy + body.vz
	}
	benchSink = s
}

func TestNBodyParity(t *testing.T) {
	for _, count := range []int{5, nbodies} {
		cur, nan, raw := makeCurBodies(count), makeNanBodies(count), makeRawBodies(count)
		check := func() {
			t.Helper()
			for i, r := range raw {
				fields := [...]float64{r.x, r.y, r.z, r.vx, r.vy, r.vz, r.m}
				for j, want := range fields {
					gotCur, gotNan := cur[i].f[j].toFloat(), unbox(nan[i].f[j])
					// Allow rounding differences, including fused operations on other architectures.
					tol := 1e-10 * (1 + math.Abs(want))
					if math.IsNaN(want) || math.IsInf(want, 0) || !(math.Abs(gotCur-want) <= tol) || !(math.Abs(gotNan-want) <= tol) {
						t.Fatalf("count=%d body=%d field=%d: cur=%g nan=%g raw=%g", count, i, j, gotCur, gotNan, want)
					}
				}
			}
		}
		check()
		for step := 0; step < 3; step++ {
			nbodyStepCur(cur)
			nbodyStepNan(nan)
			nbodyStepRaw(raw)
			check()
		}
		if raw[0].vx == 3 {
			t.Fatal("NBody step did not update velocity")
		}
	}
}

// Float-only lower bound, separate from the three mixed-input benchmarks.
func BenchmarkNanFloatArray(b *testing.B) {
	vs := make([]float64, n)
	for i := range vs {
		vs[i] = boxFloat(float64(i) * 0.5)
	}
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		sink = sumRaw(vs)
	}
	b.StopTimer()
	benchSink = sink
}
