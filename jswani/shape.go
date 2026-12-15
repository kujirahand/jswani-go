package jswani

import (
	"math"

	"github.com/kujirahand/jswani-go/unistring"
)

const (
	// shapeLinearMax is the largest property count for which a name is resolved by a linear search of
	// shape.names. Larger shapes build a name -> slot index map lazily.
	shapeLinearMax = 8

	// shapeMaxProps is the number of string properties above which an object falls back to dictionary mode.
	shapeMaxProps = 64

	// shapeMaxCount bounds the number of shapes a Runtime keeps in its transition table. Shapes are never
	// released, so once the limit is reached objects that would need a new shape fall back to dictionary mode
	// (this protects against objects used as hash maps with an unbounded set of keys).
	shapeMaxCount = 1 << 14
)

// shape is an immutable node of a transition tree describing an ordered list of string property names.
// The i-th name corresponds to the i-th slot of the baseObject. A shape refers neither to an Object nor to
// a Runtime. Objects that add the same names in the same order share the same shape.
type shape struct {
	parent *shape
	name   unistring.String // the name added by this transition (unused for the empty shape)
	n      int              // number of slots (depth)

	// names holds all the names in order (len == cap == n). It is built when the shape is created, shared by
	// all the objects with this shape and must never be modified.
	names []unistring.String

	// index is the lazily built name -> slot map, used only when n > shapeLinearMax.
	index map[unistring.String]int

	// toJSONPlus is the slot index of the "toJSON" property plus one, or
	// zero when the shape has no such property. JSON.stringify consults it
	// for almost every object value, so recording it here avoids a name
	// lookup per value.
	toJSONPlus int32
}

type shapeKey struct {
	parent *shape
	name   unistring.String
}

// shapeTable is the per-Runtime transition table.
type shapeTable struct {
	empty *shape
	trans map[shapeKey]*shape

	// lenName caches the shape of a freshly created function object (the
	// empty shape extended with "length" and then "name"). Function objects
	// are created in bulk, so resolving these two transitions once per
	// Runtime instead of per function saves two map lookups per creation.
	lenName *shape
}

func (t *shapeTable) emptyShape() *shape {
	if t.empty == nil {
		t.empty = &shape{}
	}
	return t.empty
}

// child returns the shape obtained from parent (nil means the empty shape) by adding name. It returns nil
// if the shape does not exist yet and the table is full.
func (t *shapeTable) child(parent *shape, name unistring.String) *shape {
	if parent == nil {
		parent = t.emptyShape()
	}
	key := shapeKey{parent: parent, name: name}
	if s := t.trans[key]; s != nil {
		return s
	}
	if len(t.trans) >= shapeMaxCount {
		return nil
	}
	names := make([]unistring.String, parent.n+1)
	copy(names, parent.names)
	names[parent.n] = name
	s := &shape{
		parent:     parent,
		name:       name,
		n:          parent.n + 1,
		names:      names,
		toJSONPlus: parent.toJSONPlus,
	}
	if name == "toJSON" {
		s.toJSONPlus = int32(parent.n) + 1
	}
	if t.trans == nil {
		t.trans = make(map[shapeKey]*shape)
	}
	t.trans[key] = s
	return s
}

// funcLenNameShape returns the cached shape obtained by adding "length" and
// then "name" to the empty shape. It returns nil when the shape does not
// exist yet and the table is full, mirroring child.
func (t *shapeTable) funcLenNameShape() *shape {
	if t.lenName != nil {
		return t.lenName
	}
	withLength := t.child(nil, "length")
	if withLength == nil {
		return nil
	}
	withName := t.child(withLength, "name")
	if withName == nil {
		return nil
	}
	t.lenName = withName
	return withName
}

// lookup returns the slot index of name or -1. It is safe to call on a nil shape (the empty shape).
func (s *shape) lookup(name unistring.String) int {
	if s == nil || s.n == 0 {
		return -1
	}
	if s.n <= shapeLinearMax {
		for i, n := range s.names {
			if n == name {
				return i
			}
		}
		return -1
	}
	if s.index == nil {
		index := make(map[unistring.String]int, s.n)
		for i, n := range s.names {
			index[n] = i
		}
		s.index = index
	}
	if i, ok := s.index[name]; ok {
		return i
	}
	return -1
}

// isArrayIdxName reports whether name is a canonical array index. Such properties are kept in dictionary mode
// because they must be enumerated first, in ascending order.
func isArrayIdxName(name unistring.String) bool {
	return len(name) > 0 && name[0] >= '0' && name[0] <= '9' && strToArrayIdx(name) != math.MaxUint32
}
