package jswani

import (
	"hash/maphash"
	"testing"
)

func BenchmarkOrderedMapPhases(b *testing.B) {
	var h maphash.Hash
	keys := make([]Value, 4096)
	m := newOrderedMap(&h)
	for i := range keys {
		keys[i] = intToValue(int64(i))
		m.set(keys[i], keys[i])
	}
	b.Run("Insert", func(b *testing.B) {
		for b.Loop() {
			n := newOrderedMap(&h)
			for _, k := range keys {
				n.set(k, k)
			}
		}
	})
	b.Run("Update", func(b *testing.B) {
		for b.Loop() {
			for _, k := range keys {
				m.set(k, k)
			}
		}
	})
	b.Run("Iterate", func(b *testing.B) {
		for b.Loop() {
			it := m.newIter()
			for it.next() != nil {
			}
		}
	})
	for _, kind := range []string{"Map", "Set"} {
		b.Run(kind+"Iterator", func(b *testing.B) {
			r := New()
			p, err := Compile("", "(function(m){for(let i=0;i<4096;i++)m.values().next()})(new "+kind+"())", false)
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				if _, err := r.RunProgram(p); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
