package jswani

import (
	"strconv"
	"testing"
)

func BenchmarkArrayGrowth(b *testing.B) {
	for _, tc := range []struct {
		name, write string
		stride      int
	}{
		{"Push", "a.push(i)", 1}, {"Index", "a[i]=i", 1}, {"Stride", "a[i]=i", 4},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r := New()
			p, err := Compile("", "(function(){let a=[];for(let i=0;i<100000;i+="+strconv.Itoa(tc.stride)+"){"+tc.write+"}return a})()", false)
			if err != nil {
				b.Fatal(err)
			}
			// Replay the same indices outside the timer to count backing-store changes.
			var a arrayObject
			var reallocs, copied int
			for i := 0; i < 100000; i += tc.stride {
				n, c := len(a.values), cap(a.values)
				a.expand(uint32(i))
				a.values[i] = intToValue(int64(i))
				a.objCount++
				if cap(a.values) != c {
					reallocs++
					copied += n
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				v, err := r.RunProgram(p)
				if err != nil {
					b.Fatal(err)
				}
				got := v.ToObject(r).self.(*arrayObject)
				if len(got.values) != len(a.values) || cap(got.values) != cap(a.values) {
					b.Fatal("growth differs from replay")
				}
			}
			b.ReportMetric(float64(reallocs), "grows/op")
			b.ReportMetric(float64(copied), "copied-slots/op")
			b.ReportMetric(float64(cap(a.values)-len(a.values)), "unused-slots/op")
		})
	}
}
