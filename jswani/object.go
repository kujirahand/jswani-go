package jswani

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"

	"github.com/kujirahand/jswani-go/unistring"
)

// objectClass is a small identifier of the [[Class]] name of an object. Use String (or className) to get the name.
type objectClass uint8

const (
	classNone objectClass = iota
	classObject
	classArray
	classWeakSet
	classWeakMap
	classMap
	classMath
	classSet
	classFunction
	classAsyncFunction
	classNumber
	classString
	classBoolean
	classError
	classRegExp
	classDate
	classJSON
	classRawJSON
	classGlobal
	classPromise
	classArguments

	classIterator
	classIteratorHelper
	classArrayIterator
	classMapIterator
	classSetIterator
	classStringIterator
	classRegExpStringIterator

	classGenerator
	classGeneratorFunction

	classAsyncGenerator
	classAsyncGeneratorFunction
)

var classNames = [...]string{
	classNone:                   "",
	classObject:                 "Object",
	classArray:                  "Array",
	classWeakSet:                "WeakSet",
	classWeakMap:                "WeakMap",
	classMap:                    "Map",
	classMath:                   "Math",
	classSet:                    "Set",
	classFunction:               "Function",
	classAsyncFunction:          "AsyncFunction",
	classNumber:                 "Number",
	classString:                 "String",
	classBoolean:                "Boolean",
	classError:                  "Error",
	classRegExp:                 "RegExp",
	classDate:                   "Date",
	classJSON:                   "JSON",
	classRawJSON:                "RawJSON",
	classGlobal:                 "global",
	classPromise:                "Promise",
	classArguments:              "Arguments",
	classIterator:               "Iterator",
	classIteratorHelper:         "Iterator Helper",
	classArrayIterator:          "Array Iterator",
	classMapIterator:            "Map Iterator",
	classSetIterator:            "Set Iterator",
	classStringIterator:         "String Iterator",
	classRegExpStringIterator:   "RegExp String Iterator",
	classGenerator:              "Generator",
	classGeneratorFunction:      "GeneratorFunction",
	classAsyncGenerator:         "AsyncGenerator",
	classAsyncGeneratorFunction: "AsyncGeneratorFunction",
}

func (c objectClass) String() string {
	return classNames[c]
}

var (
	hintDefault Value = valStr(strASCII(asciiString("default")))
	hintNumber  Value = valStr(strASCII(asciiString("number")))
	hintString  Value = valStr(strASCII(asciiString("string")))
)

type Object struct {
	self    objectImpl
	runtime *Runtime

	// Keep optional state on the stable identity across array migrations.
	aux *objectAux
}

type objectAux struct {
	// The weak-map value must remain reachable through its key.
	weakMapRefs *weakMapRefs
	extra       *objectExtra
	overflow    *shapeOverflow
}

type iterNextFunc func() (propIterItem, iterNextFunc)

type PropertyDescriptor struct {
	jsDescriptor *Object

	Value Value

	Writable, Configurable, Enumerable Flag

	Getter, Setter Value
}

func (p *PropertyDescriptor) Empty() bool {
	var empty PropertyDescriptor
	return p.jsDescriptor == empty.jsDescriptor &&
		identical(p.Value, empty.Value) &&
		p.Writable == empty.Writable &&
		p.Configurable == empty.Configurable &&
		p.Enumerable == empty.Enumerable &&
		identical(p.Getter, empty.Getter) &&
		identical(p.Setter, empty.Setter)
}

func (p *PropertyDescriptor) IsAccessor() bool {
	return !isEmptyValue(p.Setter) || !isEmptyValue(p.Getter)
}

func (p *PropertyDescriptor) IsData() bool {
	return !isEmptyValue(p.Value) || p.Writable != FLAG_NOT_SET
}

func (p *PropertyDescriptor) IsGeneric() bool {
	return !p.IsAccessor() && !p.IsData()
}

func (p *PropertyDescriptor) toValue(r *Runtime) Value {
	if p.jsDescriptor != nil {
		return valObj(p.jsDescriptor)
	}
	if p.Empty() {
		return _undefined
	}
	o := r.NewObject()
	s := o.self

	if !isEmptyValue(p.Value) {
		s._putProp("value", p.Value, true, true, true)
	}

	if p.Writable != FLAG_NOT_SET {
		s._putProp("writable", valBool(bool(valueBool(p.Writable.Bool()))), true, true, true)
	}

	if p.Enumerable != FLAG_NOT_SET {
		s._putProp("enumerable", valBool(bool(valueBool(p.Enumerable.Bool()))), true, true, true)
	}

	if p.Configurable != FLAG_NOT_SET {
		s._putProp("configurable", valBool(bool(valueBool(p.Configurable.Bool()))), true, true, true)
	}

	if !isEmptyValue(p.Getter) {
		s._putProp("get", p.Getter, true, true, true)
	}
	if !isEmptyValue(p.Setter) {
		s._putProp("set", p.Setter, true, true, true)
	}

	return valObj(o)
}

func (p *PropertyDescriptor) complete() {
	if isEmptyValue(p.Getter) && isEmptyValue(p.Setter) {
		if isEmptyValue(p.Value) {
			p.Value = _undefined
		}
		if p.Writable == FLAG_NOT_SET {
			p.Writable = FLAG_FALSE
		}
	} else {
		if isEmptyValue(p.Getter) {
			p.Getter = _undefined
		}
		if isEmptyValue(p.Setter) {
			p.Setter = _undefined
		}
	}
	if p.Enumerable == FLAG_NOT_SET {
		p.Enumerable = FLAG_FALSE
	}
	if p.Configurable == FLAG_NOT_SET {
		p.Configurable = FLAG_FALSE
	}
}

type objectExportCacheItem map[reflect.Type]interface{}

type objectExportCtx struct {
	cache map[*Object]interface{}
}

type objectImpl interface {
	sortable
	className() string
	typeOf() String
	getStr(p unistring.String, receiver Value) Value
	getIdx(p valueInt, receiver Value) Value
	getSym(p *Symbol, receiver Value) Value

	getOwnPropStr(unistring.String) Value
	getOwnPropIdx(valueInt) Value
	getOwnPropSym(*Symbol) Value

	// hasAndGetStr combines HasProperty and Get for a string property. It returns (value, true)
	// if the property exists and (nil, false) otherwise, the same as
	//   hasPropertyStr(name) && getStr(name, receiver)
	// but may fuse the two into a single lookup when doing so cannot cause observable effects.
	// The receiver has the same meaning as in getStr: if nil, the property accessor (if any) is
	// called with the object where the property is found.
	hasAndGetStr(name unistring.String, receiver Value) (Value, bool)

	setOwnStr(p unistring.String, v Value, throw bool) bool
	setOwnIdx(p valueInt, v Value, throw bool) bool
	setOwnSym(p *Symbol, v Value, throw bool) bool

	setForeignStr(p unistring.String, v, receiver Value, throw bool) (res bool, handled bool)
	setForeignIdx(p valueInt, v, receiver Value, throw bool) (res bool, handled bool)
	setForeignSym(p *Symbol, v, receiver Value, throw bool) (res bool, handled bool)

	hasPropertyStr(unistring.String) bool
	hasPropertyIdx(idx valueInt) bool
	hasPropertySym(s *Symbol) bool

	hasOwnPropertyStr(unistring.String) bool
	hasOwnPropertyIdx(valueInt) bool
	hasOwnPropertySym(s *Symbol) bool

	defineOwnPropertyStr(name unistring.String, desc PropertyDescriptor, throw bool) bool
	defineOwnPropertyIdx(name valueInt, desc PropertyDescriptor, throw bool) bool
	defineOwnPropertySym(name *Symbol, desc PropertyDescriptor, throw bool) bool

	deleteStr(name unistring.String, throw bool) bool
	deleteIdx(idx valueInt, throw bool) bool
	deleteSym(s *Symbol, throw bool) bool

	assertCallable() (call func(FunctionCall) Value, ok bool)
	vmCall(vm *vm, n int)
	assertConstructor() func(args []Value, newTarget *Object) *Object
	proto() *Object
	setProto(proto *Object, throw bool) bool
	hasInstance(v Value) bool
	isExtensible() bool
	preventExtensions(throw bool) bool

	export(ctx *objectExportCtx) interface{}
	exportType() reflect.Type
	exportToMap(m reflect.Value, typ reflect.Type, ctx *objectExportCtx) error
	exportToArrayOrSlice(s reflect.Value, typ reflect.Type, ctx *objectExportCtx) error
	equal(objectImpl) bool

	iterateStringKeys() iterNextFunc
	iterateSymbols() iterNextFunc
	iterateKeys() iterNextFunc

	stringKeys(all bool, accum []Value) []Value
	symbols(all bool, accum []Value) []Value
	keys(all bool, accum []Value) []Value

	_putProp(name unistring.String, value Value, writable, enumerable, configurable bool) Value
	_putSym(s *Symbol, prop Value)
	getPrivateEnv(typ *privateEnvType, create bool) *privateElements
}

// baseObject is owned by its Object. Dense/sparse array migration transfers that
// ownership; its overflow and extra storage move with it.
type baseObject struct {
	class      objectClass
	extensible bool
	// Plain-object caches read this flag without following aux.
	dictionary bool
	val        *Object
	prototype  *Object

	// String property storage. There are two modes:
	//  - shape mode (!dict()): the names are described by shape and the i-th slot holds the value of the
	//    i-th name. A nil shape is the empty shape. extra.propNames, extra.lastSortedPropLen and
	//    extra.idxPropCount are unused.
	//  - dictionary mode (extra != nil && extra.values != nil): extra.values and extra.propNames. Once an
	//    object is in dictionary mode it never goes back.
	// A slot or map value is the raw Value for default attributes and a *valueProperty otherwise.
	shape *shape

	// The first three slots live directly in the object; larger shapes use overflow.
	inl [3]Value
}

