package jswani

import (
	"fmt"
	"testing"

	"github.com/kujirahand/jswani-go/unistring"
)

var compactPlainObjectSink *baseObject

func BenchmarkPlainObjectSlots(b *testing.B) {
	names := [...]unistring.String{"a", "b", "c", "d", "e", "f"}
	for _, n := range []int{0, 2, 3, 4, 6} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r := New()
			proto, v := r.global.ObjectPrototype, intToValue(1)
			b.ReportAllocs()
			for b.Loop() {
				o := r.newBaseObject(proto, classObject)
				for _, name := range names[:n] {
					o._put(name, v)
				}
				compactPlainObjectSink = o
			}
		})
	}
}
