package jswani

import "github.com/kujirahand/jswani-go/unistring"

var enableGlobalLoadCache = true

const globalLoadCacheSize = 32

// A Program only stores the name and its precomputed cache index. Each Runtime
// owns a bounded cache and shares its entries between reads of the same name.
type globalLoadCache struct {
	owner   *templatedObject
	entries [globalLoadCacheSize]globalLoadEntry
}

type globalLoadEntry struct {
	name unistring.String
	prop Value // raw property, so in-place data descriptor writes stay visible
}

func globalLoadSlot(name unistring.String) uint8 {
	var hash uint32
	for i := 0; i < len(name); i++ {
		hash = hash*31 + uint32(name[i])
	}
	return uint8(hash & (globalLoadCacheSize - 1))
}

func (c *globalLoadCache) invalidate(name unistring.String) {
	e := &c.entries[globalLoadSlot(name)]
	if e.name == name {
		*e = globalLoadEntry{}
	}
}

func (o *templatedObject) invalidateGlobalLoad(name unistring.String) {
	if c := o.val.runtime.globalLoads; c != nil && c.owner == o {
		c.invalidate(name)
	}
}

type loadGlobalCached struct {
	name   unistring.String
	strict bool
	slot   uint8
}

func (n *loadGlobalCached) exec(vm *vm) {
	r := vm.r
	if vm.stash != &r.global.stash {
		(loadDynamic{name: n.name, strict: n.strict}).exec(vm)
		return
	}
	if c := r.globalLoads; c != nil {
		e := &c.entries[n.slot&(globalLoadCacheSize-1)]
		if e.name == n.name {
			v := e.prop
			if p, ok := asProp(v); ok {
				v = p.value
			}
			vm.push(v)
			vm.pc++
			return
		}
	}
	n.miss(vm)
}

func (n *loadGlobalCached) miss(vm *vm) {
	r := vm.r
	v, exists := r.global.stash.getByName(n.name, n.strict)
	if !exists {
		v = n.getObjectBinding(vm)
	}
	if isEmptyValue(v) {
		vm.throw(r.newReferenceError(n.name))
		return
	}
	vm.push(v)
	vm.pc++
}

func (n *loadGlobalCached) getObjectBinding(vm *vm) Value {
	r := vm.r
	o, ok := r.globalObject.self.(*templatedObject)
	if !ok || o.val.runtime != r || o.tmpl != getGlobalObjectTemplate() {
		return vm.getGlobalBinding(n.name)
	}
	own := o.getOwnPropStr(n.name)
	if isEmptyValue(own) {
		o.materialiseProto()
	} else if p, wrapped := asProp(own); !wrapped || !p.accessor && !isEmptyValue(p.value) {
		c := r.globalLoads
		if c == nil {
			c = &globalLoadCache{owner: o}
			r.globalLoads = c
		}
		c.entries[n.slot] = globalLoadEntry{name: n.name, prop: own}
		if wrapped {
			return p.value
		}
		return own
	}
	if v, exists := o.hasAndGetOwnStr(n.name, own, Value{}); exists {
		return v
	}
	return Value{}
}