// shapeOverflow is independently allocated at the fourth slot. The next three
// values share this allocation, even when the object has no other extra state.
type shapeOverflow struct {
	// Length is a high-water mark, not the current property count. During
	// array migration an iterator may still retain the old shape and share
	// this block; clearing a deleted slot must not make it out of range.
	slots []Value
	inl   [3]Value
}

// objectExtra is the part of baseObject that most objects never need.
type objectExtra struct {
	values    map[unistring.String]Value
	propNames []unistring.String

	lastSortedPropLen, idxPropCount int

	symValues *orderedMap

	privateElements map[*privateEnvType]*privateElements
}

// plainObject is allocated by Runtime.newBaseObject so that the Object and its baseObject share one allocation.
type plainObject struct {
	obj  Object
	base baseObject
}

type guardedObject struct {
	baseObject
	guardedProps map[unistring.String]struct{}
}

type primitiveValueObject struct {
	baseObject
	pValue Value
}

func (o *primitiveValueObject) export(*objectExportCtx) interface{} {
	return o.pValue.Export()
}

func (o *primitiveValueObject) exportType() reflect.Type {
	return o.pValue.ExportType()
}

// FunctionCall represents a call to a JavaScript function.
//
// This must never be nil; use _undefined (or Undefined()) when there is no
// receiver. Arguments may contain nil values, which are treated as undefined
// (e.g. by FunctionCall.Argument).
type FunctionCall struct {
	This      Value
	Arguments []Value
}

type ConstructorCall struct {
	This      *Object
	Arguments []Value
	NewTarget *Object
}

func (f FunctionCall) Argument(idx int) Value {
	if idx < len(f.Arguments) {
		return nilSafe(f.Arguments[idx])
	}
	return _undefined
}

func (f ConstructorCall) Argument(idx int) Value {
	if idx < len(f.Arguments) {
		return nilSafe(f.Arguments[idx])
	}
	return _undefined
}

func (o *baseObject) init() {
	o.clearShapeSlots()
	if x := o.extra(); x != nil {
		x.values = nil
		o.dictionary = false
	}
}

// dict reports whether the object is in dictionary mode.
func (o *baseObject) dict() bool {
	// Array iterators may still refer to a pre-migration copy.
	if o.class == classArray {
		x := o.extra()
		return x != nil && x.values != nil
	}
	return o.dictionary
}

// symVals returns the symbol-keyed properties, or nil if there are none.
func (o *baseObject) symVals() *orderedMap {
	if x := o.extra(); x != nil {
		return x.symValues
	}
	return nil
}

// ensureSymVals returns the symbol-keyed properties, creating them if necessary.
func (o *baseObject) ensureSymVals() *orderedMap {
	x := o.ensureExtra()
	if x.symValues == nil {
		x.symValues = newOrderedMap(nil)
	}
	return x.symValues
}

// idxProps returns the number of array-index property names at the front of the property order. It is only
// meaningful after ensurePropOrder or fixPropOrder, and is always 0 in shape mode (which never holds index names).
func (o *baseObject) idxProps() int {
	if x := o.extra(); x != nil {
		return x.idxPropCount
	}
	return 0
}

// Reading optional property state must not allocate.
func (o *baseObject) extra() *objectExtra {
	if o.val.aux == nil {
		return nil
	}
	return o.val.aux.extra
}

func (o *baseObject) ensureExtra() *objectExtra {
	if o.val.aux == nil {
		p := new(struct {
			objectAux
			data objectExtra
		})
		p.extra = &p.data
		o.val.aux = &p.objectAux
	} else if o.val.aux.extra == nil {
		o.val.aux.extra = new(objectExtra)
	}
	return o.val.aux.extra
}

// slotCount is determined by the shape, including for objects with overflow.
func (o *baseObject) slotCount() int {
	if s := o.shape; s != nil {
		return s.n
	}
	return 0
}

// shapeSlot addresses an existing slot. The caller has checked the shape or
// obtained the index from a lookup in that shape.
func (o *baseObject) shapeSlot(i int) *Value {
	if uint(i) < uint(len(o.inl)) {
		return &o.inl[i]
	}
	return &o.val.aux.overflow.slots[i-len(o.inl)]
}

func (o *baseObject) clearShapeSlots() {
	if o.slotCount() != 0 {
		clear(o.inl[:])
	}
	o.shape = nil
	if aux := o.val.aux; aux != nil && aux.overflow != nil {
		// Co-allocated storage remains reachable through aux after demotion.
		clear(aux.overflow.inl[:])
		aux.overflow.slots = nil
		aux.overflow = nil
	}
}

// initDict puts the object in dictionary mode from the start (used by template-based objects, whose property
// names are materialised lazily).
func (o *baseObject) initDict() {
	o.clearShapeSlots()
	o.ensureExtra().values = make(map[unistring.String]Value)
	o.dictionary = true
}

// The own* methods below (together with _delete, _put and the property order helpers) are the only
// code that is supposed to touch the string property storage (shape, slots, values and propNames) directly.

// toDict switches the object from shape mode to dictionary mode, moving the names and the slots to
// values and propNames. It does nothing if the object is already in dictionary mode.
func (o *baseObject) toDict() {
	if o.dict() {
		return
	}
	n := 0
	if o.shape != nil {
		n = o.shape.n
	}
	values := make(map[unistring.String]Value, n+1)
	var names []unistring.String
	if n > 0 {
		// shape.names is shared and immutable, so it must be copied.
		names = make([]unistring.String, n, n+1)
		copy(names, o.shape.names)
		for i, name := range names {
			values[name] = *o.shapeSlot(i)
		}
	}
	x := o.ensureExtra()
	x.values = values
	o.dictionary = true
	x.propNames = names
	x.lastSortedPropLen, x.idxPropCount = 0, 0
	o.clearShapeSlots()
}

// ownGet returns the raw own string-keyed slot. exists distinguishes an absent property from a slot
// holding nil (a "white hole" left by a deleted template property).
func (o *baseObject) ownGet(name unistring.String) (v Value, exists bool) {
	if o.dict() {
		v, exists = o.extra().values[name]
		return
	}
	if i := o.shape.lookup(name); i >= 0 {
		return *o.shapeSlot(i), true
	}
	return Value{}, false
}

// ownProp returns the raw own string-keyed slot, or nil if there is none.
func (o *baseObject) ownProp(name unistring.String) Value {
	if o.dict() {
		return o.extra().values[name]
	}
	if i := o.shape.lookup(name); i >= 0 {
		return *o.shapeSlot(i)
	}
	return Value{}
}

// ownSet stores v in the slot of name without touching the property order. Use ownAdd for new properties.
func (o *baseObject) ownSet(name unistring.String, v Value) {
	if !o.dict() {
		// A nil value (white hole) only exists in dictionary mode.
		if i := o.shape.lookup(name); i >= 0 && !isEmptyValue(v) {
			*o.shapeSlot(i) = v
			return
		}
		o.toDict()
	}
	o.extra().values[name] = v
}

// ownAdd stores v in the slot of name and appends name to the property order. The property must not exist.
func (o *baseObject) ownAdd(name unistring.String, v Value) {
	if !o.dict() {
		if o.addSlot(name, v) {
			return
		}
		o.toDict()
	}
	x := o.extra()
	x.values[name] = v
	names := copyNamesIfNeeded(x.propNames, 1)
	x.propNames = append(names, name)
}

// addSlot appends a new property in shape mode. It returns false (without modifying the object) if the object
// has to be demoted to dictionary mode instead.
func (o *baseObject) addSlot(name unistring.String, v Value) bool {
	n := 0
	if o.shape != nil {
		n = o.shape.n
	}
	if n >= shapeMaxProps || isEmptyValue(v) || o.val == nil || isArrayIdxName(name) {
		return false
	}
	next := o.val.runtime.shapes.child(o.shape, name)
	if next == nil {
		return false
	}
	if uint(n) < uint(len(o.inl)) {
		o.inl[n] = v
	} else {
		if o.val.aux == nil {
			p := new(struct {
				objectAux
				data shapeOverflow
			})
			p.overflow = &p.data
			o.val.aux = &p.objectAux
		} else if o.val.aux.overflow == nil {
			o.val.aux.overflow = new(shapeOverflow)
		}
		overflow := o.val.aux.overflow
		if overflow.slots == nil {
			overflow.slots = overflow.inl[:0]
		}
		i := n - len(o.inl)
		if i < len(overflow.slots) {
			overflow.slots[i] = v
		} else {
			overflow.slots = append(overflow.slots, v)
			if i == len(overflow.inl) {
				// The backing slice has moved away from the embedded slots.
				clear(overflow.inl[:])
			}
		}
	}
	o.shape = next
	return true
}

// initShapeSlots installs a fully built shape and copies values into the
// slots, allocating the overflow block at its final size instead of growing
// it slot by slot through addSlot. The object must be a fresh shape-mode
// object with no properties, len(values) must equal shape.n, and every value
// must be a plain data value (default attributes), exactly as a sequence of
// addSlot calls would have stored them.
func (o *baseObject) initShapeSlots(shape *shape, values []Value) {
	o.shape = shape
	n := copy(o.inl[:], values)
	if n == len(values) {
		return
	}
	if o.val.aux == nil {
		p := new(struct {
			objectAux
			data shapeOverflow
		})
		p.overflow = &p.data
		o.val.aux = &p.objectAux
	} else if o.val.aux.overflow == nil {
		o.val.aux.overflow = new(shapeOverflow)
	}
	overflow := o.val.aux.overflow
	rest := values[n:]
	if len(rest) <= len(overflow.inl) {
		// Few enough values to live in the embedded slots, like the first
		// addSlot-grown overflow block.
		overflow.slots = overflow.inl[:len(rest)]
	} else {
		overflow.slots = make([]Value, len(rest))
	}
	copy(overflow.slots, rest)
}

