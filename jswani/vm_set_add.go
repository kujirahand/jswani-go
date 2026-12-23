package jswani

import "os"

var enablePropertyAdds = os.Getenv("JSWANI_PROPERTY_ADDS") != "0"

type addProtoGuard struct {
	shape           *shape
	objectPrototype bool
	generation      uint64
}

// addICEntry describes a shape transition after adding one default property.
// The root prevents an empty receiver from adopting another Runtime's shape.
// Every prototype must still prove the property absent before creating it.
type addICEntry struct {
	root, before, after *shape
	depth               int
	prototypes          [icMaxProtoDepth]addProtoGuard
}

func (ic *setIC) addStore(b *baseObject, val Value) bool {
	if !enablePropertyAdds || !b.extensible {
		return false
	}
	e := ic.addCache.Load()
	if e == nil || b.shape != e.before || b.val.runtime.shapes.empty != e.root {
		return false
	}
	p := b.prototype
	for i := 0; i < e.depth; i++ {
		if p == nil {
			return false
		}
		g := &e.prototypes[i]
		if g.objectPrototype {
			t, ok := p.self.(*templatedObject)
			if !ok || p != b.val.runtime.global.ObjectPrototype || t.propGen != g.generation || !t.protoMaterialised {
				return false
			}
			p = t.prototype
		} else {
			t, ok := p.self.(*baseObject)
			if !ok || t.dictionary || t.shape != g.shape {
				return false
			}
			p = t.prototype
		}
	}
	if p != nil {
		return false
	}
	// addSlot repeats the cached transition and stores into an inline or
	// overflow slot. Growing the overflow storage may allocate, but no user
	// code runs.
	// The root guard ensures the same transition table, so the resulting
	// shape is e.after.
	return b.addSlot(ic.name, val)
}

func (ic *setIC) recordAdd(b *baseObject, before *shape) {
	if b.dictionary || !b.extensible || b.shape == nil || b.shape == before || b.shape.n > shapeMaxProps || ic.misses.Load() >= icMaxMisses {
		return
	}
	n := 0
	if before != nil {
		n = before.n
	}
	after := b.shape
	if after.n != n+1 || after.name != ic.name {
		return
	}
	parent := before
	if parent == nil {
		parent = b.val.runtime.shapes.empty
	}
	if after.parent != parent {
		return
	}
	v := *b.shapeSlot(n)
	if isEmptyValue(v) {
		return
	}
	if _, yes := asProp(v); yes {
		return
	}
	e := &addICEntry{root: b.val.runtime.shapes.empty, before: before, after: after}
	p := b.prototype
	for p != nil {
		if e.depth == icMaxProtoDepth {
			return
		}
		g := &e.prototypes[e.depth]
		switch t := p.self.(type) {
		case *baseObject:
			if t.dictionary || t.shape.lookup(ic.name) >= 0 {
				return
			}
			g.shape = t.shape
			p = t.prototype
		case *templatedObject:
			if p != b.val.runtime.global.ObjectPrototype || !t.protoMaterialised || t.hasOwnPropertyStr(ic.name) {
				return
			}
			// Keep no object/Runtime reference in a shared Program's cache.
			g.objectPrototype, g.generation = true, t.propGen
			p = t.prototype
		default:
			return
		}
		e.depth++
	}
	ic.addCache.Store(e)
}
