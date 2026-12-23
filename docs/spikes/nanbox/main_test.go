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

func BenchmarkCurArray(b *testing.B) {
	vs := make([]Value, n)
	for i := range vs {
		if i%3 == 0 {
			vs[i] = valInt(int64(i))
		} else {
			vs[i] = valFloat(float64(i) * 0.5)
		}
	}
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		s := 0.0
		for i := range vs {
			s += vs[i].toFloat() * 1.0000001
		}
		sink = s
	}
	_ = sink
}

func BenchmarkNanArray(b *testing.B) {
	vs := make([]float64, n)
	for i := range vs {
		if i%3 == 0 {
			vs[i] = boxInt32(int32(i))
		} else {
			vs[i] = boxFloat(float64(i) * 0.5)
		}
	}
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		s := 0.0
		for i := range vs {
			s += unbox(vs[i]) * 1.0000001
		}
		sink = s
	}
	_ = sink
}

func BenchmarkRawArray(b *testing.B) {
	vs := make([]float64, n)
	for i := range vs {
		vs[i] = float64(i) * 0.5
	}
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		s := 0.0
		for i := range vs {
			s += vs[i] * 1.0000001
		}
		sink = s
	}
	_ = sink
}

// ---- NBody-like kernel: bodies with 7 numeric fields ----
type bodyCur struct{ f [7]Value }
type bodyNan struct{ f [7]float64 }
type bodyRaw struct{ x, y, z, vx, vy, vz, m float64 }

func nbodyStepCur(bs []bodyCur) float64 {
	e := 0.0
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
	return e
}

func nbodyStepNan(bs []bodyNan) float64 {
	e := 0.0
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
	return e
}

func nbodyStepRaw(bs []bodyRaw) float64 {
	e := 0.0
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
	return e
}

const nbodies = 2000

func BenchmarkNBodyCur(b *testing.B) {
	bs := make([]bodyCur, nbodies)
	for i := range bs {
		for k := 0; k < 7; k++ {
			bs[i].f[k] = valFloat(float64(i + k))
		}
	}
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		nbodyStepCur(bs)
	}
}

func BenchmarkNBodyNan(b *testing.B) {
	bs := make([]bodyNan, nbodies)
	for i := range bs {
		for k := 0; k < 7; k++ {
			bs[i].f[k] = boxFloat(float64(i + k))
		}
	}
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		nbodyStepNan(bs)
	}
}

func BenchmarkNBodyRaw(b *testing.B) {
	bs := make([]bodyRaw, nbodies)
	for i := range bs {
		bs[i] = bodyRaw{float64(i), float64(i + 1), float64(i + 2), 0, 0, 0, float64(i + 6)}
	}
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		nbodyStepRaw(bs)
	}
}

func BenchmarkNanFloatArray(b *testing.B) {
	vs := make([]float64, n)
	for i := range vs {
		vs[i] = boxFloat(float64(i) * 0.5)
	}
	var sink float64
	b.ResetTimer()
	for k := 0; k < b.N; k++ {
		s := 0.0
		for i := range vs {
			s += vs[i] * 1.0000001
		}
		sink = s
	}
	_ = sink
}