// ownNames returns the property names in the current (not necessarily normalised) order.
// The result must not be modified.
func (o *baseObject) ownNames() []unistring.String {
	if o.dict() {
		return o.extra().propNames
	}
	if o.shape == nil {
		return nil
	}
	return o.shape.names
}

// ownNameAt returns the name at position i of the property order.
func (o *baseObject) ownNameAt(i int) unistring.String {
	if o.dict() {
		return o.extra().propNames[i]
	}
	return o.shape.names[i]
}

// ownNamesForIter returns the names for an iteration. In dictionary mode they are marked for copy-on-write.
// In shape mode they are immutable (len == cap), so nothing has to be done.
func (o *baseObject) ownNamesForIter() []unistring.String {
	if o.dict() {
		o.extra().propNames = prepareNamesForCopy(o.extra().propNames)
		return o.extra().propNames
	}
	return o.ownNames()
}

// ownInitNames sets the property order to a copy of names unless it has already been initialised.
func (o *baseObject) ownInitNames(names []unistring.String) {
	o.toDict()
	if o.extra().propNames == nil {
		o.extra().propNames = append(([]unistring.String)(nil), names...)
	}
}

// ownMoveLastToFront makes the most recently added property name the first one.
func (o *baseObject) ownMoveLastToFront() {
	o.toDict()
	x := o.extra()
	if n := len(x.propNames); n > 1 {
		last := x.propNames[n-1]
		copy(x.propNames[1:], x.propNames)
		x.propNames[0] = last
	}
}

func (o *baseObject) className() string {
	return o.class.String()
}

func (o *baseObject) typeOf() String {
	return stringObjectC
}

func (o *baseObject) hasPropertyStr(name unistring.String) bool {
	if o.val.self.hasOwnPropertyStr(name) {
		return true
	}
	if o.prototype != nil {
		return o.prototype.self.hasPropertyStr(name)
	}
	return false
}

func (o *baseObject) hasPropertyIdx(idx valueInt) bool {
	return o.val.self.hasPropertyStr(idx.string())
}

func (o *baseObject) hasPropertySym(s *Symbol) bool {
	if o.hasOwnPropertySym(s) {
		return true
	}
	if o.prototype != nil {
		return o.prototype.self.hasPropertySym(s)
	}
	return false
}

func (o *baseObject) getWithOwnProp(prop, p, receiver Value) Value {
	if isEmptyValue(prop) && o.prototype != nil {
		if isEmptyValue(receiver) {
			return o.prototype.get(p, valObj(o.val))
		}
		return o.prototype.get(p, receiver)
	}
	if prop, ok := asProp(prop); ok {
		if isEmptyValue(receiver) {
			return prop.get(valObj(o.val))
		}
		return prop.get(receiver)
	}
	return prop
}

func (o *baseObject) getStrWithOwnProp(prop Value, name unistring.String, receiver Value) Value {
	if isEmptyValue(prop) && o.prototype != nil {
		if isEmptyValue(receiver) {
			return o.prototype.self.getStr(name, valObj(o.val))
		}
		return o.prototype.self.getStr(name, receiver)
	}
	if prop, ok := asProp(prop); ok {
		if isEmptyValue(receiver) {
			return prop.get(valObj(o.val))
		}
		return prop.get(receiver)
	}
	return prop
}

func (o *baseObject) getIdx(idx valueInt, receiver Value) Value {
	return o.val.self.getStr(idx.string(), receiver)
}

func (o *baseObject) getSym(s *Symbol, receiver Value) Value {
	return o.getWithOwnProp(o.getOwnPropSym(s), valSym(s), receiver)
}

func (o *baseObject) getStr(name unistring.String, receiver Value) Value {
	prop := o.ownProp(name)
	if isEmptyValue(prop) {
		if o.prototype != nil {
			if isEmptyValue(receiver) {
				return o.prototype.self.getStr(name, valObj(o.val))
			}
			return o.prototype.self.getStr(name, receiver)
		}
	}
	if prop, ok := asProp(prop); ok {
		if isEmptyValue(receiver) {
			return prop.get(valObj(o.val))
		}
		return prop.get(receiver)
	}
	return prop
}

func (o *baseObject) hasAndGetStr(name unistring.String, receiver Value) (Value, bool) {
	prop := o.ownProp(name)
	if !isEmptyValue(prop) {
		if vp, ok := asProp(prop); ok {
			if vp.getterFunc == nil {
				// own data property: reading it is not observable and implies HasProperty.
				return nilSafe(vp.value), true
			}
			// accessor: Get may run user code, with the same receiver semantics as getStr
			if isEmptyValue(receiver) {
				receiver = valObj(o.val)
			}
			return vp.get(receiver), true
		}
		return prop, true
	}
	// own property is absent: walk the prototype chain, fusing has+get per level.
	// The recursion must go through o.prototype.self so that overrides in embedding types
	// (e.g. lazily materialising objects) are correctly dispatched. Note, the receiver is
	// substituted at the first hop, mirroring getStr's prototype walk.
	if o.prototype != nil {
		if isEmptyValue(receiver) {
			receiver = valObj(o.val)
		}
		return o.prototype.self.hasAndGetStr(name, receiver)
	}
	return Value{}, false
}

// hasAndGetOwnStr implements the hasAndGetStr fast path for objects whose own property lookup must
// go through their getOwnPropStr override (e.g. properties served from Go structures, recomputed
// properties such as array 'length', or lazily materialised properties).
// own must be the result of o.getOwnPropStr(name).
func (o *baseObject) hasAndGetOwnStr(name unistring.String, own Value, receiver Value) (Value, bool) {
	if !isEmptyValue(own) {
		if vp, ok := asProp(own); ok {
			if vp.getterFunc == nil {
				return nilSafe(vp.value), true
			}
			if isEmptyValue(receiver) {
				receiver = valObj(o.val)
			}
			return vp.get(receiver), true
		}
		return own, true
	}
	if o.prototype != nil {
		if isEmptyValue(receiver) {
			receiver = valObj(o.val)
		}
		return o.prototype.self.hasAndGetStr(name, receiver)
	}
	return Value{}, false
}

func (o *baseObject) getOwnPropIdx(idx valueInt) Value {
	return o.val.self.getOwnPropStr(idx.string())
}

func (o *baseObject) getOwnPropSym(s *Symbol) Value {
	if sv := o.symVals(); sv != nil {
		return sv.get(valSym(s))
	}
	return Value{}
}

func (o *baseObject) getOwnPropStr(name unistring.String) Value {
	return o.ownProp(name)
}

func (o *baseObject) checkDeleteProp(name unistring.String, prop *valueProperty, throw bool) bool {
	if !prop.configurable {
		if throw {
			r := o.val.runtime
			panic(r.NewTypeError("Cannot delete property '%s' of %s", name, r.objectproto_toString(FunctionCall{This: valObj(o.val)})))
		}
		return false
	}
	return true
}

func (o *baseObject) checkDelete(name unistring.String, val Value, throw bool) bool {
	if val, ok := asProp(val); ok {
		return o.checkDeleteProp(name, val, throw)
	}
	return true
}

func (o *baseObject) _delete(name unistring.String) {
	if !o.dict() {
		s := o.shape
		i := s.lookup(name)
		if i < 0 {
			return
		}
		if i == s.n-1 {
			// removing the last added property is just a step back in the transition tree
			*o.shapeSlot(i) = Value{}
			o.shape = s.parent
			return
		}
		if i == s.n-2 && o.deleteSecondToLast(s, i) {
			return
		}
		o.toDict()
	}
	x := o.extra()
	delete(x.values, name)
	for i, n := range x.propNames {
		if n == name {
			names := x.propNames
			if namesMarkedForCopy(names) {
				newNames := make([]unistring.String, len(names)-1, shrinkCap(len(names), cap(names)))
				copy(newNames, names[:i])
				copy(newNames[i:], names[i+1:])
				x.propNames = newNames
			} else {
				copy(names[i:], names[i+1:])
				names[len(names)-1] = ""
				x.propNames = names[:len(names)-1]
			}
			if i < x.lastSortedPropLen {
				x.lastSortedPropLen--
				if i < x.idxPropCount {
					x.idxPropCount--
				}
			}
			break
		}
	}
}

// deleteSecondToLast removes the property at slot i == s.n-2 while staying in shape mode: the last property
// moves into the freed slot and the object takes the shape prefix(i) + [last name]. Only the last property
// moves, so the enumeration order of the remaining properties is preserved. The raw slot value (including a
// *valueProperty) moves unchanged. It returns false (without modifying the object) if the object has to be
// demoted to dictionary mode instead.
func (o *baseObject) deleteSecondToLast(s *shape, i int) bool {
	if o.val == nil {
		return false
	}
	// After a sparse-array migration an iterator may still refer to a pre-migration copy that keeps the
	// old shape while sharing the slot storage, so moving a slot value would corrupt what it reads.
	if o.class == classArray {
		return false
	}
	// Objects with auxiliary state (symbol properties, private elements or dictionary-era name lists)
	// stay on the established demotion path.
	if o.extra() != nil {
		return false
	}
	last := s.n - 1
	lastVal := *o.shapeSlot(last)
	if isEmptyValue(lastVal) {
		return false
	}
	prefix := s.parent
	for prefix != nil && prefix.n > i {
		prefix = prefix.parent
	}
	if prefix == nil {
		return false
	}
	next := o.val.runtime.shapes.child(prefix, s.name)
	if next == nil {
		return false
	}
	*o.shapeSlot(i) = lastVal
	*o.shapeSlot(last) = Value{}
	o.shape = next
	return true
}

