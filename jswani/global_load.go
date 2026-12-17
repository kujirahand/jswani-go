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
	prop Value // raw descriptor, never the result of invoking a getter
}

func globalLoadSlot(name unistring.String) uint8 {
	var hash uint32
	for i := 0; i < len(name); i++ {
		hash = hash*31 + uint32(name[i])
	}
	return uint8((hash ^ hash>>8 ^ hash>>16) & (globalLoadCacheSize - 1))
}

func (c *globalLoadCache) invalidate(name unistring.String) {
	slot := globalLoadSlot(name)
	if e := &c.entries[slot]; e.name == name {
		*e = globalLoadEntry{}
	}
	if e := &c.entries[slot^(globalLoadCacheSize/2)]; e.name == name {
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
		slot := n.slot & (globalLoadCacheSize - 1)
		e := &c.entries[slot]
		if e.name != n.name {
			e = &c.entries[slot^(globalLoadCacheSize/2)]
		}
		if e.name == n.name {
			v := e.prop
			if p, ok := asProp(v); ok {
				if p.getterFunc != nil {
					n.pushGetter(vm, c.owner, p)
					return
				}
				v = nilSafe(p.value)
			}
			vm.push(v)
			vm.pc++
			return
		}
	}
	n.miss(vm)
}

func (n *loadGlobalCached) pushGetter(vm *vm, o *templatedObject, p *valueProperty) {
	v := p.get(valObj(o.val))
	if isEmptyValue(v) {
		vm.throw(vm.r.newReferenceError(n.name))
		return
	}
	vm.push(v)
	vm.pc++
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
	} else {
		c := r.globalLoads
		if c == nil {
			c = &globalLoadCache{owner: o}
			r.globalLoads = c
		}
		slot := n.slot
		if c.entries[slot].name != "" {
			slot ^= globalLoadCacheSize / 2
		}
		c.entries[slot] = globalLoadEntry{name: n.name, prop: own}
		if p, ok := asProp(own); ok {
			return p.get(valObj(o.val))
		}
		return own
	}
	if v, exists := o.hasAndGetOwnStr(n.name, own, Value{}); exists {
		return v
	}
	return Value{}
}

// readCached is a pure read of the binding, mirroring the cache fast
// path of exec: it returns the cached value only when the name
// resolves to the global object binding and the cache holds it as a
// plain data value. exec itself takes the fast path only from the
// global stash; from any other activation the binding could be
// shadowed, so the stash chain is walked the way loadDynamic would
// resolve it, declining on any scope that binds the name (including
// bindings a direct eval created at run time) and on any object
// ('with') scope, whose binding checks can run user code. The
// global stash itself is checked as well: it holds the global
// lexical bindings (top-level let/const/class), which shadow the
// global object's properties. Only a name bound nowhere in the
// chain resolves to the global object. A getter property or a
// cold cache also reports
// false; the caller then runs the instruction itself, which
// performs the full lookup.
func (n *loadGlobalCached) readCached(vm *vm) (Value, bool) {
	r := vm.r
	for s := vm.stash; s != &r.global.stash; s = s.outer {
		if s == nil || s.obj != nil {
			return Value{}, false
		}
		if _, exists := s.names[n.name]; exists {
			return Value{}, false
		}
	}
	// The global stash itself holds the global lexical bindings
	// (top-level let/const/class): a name bound there resolves to
	// the lexical binding — including its TDZ — not to the global
	// object's property of the same name, so it must decline too.
	if gs := &r.global.stash; gs.obj != nil {
		return Value{}, false
	} else if _, exists := gs.names[n.name]; exists {
		return Value{}, false
	}
	if c := r.globalLoads; c != nil {
		slot := n.slot & (globalLoadCacheSize - 1)
		e := &c.entries[slot]
		if e.name != n.name {
			e = &c.entries[slot^(globalLoadCacheSize/2)]
		}
		if e.name == n.name {
			v := e.prop
			if p, ok := asProp(v); ok {
				if p.getterFunc != nil || p.accessor {
					return Value{}, false
				}
				v = nilSafe(p.value)
			}
			return v, true
		}
	}
	// The load cache is only populated by reads from the global
	// stash, so from inside a function it stays cold for this name.
	// Read the global object's own property directly instead: the
	// chain walk above proved nothing shadows the name, and only a
	// plain data value is accepted (a getter is declined, where
	// getObjectBinding would invoke it), so no user code can run.
	// A not-yet-materialised template property reports false; the
	// original instruction materialises it.
	o, ok := r.globalObject.self.(*templatedObject)
	if !ok || o.val.runtime != r || o.tmpl != getGlobalObjectTemplate() {
		return Value{}, false
	}
	if _, exists := o.ownGet(n.name); !exists {
		return Value{}, false
	}
	own := o.getOwnPropStr(n.name)
	if isEmptyValue(own) {
		return Value{}, false
	}
	if p, ok := asProp(own); ok {
		if p.getterFunc != nil || p.accessor {
			return Value{}, false
		}
		return nilSafe(p.value), true
	}
	return own, true
}
