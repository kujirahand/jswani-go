package jswani

import (
	"hash/maphash"
	"math"
	"math/big"
	"strconv"
	"testing"
)

func testMapHashVal(v1, v2 Value, expected bool, t *testing.T) {
	var h maphash.Hash
	actual := v1.hash(&h) == v2.hash(&h)
	if actual != expected {
		t.Fatalf("testMapHashVal failed for %v, %v", v1, v2)
	}
}

func TestMapHash(t *testing.T) {
	testMapHashVal(_NaN, _NaN, true, t)
	testMapHashVal(valueTrue, valueFalse, false, t)
	testMapHashVal(valueTrue, valueTrue, true, t)
	testMapHashVal(intToValue(0), _negativeZero, true, t)
	testMapHashVal(valStr(strASCII(asciiString("Test"))), valStr(strASCII(asciiString("Test"))), true, t)
	testMapHashVal(valStr(newStringValue("Тест")), valStr(newStringValue("Тест")), true, t)
	testMapHashVal(floatToValue(1.2345), floatToValue(1.2345), true, t)
	testMapHashVal(valSym(SymIterator), valSym(SymToStringTag), false, t)
	testMapHashVal(valSym(SymIterator), valSym(SymIterator), true, t)
	testMapHashVal(valBig((*valueBigInt)(big.NewInt(1))), valBig((*valueBigInt)(big.NewInt(-1))), false, t)
	testMapHashVal(valBig((*valueBigInt)(big.NewInt(1))), valBig((*valueBigInt)(big.NewInt(1))), true, t)

	// The following tests introduce indeterministic behaviour
	//testMapHashVal(asciiString("Test"), asciiString("Test1"), false, t)
	//testMapHashVal(newStringValue("Тест"), asciiString("Test"), false, t)
	//testMapHashVal(newStringValue("Тест"), newStringValue("Тест1"), false, t)
}

func TestOrderedMap(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	for i := int64(0); i < 50; i++ {
		m.set(intToValue(i), valStr(strASCII(asciiString(strconv.FormatInt(i, 10)))))
	}
	if m.size != 50 {
		t.Fatalf("Unexpected size: %d", m.size)
	}

	for i := int64(0); i < 50; i++ {
		expected := asciiString(strconv.FormatInt(i, 10))
		actual := m.get(intToValue(i))
		if !expected.SameAs(actual) {
			t.Fatalf("Wrong value for %d", i)
		}
	}

	for i := int64(0); i < 50; i += 2 {
		if !m.remove(intToValue(i)) {
			t.Fatalf("remove(%d) return false", i)
		}
	}
	if m.size != 25 {
		t.Fatalf("Unexpected size: %d", m.size)
	}

	iter := m.newIter()
	count := 0
	for {
		entry := iter.next()
		if entry == nil {
			break
		}
		m.remove(entry.key)
		count++
	}

	if count != 25 {
		t.Fatalf("Unexpected iter count: %d", count)
	}

	if m.size != 0 {
		t.Fatalf("Unexpected size: %d", m.size)
	}
}

func TestOrderedMapCollision(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	// Construct a genuine hash collision between two distinct keys.
	// Before Issue #85 this paired an int key with a float key whose bits
	// equalled the int value, but numeric hashes are now canonical
	// (Float64bits of the numeric value), so numerically distinct numbers
	// never collide. Instead, take a BigInt key's hash and use a float key
	// whose bits are exactly that hash: the two keys are of different
	// types, are not SameAs, and share one hash bucket.
	var n1Key Value
	var n2Key Value
	for i := int64(1); ; i++ {
		candidate := valBig((*valueBigInt)(big.NewInt(i)))
		h := candidate.hash(m.hash)
		if f := math.Float64frombits(h); f != 0 && !math.IsNaN(f) {
			n1Key = candidate
			n2Key = valFloatRaw(f)
			break
		}
	}
	m.set(n1Key, valStr(strASCII(asciiString("n1"))))
	m.set(n2Key, valStr(strASCII(asciiString("n2"))))
	if m.iterFirst.hash != m.iterLast.hash || m.iterLast.hNext != m.iterFirst {
		t.Fatal("Expected a collision but there wasn't one")
	}
	if n2Val := m.get(n2Key); !asciiString("n2").SameAs(n2Val) {
		t.Fatalf("unexpected n2Val: %v", n2Val)
	}
	if n1Val := m.get(n1Key); !asciiString("n1").SameAs(n1Val) {
		t.Fatalf("unexpected nVal: %v", n1Val)
	}

	if !m.remove(n1Key) {
		t.Fatal("removing n1Key returned false")
	}
	if n2Val := m.get(n2Key); !asciiString("n2").SameAs(n2Val) {
		t.Fatalf("2: unexpected n2Val: %v", n2Val)
	}
}