func (o *baseObject) deleteIdx(idx valueInt, throw bool) bool {
	return o.val.self.deleteStr(idx.string(), throw)
}

func (o *baseObject) deleteSym(s *Symbol, throw bool) bool {
	if sv := o.symVals(); sv != nil {
		if val := sv.get(valSym(s)); !isEmptyValue(val) {
			if !o.checkDelete(s.descriptiveString().string(), val, throw) {
				return false
			}
			sv.remove(valSym(s))
		}
	}
	return true
}

func (o *baseObject) deleteStr(name unistring.String, throw bool) bool {
	if val, exists := o.ownGet(name); exists {
		if !o.checkDelete(name, val, throw) {
			return false
		}
		o._delete(name)
	}
	return true
}

func (o *baseObject) setProto(proto *Object, throw bool) bool {
	current := o.prototype
	if current.SameAs(valObj(proto)) {
		return true
	}
	// 10.4.7 Immutable Prototype Exotic Objects
	// Object.prototype seems like the only immutable prototype exotic object
	if o.val == o.val.runtime.global.ObjectPrototype {
		o.val.runtime.typeErrorResult(throw, "Immutable prototype object 'Object.prototype' cannot have their prototype set")
		return false
	}
	if !o.extensible {
		o.val.runtime.typeErrorResult(throw, "%s is not extensible", o.val)
		return false
	}
	for p := proto; p != nil; p = p.self.proto() {
		if p.SameAs(valObj(o.val)) {
			o.val.runtime.typeErrorResult(throw, "Cyclic __proto__ value")
			return false
		}
		if _, ok := p.self.(*proxyObject); ok {
			break
		}
	}
	o.prototype = proto
	return true
}

func (o *baseObject) setOwnStr(name unistring.String, val Value, throw bool) bool {
	ownDesc := o.ownProp(name)
	if isEmptyValue(ownDesc) {
		if proto := o.prototype; proto != nil {
			// we know it's foreign because prototype loops are not allowed
			if res, handled := proto.self.setForeignStr(name, val, valObj(o.val), throw); handled {
				return res
			}
		}
		// new property
		if !o.extensible {
			o.val.runtime.typeErrorResult(throw, "Cannot add property %s, object is not extensible", name)
			return false
		} else {
			o.ownAdd(name, val)
		}
		return true
	}
	if prop, ok := asProp(ownDesc); ok {
		if !prop.isWritable() {
			o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
			return false
		} else {
			prop.set(valObj(o.val), val)
		}
	} else {
		o.ownSet(name, val)
	}
	return true
}

func (o *baseObject) setOwnIdx(idx valueInt, val Value, throw bool) bool {
	return o.val.self.setOwnStr(idx.string(), val, throw)
}

func (o *baseObject) setOwnSym(name *Symbol, val Value, throw bool) bool {
	var ownDesc Value
	if sv := o.symVals(); sv != nil {
		ownDesc = sv.get(valSym(name))
	}
	if isEmptyValue(ownDesc) {
		if proto := o.prototype; proto != nil {
			// we know it's foreign because prototype loops are not allowed
			if res, handled := proto.self.setForeignSym(name, val, valObj(o.val), throw); handled {
				return res
			}
		}
		// new property
		if !o.extensible {
			o.val.runtime.typeErrorResult(throw, "Cannot add property %s, object is not extensible", name)
			return false
		} else {
			o.ensureSymVals().set(valSym(name), val)
		}
		return true
	}
	if prop, ok := asProp(ownDesc); ok {
		if !prop.isWritable() {
			o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
			return false
		} else {
			prop.set(valObj(o.val), val)
		}
	} else {
		o.symVals().set(valSym(name), val)
	}
	return true
}

func (o *baseObject) _setForeignStr(name unistring.String, prop, val, receiver Value, throw bool) (bool, bool) {
	if !isEmptyValue(prop) {
		if prop, ok := asProp(prop); ok {
			if !prop.isWritable() {
				o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
				return false, true
			}
			if prop.setterFunc != nil {
				prop.set(receiver, val)
				return true, true
			}
		}
	} else {
		if proto := o.prototype; proto != nil {
			if !identical(receiver, valObj(proto)) {
				return proto.self.setForeignStr(name, val, receiver, throw)
			}
			return proto.self.setOwnStr(name, val, throw), true
		}
	}
	return false, false
}

func (o *baseObject) _setForeignIdx(idx valueInt, prop, val, receiver Value, throw bool) (bool, bool) {
	if !isEmptyValue(prop) {
		if prop, ok := asProp(prop); ok {
			if !prop.isWritable() {
				o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%d'", idx)
				return false, true
			}
			if prop.setterFunc != nil {
				prop.set(receiver, val)
				return true, true
			}
		}
	} else {
		if proto := o.prototype; proto != nil {
			if !identical(receiver, valObj(proto)) {
				return proto.self.setForeignIdx(idx, val, receiver, throw)
			}
			return proto.self.setOwnIdx(idx, val, throw), true
		}
	}
	return false, false
}

func (o *baseObject) setForeignStr(name unistring.String, val, receiver Value, throw bool) (bool, bool) {
	return o._setForeignStr(name, o.ownProp(name), val, receiver, throw)
}

func (o *baseObject) setForeignIdx(name valueInt, val, receiver Value, throw bool) (bool, bool) {
	if idx := toIdx(name); idx != math.MaxUint32 {
		o.ensurePropOrder()
		if o.idxProps() == 0 {
			return o._setForeignIdx(name, Value{}, val, receiver, throw)
		}
	}
	return o.setForeignStr(name.string(), val, receiver, throw)
}

func (o *baseObject) setForeignSym(name *Symbol, val, receiver Value, throw bool) (bool, bool) {
	var prop Value
	if sv := o.symVals(); sv != nil {
		prop = sv.get(valSym(name))
	}
	if !isEmptyValue(prop) {
		if prop, ok := asProp(prop); ok {
			if !prop.isWritable() {
				o.val.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
				return false, true
			}
			if prop.setterFunc != nil {
				prop.set(receiver, val)
				return true, true
			}
		}
	} else {
		if proto := o.prototype; proto != nil {
			if !identical(receiver, valObj(o.val)) {
				return proto.self.setForeignSym(name, val, receiver, throw)
			}
			return proto.self.setOwnSym(name, val, throw), true
		}
	}
	return false, false
}

func (o *baseObject) hasOwnPropertySym(s *Symbol) bool {
	if sv := o.symVals(); sv != nil {
		return sv.has(valSym(s))
	}
	return false
}

func (o *baseObject) hasOwnPropertyStr(name unistring.String) bool {
	_, exists := o.ownGet(name)
	return exists
}

func (o *baseObject) hasOwnPropertyIdx(idx valueInt) bool {
	return o.val.self.hasOwnPropertyStr(idx.string())
}

func (r *Runtime) isCompatiblePropertyDescriptor(name unistring.String, getName func() unistring.String, extensible bool, desc *PropertyDescriptor, current *valueProperty, throw bool) bool {
	if current == nil {
		if !extensible && throw {
			if getName != nil {
				name = getName()
			}
			panic(r.NewTypeError("Cannot define property %s, object is not extensible", name))
		}
		return extensible
	}

	if !current.configurable {
		if desc.Configurable == FLAG_TRUE {
			goto reject
		}

		if desc.Enumerable != FLAG_NOT_SET && desc.Enumerable.Bool() != current.enumerable {
			goto reject
		}

		if !desc.IsGeneric() && desc.IsAccessor() != current.accessor {
			goto reject
		}

		if current.accessor {
			if !isEmptyValue(desc.Getter) {
				if !(isUndefinedValue(desc.Getter) && current.getterFunc == nil) && !desc.Getter.SameAs(valObj(current.getterFunc)) {
					goto reject
				}
			}

			if !isEmptyValue(desc.Setter) {
				if !(isUndefinedValue(desc.Setter) && current.setterFunc == nil) && !desc.Setter.SameAs(valObj(current.setterFunc)) {
					goto reject
				}
			}
		} else {
			if !current.writable {
				if desc.Writable == FLAG_TRUE {
					goto reject
				}
				if !isEmptyValue(desc.Value) {
					if !desc.Value.SameAs(current.value) {
						goto reject
					}
				}
			}
		}
	}
	return true
reject:
	if throw {
		if getName != nil {
			name = getName()
		}
		panic(r.NewTypeError("Cannot redefine property: %s", name))
	}
	return false
}

func (o *baseObject) _defineOwnProperty(name unistring.String, getName func() unistring.String, existingValue Value, descr PropertyDescriptor, throw bool) (val Value, ok bool) {
	var existing *valueProperty
	if !isEmptyValue(existingValue) {
		existing = propToValueProp(existingValue)
	}
	if !o.val.runtime.isCompatiblePropertyDescriptor(name, getName, o.extensible, &descr, existing, throw) {
		return Value{}, false
	}

	// A plain data descriptor (writable/enumerable/configurable, with a
	// value) is stored as the bare value; return it before allocating a
	// valueProperty that would only be discarded. This is the shape used
	// by CreateDataProperty, which the array builtins issue per element.
	if descr.Writable == FLAG_TRUE && descr.Enumerable == FLAG_TRUE && descr.Configurable == FLAG_TRUE && !isEmptyValue(descr.Value) {
		return descr.Value, true
	}

	if existing == nil {
		existing = &valueProperty{}
	}

	if descr.Writable != FLAG_NOT_SET {
		existing.writable = descr.Writable.Bool()
	}
	if descr.Enumerable != FLAG_NOT_SET {
		existing.enumerable = descr.Enumerable.Bool()
	}
	if descr.Configurable != FLAG_NOT_SET {
		existing.configurable = descr.Configurable.Bool()
	}

	if !isEmptyValue(descr.Value) {
		existing.value = descr.Value
		existing.getterFunc = nil
		existing.setterFunc = nil
	}

	if !isEmptyValue(descr.Value) || descr.Writable != FLAG_NOT_SET {
		existing.accessor = false
	}

	if !isEmptyValue(descr.Getter) {
		existing.getterFunc = propGetter(valObj(o.val), descr.Getter, o.val.runtime)
		existing.value = Value{}
		existing.accessor = true
	}

	if !isEmptyValue(descr.Setter) {
		existing.setterFunc = propSetter(valObj(o.val), descr.Setter, o.val.runtime)
		existing.value = Value{}
		existing.accessor = true
	}

	if !existing.accessor && isEmptyValue(existing.value) {
		existing.value = _undefined
	}

	return valProp(existing), true
}

func (o *baseObject) defineOwnPropertyStr(name unistring.String, descr PropertyDescriptor, throw bool) bool {
	existingVal := o.ownProp(name)
	if v, ok := o._defineOwnProperty(name, nil, existingVal, descr, throw); ok {
		if isEmptyValue(existingVal) {
			o.ownAdd(name, v)
		} else {
			o.ownSet(name, v)
		}
		return true
	}
	return false
}

func (o *baseObject) defineOwnPropertyIdx(idx valueInt, desc PropertyDescriptor, throw bool) bool {
	return o.val.self.defineOwnPropertyStr(idx.string(), desc, throw)
}

func (o *baseObject) defineOwnPropertySym(s *Symbol, descr PropertyDescriptor, throw bool) bool {
	var existingVal Value
	if sv := o.symVals(); sv != nil {
		existingVal = sv.get(valSym(s))
	}
	if v, ok := o._defineOwnProperty("", func() unistring.String { return s.descriptiveString().string() }, existingVal, descr, throw); ok {
		o.ensureSymVals().set(valSym(s), v)
		return true
	}
	return false
}

func (o *baseObject) _put(name unistring.String, v Value) {
	if _, exists := o.ownGet(name); !exists {
		o.ownAdd(name, v)
	} else {
		o.ownSet(name, v)
	}
}

func valueProp(value Value, writable, enumerable, configurable bool) Value {
	if writable && enumerable && configurable {
		return value
	}
	return valProp(&valueProperty{
		value:        value,
		writable:     writable,
		enumerable:   enumerable,
		configurable: configurable,
	})
}

func (o *baseObject) _putProp(name unistring.String, value Value, writable, enumerable, configurable bool) Value {
	prop := valueProp(value, writable, enumerable, configurable)
	o._put(name, prop)
	return prop
}

func (o *baseObject) _putSym(s *Symbol, prop Value) {
	o.ensureSymVals().set(valSym(s), prop)
}

func (o *baseObject) getPrivateEnv(typ *privateEnvType, create bool) *privateElements {
	var env *privateElements
	if x := o.extra(); x != nil {
		env = x.privateElements[typ]
	}
	if env != nil && create {
		panic(o.val.runtime.NewTypeError("Private fields for the class have already been set"))
	}
	if env == nil && create {
		env = &privateElements{
			fields: make([]Value, typ.numFields),
		}
		x := o.ensureExtra()
		if x.privateElements == nil {
			x.privateElements = make(map[*privateEnvType]*privateElements)
		}
		x.privateElements[typ] = env
	}
	return env
}

func (o *Object) tryPrimitive(methodName unistring.String) Value {
	if method, ok := asObject(o.self.getStr(methodName, Value{})); ok {
		if call, ok := method.self.assertCallable(); ok {
			v := call(FunctionCall{
				This: valObj(o),
			})
			if _, fail := asObject(v); !fail {
				return v
			}
		}
	}
	return Value{}
}

func (o *Object) ordinaryToPrimitiveNumber() Value {
	if v := o.tryPrimitive("valueOf"); !isEmptyValue(v) {
		return v
	}

	if v := o.tryPrimitive("toString"); !isEmptyValue(v) {
		return v
	}

	panic(o.runtime.NewTypeError("Could not convert %v to primitive", o.self))
}

func (o *Object) ordinaryToPrimitiveString() Value {
	if v := o.tryPrimitive("toString"); !isEmptyValue(v) {
		return v
	}

	if v := o.tryPrimitive("valueOf"); !isEmptyValue(v) {
		return v
	}

	panic(o.runtime.NewTypeError("Could not convert %v (%T) to primitive", o.self, o.self))
}

func (o *Object) tryExoticToPrimitive(hint Value) Value {
	exoticToPrimitive := toMethod(o.self.getSym(SymToPrimitive, Value{}))
	if exoticToPrimitive != nil {
		ret := exoticToPrimitive(FunctionCall{
			This:      valObj(o),
			Arguments: []Value{hint},
		})
		if _, fail := asObject(ret); !fail {
			return ret
		}
		panic(o.runtime.NewTypeError("Cannot convert object to primitive value"))
	}
	return Value{}
}

func (o *Object) toPrimitiveNumber() Value {
	if v := o.tryExoticToPrimitive(hintNumber); !isEmptyValue(v) {
		return v
	}

	return o.ordinaryToPrimitiveNumber()
}

func (o *Object) toPrimitiveString() Value {
	if v := o.tryExoticToPrimitive(hintString); !isEmptyValue(v) {
		return v
	}

	return o.ordinaryToPrimitiveString()
}

func (o *Object) toPrimitive() Value {
	if v := o.tryExoticToPrimitive(hintDefault); !isEmptyValue(v) {
		return v
	}
	return o.ordinaryToPrimitiveNumber()
}

func (o *baseObject) assertCallable() (func(FunctionCall) Value, bool) {
	return nil, false
}

func (o *baseObject) vmCall(vm *vm, _ int) {
	panic(vm.r.NewTypeError("Not a function: %s", o.val.toString()))
}

func (o *baseObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return nil
}

func (o *baseObject) proto() *Object {
	return o.prototype
}

func (o *baseObject) isExtensible() bool {
	return o.extensible
}

func (o *baseObject) preventExtensions(bool) bool {
	o.extensible = false
	return true
}

func (o *baseObject) sortLen() int {
	return toIntStrict(toLength(o.val.self.getStr("length", Value{})))
}

func (o *baseObject) sortGet(i int) Value {
	return o.val.self.getIdx(valueInt(i), Value{})
}

func (o *baseObject) swap(i int, j int) {
	ii := valueInt(i)
	jj := valueInt(j)

	x := o.val.self.getIdx(ii, Value{})
	y := o.val.self.getIdx(jj, Value{})

	o.val.self.setOwnIdx(ii, y, false)
	o.val.self.setOwnIdx(jj, x, false)
}

func (o *baseObject) export(ctx *objectExportCtx) interface{} {
	if v, exists := ctx.get(o.val); exists {
		return v
	}
	keys := o.stringKeys(false, nil)
	m := make(map[string]interface{}, len(keys))
	ctx.put(o.val, m)
	for _, itemName := range keys {
		itemNameStr := itemName.String()
		v := o.val.self.getStr(itemName.string(), Value{})
		if !isEmptyValue(v) {
			m[itemNameStr] = exportValue(v, ctx)
		} else {
			m[itemNameStr] = nil
		}
	}

	return m
}

func (o *baseObject) exportType() reflect.Type {
	return reflectTypeMap
}

func genericExportToMap(o *Object, dst reflect.Value, typ reflect.Type, ctx *objectExportCtx) error {
	dst.Set(reflect.MakeMap(typ))
	ctx.putTyped(o, typ, dst.Interface())
	keyTyp := typ.Key()
	elemTyp := typ.Elem()
	needConvertKeys := !reflectTypeString.AssignableTo(keyTyp)
	iter := &enumerableIter{
		o:       o,
		wrapped: o.self.iterateStringKeys(),
	}
	r := o.runtime
	for item, next := iter.next(); next != nil; item, next = next() {
		var kv reflect.Value
		var err error
		if needConvertKeys {
			kv = reflect.New(keyTyp).Elem()
			err = r.toReflectValue(item.name, kv, ctx)
			if err != nil {
				return fmt.Errorf("could not convert map key %s to %v: %w", item.name.String(), typ, err)
			}
		} else {
			kv = reflect.ValueOf(item.name.String())
		}

		ival := o.self.getStr(item.name.string(), Value{})
		if !isEmptyValue(ival) {
			vv := reflect.New(elemTyp).Elem()
			err = r.toReflectValue(ival, vv, ctx)
			if err != nil {
				return fmt.Errorf("could not convert map value %v to %v at key %s: %w", ival, typ, item.name.String(), err)
			}
			dst.SetMapIndex(kv, vv)
		} else {
			dst.SetMapIndex(kv, reflect.Zero(elemTyp))
		}
	}

	return nil
}

func (o *baseObject) exportToMap(m reflect.Value, typ reflect.Type, ctx *objectExportCtx) error {
	return genericExportToMap(o.val, m, typ, ctx)
}