func TestOrderedMapIter(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	iter := m.newIter()
	ent := iter.next()
	if ent != nil {
		t.Fatal("entry should be nil")
	}
	iter1 := m.newIter()
	m.set(intToValue(1), valueTrue)
	ent = iter.next()
	if ent != nil {
		t.Fatal("2: entry should be nil")
	}
	ent = iter1.next()
	if ent == nil {
		t.Fatal("entry is nil")
	}
	if !intToValue(1).SameAs(ent.key) {
		t.Fatal("unexpected key")
	}
	if !valueTrue.SameAs(ent.value) {
		t.Fatal("unexpected value")
	}
}

func TestOrderedMapIterVisitAfterReAdd(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	one := intToValue(1)
	two := intToValue(2)

	m.set(one, valueTrue)
	m.set(two, valueTrue)
	iter := m.newIter()
	entry := iter.next()
	if !one.SameAs(entry.key) {
		t.Fatalf("1: unexpected key: %v", entry.key)
	}
	if !m.remove(one) {
		t.Fatal("remove returned false")
	}
	entry = iter.next()
	if !two.SameAs(entry.key) {
		t.Fatalf("2: unexpected key: %v", entry.key)
	}
	m.set(one, valueTrue)
	entry = iter.next()
	if entry == nil {
		t.Fatal("entry is nil")
	}
	if !one.SameAs(entry.key) {
		t.Fatalf("3: unexpected key: %v", entry.key)
	}
}

func TestOrderedMapIterAddAfterClear(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	one := intToValue(1)
	m.set(one, valueTrue)
	iter := m.newIter()
	iter.next()
	m.clear()
	m.set(one, valueTrue)
	entry := iter.next()
	if entry == nil {
		t.Fatal("entry is nil")
	}
	if !identical(entry.key, one) {
		t.Fatalf("unexpected key: %v", entry.key)
	}
	entry = iter.next()
	if entry != nil {
		t.Fatalf("entry is not nil: %v", entry)
	}
}

func TestOrderedMapIterDeleteCurrent(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	one := intToValue(1)
	two := intToValue(2)
	iter := m.newIter()
	m.set(one, valueTrue)
	m.set(two, valueTrue)
	entry := iter.next()
	if !identical(entry.key, one) {
		t.Fatalf("unexpected key: %v", entry.key)
	}
	m.remove(one)
	entry = iter.next()
	if !identical(entry.key, two) {
		t.Fatalf("2: unexpected key: %v", entry.key)
	}
}

func TestOrderedMapLiveIteration(t *testing.T) {
	result, err := New().RunString(`
 (function(){
 for(const collection of [new Map(), new Set()]){
 const put=k=>collection instanceof Map ? collection.set(k,k) : collection.add(k);
 put(-0); put(+0); put(NaN); put(NaN);
 if(collection.size!==2 || !collection.has(NaN))return "SameValueZero";
 const it=collection.keys();
 if(!Object.is(it.next().value,0))return "negative zero";
 collection.delete(0);
 for(let i=1;i<=256;i++)put(i);
 put(0);
 if(!Number.isNaN(it.next().value))return "lost NaN";
 collection.delete(NaN);
 collection.delete(2);
 put(2);
 for(let i=1;i<=256;i++)if(i!==2 && it.next().value!==i)return "growth order";
 if(it.next().value!==0 || it.next().value!==2)return "reinsertion order";
 collection.clear();
 put(42);
 if(it.next().value!==42 || !it.next().done)return "clear";
 put(43);
 if(!it.next().done)return "reopened";
 }
 return "ok";
 })()`)
	if err != nil || result.String() != "ok" {
		t.Fatalf("iteration: %v, %v", result, err)
	}
}

func TestOrderedMapRebucket(t *testing.T) {
	m := newOrderedMap(&maphash.Hash{})
	// Keys outside the initial capacity move into the direct range on growth.
	for i := int64(511); i >= 0; i-- {
		m.set(valFloatRaw(float64(i)), intToValue(i))
		m.set(intToValue(-i-1), intToValue(i))
	}
	for i := int64(0); i < 512; i++ {
		key := intToValue(i)
		if !m.getOrInsert(key, _undefined).SameAs(key) || !m.get(intToValue(-i-1)).SameAs(key) {
			t.Fatalf("lost key pair %d after growth", i)
		}
		m.set(key, valueTrue)
		if !m.get(valFloatRaw(float64(i))).SameAs(valueTrue) {
			t.Fatalf("update %d", i)
		}
	}
	if m.size != 1024 {
		t.Fatalf("duplicate keys: %d", m.size)
	}
	for i := int64(0); i < 512; i++ {
		if !m.remove(intToValue(i)) || !m.remove(intToValue(-i-1)) {
			t.Fatalf("remove %d", i)
		}
	}
}