func exportToArrayOrSliceWithIterator(ir *iteratorRecord, o *Object, dst reflect.Value, typ reflect.Type, ctx *objectExportCtx) (err error) {
	r := o.runtime
	if ir != nil {
		var values []Value
		// cannot change (append to) the slice once it's been put into the cache, so we need to know its length beforehand
		err = r.try(func() {
			ir.iterate(func(item Value) {
				values = append(values, item)
			})
		})
		if err != nil {
			return
		}
		if typ.Kind() == reflect.Array {
			if dst.Len() != len(values) {
				return fmt.Errorf("cannot convert an iterable into an array, lengths mismatch (have %d, need %d)", len(values), dst.Len())
			}
		} else {
			dst.Set(reflect.MakeSlice(typ, len(values), len(values)))
		}
		ctx.putTyped(o, typ, dst.Interface())
		for i, val := range values {
			err = r.toReflectValue(val, dst.Index(i), ctx)
			if err != nil {
				return
			}
		}
	} else {
		// array-like
		var lp Value
		if _, ok := o.self.assertCallable(); !ok {
			lp = o.self.getStr("length", Value{})
		}
		if isEmptyValue(lp) {
			return fmt.Errorf("cannot convert %v to %v: not an array or iterable", o, typ)
		}
		l := toIntStrict(toLength(lp))
		if dst.Len() != l {
			if typ.Kind() == reflect.Array {
				return fmt.Errorf("cannot convert an array-like object into an array, lengths mismatch (have %d, need %d)", l, dst.Len())
			}

			dst.Set(reflect.MakeSlice(typ, l, l))
		}
		ctx.putTyped(o, typ, dst.Interface())
		for i := 0; i < l; i++ {
			val := nilSafe(o.self.getIdx(valueInt(i), Value{}))
			err = r.toReflectValue(val, dst.Index(i), ctx)
			if err != nil {
				return
			}
		}
	}
	return
}

func genericExportToArrayOrSlice(o *Object, dst reflect.Value, typ reflect.Type, ctx *objectExportCtx) (err error) {
	r := o.runtime
	ir, err := r.getOptionalIterator(valObj(o), nil)
	if err != nil {
		return err
	}

	return exportToArrayOrSliceWithIterator(ir, o, dst, typ, ctx)
}

func (o *baseObject) exportToArrayOrSlice(dst reflect.Value, typ reflect.Type, ctx *objectExportCtx) error {
	return genericExportToArrayOrSlice(o.val, dst, typ, ctx)
}

type enumerableFlag int

const (
	_ENUM_UNKNOWN enumerableFlag = iota
	_ENUM_FALSE
	_ENUM_TRUE
)

type propIterItem struct {
	name       Value
	value      Value
	enumerable enumerableFlag
}

// The iterators below return their own next method after every item. A method value allocates a closure, so
// each iterator creates it once (nextFn) and returns the same value for every item.

type objectPropIter struct {
	o         *baseObject
	propNames []unistring.String
	idx       int
	nextFn    iterNextFunc
}

func (i *objectPropIter) iter() iterNextFunc {
	if i.nextFn == nil {
		i.nextFn = i.next
	}
	return i.nextFn
}

// forInSeenSetThreshold is the number of names examined at deeper
// prototype levels (yielded or skipped as duplicates) above which
// recursivePropIter upgrades its visited-name list to a hash set.
// Below it, a linear scan of the list is cheaper than building a set,
// and the common case (a short prototype chain over an object whose
// own names dominate) never allocates the set at all.
const forInSeenSetThreshold = 128

type recursivePropIter struct {
	o   objectImpl
	cur iterNextFunc
	// seen holds the names yielded so far, in yield order. A name can
	// only repeat across different levels of the prototype chain (each
	// level yields its own names, which are unique), so membership is
	// only consulted once iteration has moved past the first object
	// (deep). seenSet is the same set in hash form, built lazily once
	// the number of names examined at deeper levels (deepCount,
	// duplicates included) grows past forInSeenSetThreshold: a chain
	// of small prototypes (the common case, e.g. Object.prototype
	// alone) never pays for a set. For a host-supplied dynamicObject
	// the set is built eagerly instead, because its Keys() is not
	// guaranteed to be duplicate-free (see enumerateRecursive).
	seen      []unistring.String
	seenSet   map[unistring.String]struct{}
	deep      bool
	deepCount int
	nextFn    iterNextFunc
}

func (i *recursivePropIter) iter() iterNextFunc {
	if i.nextFn == nil {
		i.nextFn = i.next
	}
	return i.nextFn
}

type enumerableIter struct {
	o       *Object
	wrapped iterNextFunc
	nextFn  iterNextFunc
}

func (i *enumerableIter) iter() iterNextFunc {
	if i.nextFn == nil {
		i.nextFn = i.next
	}
	return i.nextFn
}

func (i *enumerableIter) next() (propIterItem, iterNextFunc) {
	for {
		var item propIterItem
		item, i.wrapped = i.wrapped()
		if i.wrapped == nil {
			return item, nil
		}
		if item.enumerable == _ENUM_FALSE {
			continue
		}
		if item.enumerable == _ENUM_UNKNOWN {
			var prop Value
			if isEmptyValue(item.value) {
				prop = i.o.getOwnProp(item.name)
			} else {
				prop = item.value
			}
			if isEmptyValue(prop) {
				continue
			}
			if prop, ok := asProp(prop); ok {
				if !prop.enumerable {
					continue
				}
			}
		}
		return item, i.iter()
	}
}

func (i *recursivePropIter) next() (propIterItem, iterNextFunc) {
	for {
		var item propIterItem
		item, i.cur = i.cur()
		if i.cur == nil {
			if proto := i.o.proto(); proto != nil {
				i.cur = proto.self.iterateStringKeys()
				i.o = proto.self
				i.deep = true
				continue
			}
			return propIterItem{}, nil
		}
		name := item.name.string()
		if i.seenSet != nil {
			if _, exists := i.seenSet[name]; exists {
				continue
			}
			i.seenSet[name] = struct{}{}
			return item, i.iter()
		}
		if i.deep {
			dup := slices.Contains(i.seen, name)
			// Count every name examined at deeper levels, duplicates
			// included: a level whose names are all shadowed would
			// otherwise never reach the threshold and would pay a
			// linear scan of seen for every name.
			i.deepCount++
			if i.deepCount > forInSeenSetThreshold {
				i.seenSet = make(map[unistring.String]struct{}, len(i.seen)+1)
				for _, n := range i.seen {
					i.seenSet[n] = struct{}{}
				}
				if dup {
					continue
				}
				i.seenSet[name] = struct{}{}
				return item, i.iter()
			}
			if dup {
				continue
			}
		}
		i.seen = append(i.seen, name)
		return item, i.iter()
	}
}

func enumerateRecursive(o *Object) iterNextFunc {
	it := &recursivePropIter{
		o:   o.self,
		cur: o.self.iterateStringKeys(),
	}
	if _, ok := o.self.(*dynamicObject); ok {
		// The DynamicObject interface explicitly does not check the
		// keys returned by Keys() for duplicates, so the first level
		// cannot rely on per-level uniqueness like every built-in
		// object type does. Use the hash set from the start, as the
		// previous map-based visited tracking did.
		it.seenSet = make(map[unistring.String]struct{})
	}
	return (&enumerableIter{
		o:       o,
		wrapped: it.iter(),
	}).iter()
}

func (i *objectPropIter) next() (propIterItem, iterNextFunc) {
	for i.idx < len(i.propNames) {
		name := i.propNames[i.idx]
		i.idx++
		prop := i.o.ownProp(name)
		if !isEmptyValue(prop) {
			return propIterItem{name: valStr(stringValueFromRaw(name)), value: prop}, i.iter()
		}
	}
	clearNamesCopyMarker(i.propNames)
	return propIterItem{}, nil
}

var copyMarker = unistring.String(" ")

// Set a copy-on-write flag so that any subsequent modifications of anything below the current length
// trigger a copy.
// The marker is a special value put at the index position of cap-1. Capacity is set so that the marker is
// beyond the current length (therefore invisible to normal slice operations).
// This function is called before an iteration begins to avoid copying of the names array if
// there are no modifications within the iteration.
// Note that the copying also occurs in two cases: nested iterations (on the same object) and
// iterations after a previously abandoned iteration (because there is currently no mechanism to close an
// iterator). It is still better than copying every time.
func prepareNamesForCopy(names []unistring.String) []unistring.String {
	if len(names) == 0 {
		return names
	}
	if namesMarkedForCopy(names) || cap(names) == len(names) {
		var newcap int
		if cap(names) == len(names) {
			newcap = growCap(len(names)+1, len(names), cap(names))
		} else {
			newcap = cap(names)
		}
		newNames := make([]unistring.String, len(names), newcap)
		copy(newNames, names)
		names = newNames
	}
	names[cap(names)-1 : cap(names)][0] = copyMarker
	return names
}

func namesMarkedForCopy(names []unistring.String) bool {
	return cap(names) > len(names) && names[cap(names)-1 : cap(names)][0] == copyMarker
}

func clearNamesCopyMarker(names []unistring.String) {
	if cap(names) > len(names) {
		names[cap(names)-1 : cap(names)][0] = ""
	}
}

func copyNamesIfNeeded(names []unistring.String, extraCap int) []unistring.String {
	if namesMarkedForCopy(names) && len(names)+extraCap >= cap(names) {
		var newcap int
		newsize := len(names) + extraCap + 1
		if newsize > cap(names) {
			newcap = growCap(newsize, len(names), cap(names))
		} else {
			newcap = cap(names)
		}
		newNames := make([]unistring.String, len(names), newcap)
		copy(newNames, names)
		return newNames
	}
	return names
}

func (o *baseObject) iterateStringKeys() iterNextFunc {
	o.ensurePropOrder()
	propNames := o.ownNamesForIter()
	return (&objectPropIter{
		o:         o,
		propNames: propNames,
	}).iter()
}

type objectSymbolIter struct {
	iter *orderedMapIter
}

func (i *objectSymbolIter) next() (propIterItem, iterNextFunc) {
	entry := i.iter.next()
	if entry != nil {
		return propIterItem{
			name:  entry.key,
			value: entry.value,
		}, i.next
	}
	return propIterItem{}, nil
}

func (o *baseObject) iterateSymbols() iterNextFunc {
	if sv := o.symVals(); sv != nil {
		return (&objectSymbolIter{
			iter: sv.newIter(),
		}).next
	}
	return func() (propIterItem, iterNextFunc) {
		return propIterItem{}, nil
	}
}

type objectAllPropIter struct {
	o      *Object
	curStr iterNextFunc
	nextFn iterNextFunc
}

func (i *objectAllPropIter) iter() iterNextFunc {
	if i.nextFn == nil {
		i.nextFn = i.next
	}
	return i.nextFn
}

func (i *objectAllPropIter) next() (propIterItem, iterNextFunc) {
	item, next := i.curStr()
	if next != nil {
		i.curStr = next
		return item, i.iter()
	}
	return i.o.self.iterateSymbols()()
}

func (o *baseObject) iterateKeys() iterNextFunc {
	return (&objectAllPropIter{
		o:      o.val,
		curStr: o.val.self.iterateStringKeys(),
	}).iter()
}

func (o *baseObject) equal(objectImpl) bool {
	// Rely on parent reference comparison
	return false
}

// hopefully this gets inlined
func (o *baseObject) ensurePropOrder() {
	if x := o.extra(); x != nil && x.lastSortedPropLen < len(x.propNames) {
		o.fixPropOrder()
	}
}

// Reorder property names so that any integer properties are shifted to the beginning of the list
// in ascending order. This is to conform to https://262.ecma-international.org/#sec-ordinaryownpropertykeys.
// Personally I think this requirement is strange. I can sort of understand where they are coming from,
// this way arrays can be specified just as objects with a 'magic' length property. However, I think
// it's safe to assume most devs don't use Objects to store integer properties. Therefore, performing
// property type checks when adding (and potentially looking up) properties would be unreasonable.
// Instead, we keep insertion order and only change it when (if) the properties get enumerated.
func (o *baseObject) fixPropOrder() {
	x := o.extra()
	if x == nil {
		// shape mode without extra state: names never include array indices
		return
	}
	names := x.propNames
	for i := x.lastSortedPropLen; i < len(names); i++ {
		name := names[i]
		if idx := strToArrayIdx(name); idx != math.MaxUint32 {
			k := sort.Search(x.idxPropCount, func(j int) bool {
				return strToArrayIdx(names[j]) >= idx
			})
			if k < i {
				if namesMarkedForCopy(names) {
					newNames := make([]unistring.String, len(names), cap(names))
					copy(newNames[:k], names)
					copy(newNames[k+1:i+1], names[k:i])
					copy(newNames[i+1:], names[i+1:])
					names = newNames
					x.propNames = names
				} else {
					copy(names[k+1:i+1], names[k:i])
				}
				names[k] = name
			}
			x.idxPropCount++
		}
	}
	x.lastSortedPropLen = len(names)
}

func (o *baseObject) stringKeys(all bool, keys []Value) []Value {
	o.ensurePropOrder()
	names := o.ownNames()
	if keys == nil {
		// Pre-size so the appends below do not grow the slice repeatedly.
		keys = make([]Value, 0, len(names))
	}
	if all {
		for _, k := range names {
			keys = append(keys, valStr(stringValueFromRaw(k)))
		}
	} else {
		for _, k := range names {
			prop := o.ownProp(k)
			if prop, ok := asProp(prop); ok && !prop.enumerable {
				continue
			}
			keys = append(keys, valStr(stringValueFromRaw(k)))
		}
	}
	return keys
}

func (o *baseObject) symbols(all bool, accum []Value) []Value {
	if sv := o.symVals(); sv != nil {
		iter := sv.newIter()
		if all {
			for {
				entry := iter.next()
				if entry == nil {
					break
				}
				accum = append(accum, entry.key)
			}
		} else {
			for {
				entry := iter.next()
				if entry == nil {
					break
				}
				if prop, ok := asProp(entry.value); ok {
					if !prop.enumerable {
						continue
					}
				}
				accum = append(accum, entry.key)
			}
		}
	}

	return accum
}

func (o *baseObject) keys(all bool, accum []Value) []Value {
	return o.symbols(all, o.val.self.stringKeys(all, accum))
}

func (o *baseObject) hasInstance(Value) bool {
	panic(o.val.runtime.NewTypeError("Expecting a function in instanceof check, but got %s", o.val.toString()))
}

func toMethod(v Value) func(FunctionCall) Value {
	if isEmptyValue(v) || IsUndefined(v) || IsNull(v) {
		return nil
	}
	if obj, ok := asObject(v); ok {
		if call, ok := obj.self.assertCallable(); ok {
			return call
		}
	}
	panic(newTypeError("%s is not a method", v.String()))
}

func instanceOfOperator(o Value, c *Object) bool {
	if instOfHandler := toMethod(c.self.getSym(SymHasInstance, valObj(c))); instOfHandler != nil {
		return instOfHandler(FunctionCall{
			This:      valObj(c),
			Arguments: []Value{o},
		}).ToBoolean()
	}

	return c.self.hasInstance(o)
}

func (o *Object) get(p Value, receiver Value) Value {
	switch kindOf(p) {
	case kindInt:
		i, _ := asInt(p)
		return o.self.getIdx(valueInt(i), receiver)
	case kindSymbol:
		sym, _ := asSymbol(p)
		return o.self.getSym(sym, receiver)
	default:
		return o.self.getStr(p.string(), receiver)
	}
}

func (o *Object) getOwnProp(p Value) Value {
	switch kindOf(p) {
	case kindInt:
		i, _ := asInt(p)
		return o.self.getOwnPropIdx(valueInt(i))
	case kindSymbol:
		sym, _ := asSymbol(p)
		return o.self.getOwnPropSym(sym)
	default:
		return o.self.getOwnPropStr(p.string())
	}
}

func (o *Object) hasOwnProperty(p Value) bool {
	// https: // 262.ecma-international.org/12.0/#sec-hasownproperty
	return !isEmptyValue(o.getOwnProp(p))
}

func (o *Object) hasProperty(p Value) bool {
	switch kindOf(p) {
	case kindInt:
		i, _ := asInt(p)
		return o.self.hasPropertyIdx(valueInt(i))
	case kindSymbol:
		sym, _ := asSymbol(p)
		return o.self.hasPropertySym(sym)
	default:
		return o.self.hasPropertyStr(p.string())
	}
}

func (o *Object) setStr(name unistring.String, val, receiver Value, throw bool) bool {
	if identical(receiver, valObj(o)) {
		return o.self.setOwnStr(name, val, throw)
	}

	if res, ok := o.self.setForeignStr(name, val, receiver, throw); !ok {
		if robj, ok := asObject(receiver); ok {
			if prop := robj.self.getOwnPropStr(name); !isEmptyValue(prop) {
				if desc, ok := asProp(prop); ok {
					if desc.accessor {
						o.runtime.typeErrorResult(throw, "Receiver property %s is an accessor", name)
						return false
					}
					if !desc.writable {
						o.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
						return false
					}
				}
				return robj.self.defineOwnPropertyStr(name, PropertyDescriptor{Value: val}, throw)
			}

			return robj.self.defineOwnPropertyStr(name, PropertyDescriptor{
				Value:        val,
				Writable:     FLAG_TRUE,
				Configurable: FLAG_TRUE,
				Enumerable:   FLAG_TRUE,
			}, throw)
		}

		o.runtime.typeErrorResult(throw, "Receiver is not an object: %v", receiver)
		return false
	} else {
		return res
	}
}

func (o *Object) set(name Value, val, receiver Value, throw bool) bool {
	switch kindOf(name) {
	case kindInt:
		i, _ := asInt(name)
		return o.setIdx(valueInt(i), val, receiver, throw)
	case kindSymbol:
		sym, _ := asSymbol(name)
		return o.setSym(sym, val, receiver, throw)
	default:
		return o.setStr(name.string(), val, receiver, throw)
	}
}

func (o *Object) setOwn(name Value, val Value, throw bool) bool {
	switch kindOf(name) {
	case kindInt:
		i, _ := asInt(name)
		return o.self.setOwnIdx(valueInt(i), val, throw)
	case kindSymbol:
		sym, _ := asSymbol(name)
		return o.self.setOwnSym(sym, val, throw)
	default:
		return o.self.setOwnStr(name.string(), val, throw)
	}
}

func (o *Object) setIdx(name valueInt, val, receiver Value, throw bool) bool {
	if identical(receiver, valObj(o)) {
		return o.self.setOwnIdx(name, val, throw)
	}

	if res, ok := o.self.setForeignIdx(name, val, receiver, throw); !ok {
		if robj, ok := asObject(receiver); ok {
			if prop := robj.self.getOwnPropIdx(name); !isEmptyValue(prop) {
				if desc, ok := asProp(prop); ok {
					if desc.accessor {
						o.runtime.typeErrorResult(throw, "Receiver property %s is an accessor", name)
						return false
					}
					if !desc.writable {
						o.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
						return false
					}
				}
				return robj.self.defineOwnPropertyIdx(name, PropertyDescriptor{Value: val}, throw)
			}

			return robj.self.defineOwnPropertyIdx(name, PropertyDescriptor{
				Value:        val,
				Writable:     FLAG_TRUE,
				Configurable: FLAG_TRUE,
				Enumerable:   FLAG_TRUE,
			}, throw)
		}

		o.runtime.typeErrorResult(throw, "Receiver is not an object: %v", receiver)
		return false
	} else {
		return res
	}
}

func (o *Object) setSym(name *Symbol, val, receiver Value, throw bool) bool {
	if identical(receiver, valObj(o)) {
		return o.self.setOwnSym(name, val, throw)
	}

	if res, ok := o.self.setForeignSym(name, val, receiver, throw); !ok {
		if robj, ok := asObject(receiver); ok {
			if prop := robj.self.getOwnPropSym(name); !isEmptyValue(prop) {
				if desc, ok := asProp(prop); ok {
					if desc.accessor {
						o.runtime.typeErrorResult(throw, "Receiver property %s is an accessor", name)
						return false
					}
					if !desc.writable {
						o.runtime.typeErrorResult(throw, "Cannot assign to read only property '%s'", name)
						return false
					}
				}
				return robj.self.defineOwnPropertySym(name, PropertyDescriptor{Value: val}, throw)
			}

			return robj.self.defineOwnPropertySym(name, PropertyDescriptor{
				Value:        val,
				Writable:     FLAG_TRUE,
				Configurable: FLAG_TRUE,
				Enumerable:   FLAG_TRUE,
			}, throw)
		}

		o.runtime.typeErrorResult(throw, "Receiver is not an object: %v", receiver)
		return false
	} else {
		return res
	}
}

func (o *Object) delete(n Value, throw bool) bool {
	switch kindOf(n) {
	case kindInt:
		i, _ := asInt(n)
		return o.self.deleteIdx(valueInt(i), throw)
	case kindSymbol:
		sym, _ := asSymbol(n)
		return o.self.deleteSym(sym, throw)
	default:
		return o.self.deleteStr(n.string(), throw)
	}
}

func (o *Object) defineOwnProperty(n Value, desc PropertyDescriptor, throw bool) bool {
	switch kindOf(n) {
	case kindInt:
		i, _ := asInt(n)
		return o.self.defineOwnPropertyIdx(valueInt(i), desc, throw)
	case kindSymbol:
		sym, _ := asSymbol(n)
		return o.self.defineOwnPropertySym(sym, desc, throw)
	default:
		return o.self.defineOwnPropertyStr(n.string(), desc, throw)
	}
}

func (o *Object) getWeakMapRefs(create bool) *weakMapRefs {
	if o.aux == nil {
		if !create {
			return nil
		}
		o.aux = new(objectAux)
	}
	if o.aux.weakMapRefs == nil && create {
		o.aux.weakMapRefs = newWeakMapRefs()
	}
	return o.aux.weakMapRefs
}

func (o *guardedObject) guard(props ...unistring.String) {
	if o.guardedProps == nil {
		o.guardedProps = make(map[unistring.String]struct{})
	}
	for _, p := range props {
		o.guardedProps[p] = struct{}{}
	}
}

func (o *guardedObject) check(p unistring.String) {
	if _, exists := o.guardedProps[p]; exists {
		o.val.self = &o.baseObject
	}
}

func (o *guardedObject) setOwnStr(p unistring.String, v Value, throw bool) bool {
	res := o.baseObject.setOwnStr(p, v, throw)
	if res {
		o.check(p)
	}
	return res
}

func (o *guardedObject) defineOwnPropertyStr(name unistring.String, desc PropertyDescriptor, throw bool) bool {
	res := o.baseObject.defineOwnPropertyStr(name, desc, throw)
	if res {
		o.check(name)
	}
	return res
}

func (o *guardedObject) deleteStr(name unistring.String, throw bool) bool {
	res := o.baseObject.deleteStr(name, throw)
	if res {
		o.check(name)
	}
	return res
}

func (ctx *objectExportCtx) get(key *Object) (interface{}, bool) {
	if v, exists := ctx.cache[key]; exists {
		if item, ok := v.(objectExportCacheItem); ok {
			r, exists := item[key.self.exportType()]
			return r, exists
		} else {
			return v, true
		}
	}
	return nil, false
}

func (ctx *objectExportCtx) getTyped(key *Object, typ reflect.Type) (interface{}, bool) {
	if v, exists := ctx.cache[key]; exists {
		if item, ok := v.(objectExportCacheItem); ok {
			r, exists := item[typ]
			return r, exists
		} else {
			if reflect.TypeOf(v) == typ {
				return v, true
			}
		}
	}
	return nil, false
}

func (ctx *objectExportCtx) put(key *Object, value interface{}) {
	if ctx.cache == nil {
		ctx.cache = make(map[*Object]interface{})
	}
	if item, ok := ctx.cache[key].(objectExportCacheItem); ok {
		item[key.self.exportType()] = value
	} else {
		ctx.cache[key] = value
	}
}

func (ctx *objectExportCtx) putTyped(key *Object, typ reflect.Type, value interface{}) {
	if ctx.cache == nil {
		ctx.cache = make(map[*Object]interface{})
	}
	v, exists := ctx.cache[key]
	if exists {
		if item, ok := ctx.cache[key].(objectExportCacheItem); ok {
			item[typ] = value
		} else {
			m := make(objectExportCacheItem, 2)
			m[key.self.exportType()] = v
			m[typ] = value
			ctx.cache[key] = m
		}
	} else {
		m := make(objectExportCacheItem)
		m[typ] = value
		ctx.cache[key] = m
	}
}

type enumPropertiesIter struct {
	o       *Object
	wrapped iterNextFunc
	nextFn  iterNextFunc
}

func (i *enumPropertiesIter) iter() iterNextFunc {
	if i.nextFn == nil {
		i.nextFn = i.next
	}
	return i.nextFn
}

func (i *enumPropertiesIter) next() (propIterItem, iterNextFunc) {
	for i.wrapped != nil {
		item, next := i.wrapped()
		i.wrapped = next
		if next == nil {
			break
		}
		if isEmptyValue(item.value) {
			item.value = i.o.get(item.name, Value{})
			if isEmptyValue(item.value) {
				continue
			}
		} else {
			if prop, ok := asProp(item.value); ok {
				item.value = prop.get(valObj(i.o))
			}
		}
		return item, i.iter()
	}
	return propIterItem{}, nil
}

func iterateEnumerableProperties(o *Object) iterNextFunc {
	return (&enumPropertiesIter{
		o: o,
		wrapped: (&enumerableIter{
			o:       o,
			wrapped: o.self.iterateKeys(),
		}).iter(),
	}).iter()
}

// forEachOwnEnumerable calls emit for every enumerable own string-keyed
// property of o, in enumeration order. It performs the same traversal
// that iterateEnumerableStringProperties computes for a plain baseObject
// through the generic iterator layers, without the layers: the key list
// is snapshotted first (with the same copy-on-write protection as
// objectPropIter), then every key is re-read live, so a property deleted
// by an earlier getter is skipped, a property that is (or became)
// non-enumerable is skipped, and an accessor property is read through
// its getter with o as the receiver. Only valid for a plain
// *baseObject: embedded object types may serve computed own properties
// that ownProp does not see, and must keep the generic path.
func (o *baseObject) forEachOwnEnumerable(emit func(name unistring.String, value Value)) {
	o.ensurePropOrder()
	names := o.ownNamesForIter()
	for _, name := range names {
		prop := o.ownProp(name)
		if isEmptyValue(prop) {
			continue
		}
		if vp, ok := asProp(prop); ok {
			if !vp.enumerable {
				continue
			}
			emit(name, vp.get(valObj(o.val)))
		} else {
			emit(name, prop)
		}
	}
	// Match objectPropIter, which clears the copy-on-write marker once
	// iteration completes, so later mutations of a dictionary-mode
	// object do not keep copying the names array. If a getter throws,
	// the marker stays, again as with an abandoned generic iteration.
	clearNamesCopyMarker(names)
}

func iterateEnumerableStringProperties(o *Object) iterNextFunc {
	return (&enumPropertiesIter{
		o: o,
		wrapped: (&enumerableIter{
			o:       o,
			wrapped: o.self.iterateStringKeys(),
		}).iter(),
	}).iter()
}

type privateId struct {
	typ      *privateEnvType
	name     unistring.String
	idx      uint32
	isMethod bool
}

type privateEnvType struct {
	numFields, numMethods uint32
}

type privateNames map[unistring.String]*privateId

type privateEnv struct {
	instanceType, staticType *privateEnvType

	names privateNames

	outer *privateEnv
}

type privateElements struct {
	methods []Value
	fields  []Value
}

func (i *privateId) String() string {
	return "#" + i.name.String()
}

func (i *privateId) string() unistring.String {
	return privateIdString(i.name)
}

type propNameSet struct {
	stringProps map[unistring.String]struct{}
	symbolProps map[*Symbol]struct{}
}

func (s *propNameSet) add(prop Value) {
	if sym, ok := asSymbol(prop); ok {
		if s.symbolProps == nil {
			s.symbolProps = make(map[*Symbol]struct{})
		}
		s.symbolProps[sym] = struct{}{}
	} else {
		if s.stringProps == nil {
			s.stringProps = make(map[unistring.String]struct{})
		}
		s.stringProps[prop.string()] = struct{}{}
	}
}

func (s *propNameSet) has(prop Value) bool {
	if sym, ok := asSymbol(prop); ok {
		_, exists := s.symbolProps[sym]
		return exists
	}
	_, exists := s.stringProps[prop.string()]
	return exists
}

func (s *propNameSet) delete(prop Value) {
	if sym, ok := asSymbol(prop); ok {
		delete(s.symbolProps, sym)
	} else {
		delete(s.stringProps, prop.string())
	}
}

func (s *propNameSet) size() int {
	return len(s.stringProps) + len(s.symbolProps)
}
