package jswani

import (
	"hash/maphash"
	"math"
)

type mapEntry struct {
	key, value Value

	iterPrev, iterNext *mapEntry
	hNext              *mapEntry
	hash               uint64
}

// Entries are handed out from chunks of mapEntry values so that bulk
// insertion does not allocate every entry individually. Entry addresses
// must remain stable because iterators hold on to them, so a chunk is
// never moved and a removed entry's slot is never reused: removal only
// clears the entry's key and value and unlinks it, and the slot's memory
// is reclaimed when the whole map is cleared or collected.
//
// Chunk sizes grow geometrically from mapEntryChunkMin to
// mapEntryChunkSize, so a map that only ever holds a few entries does
// not pin a full-size chunk.
const mapEntryChunkSize = 256
const mapEntryChunkMin = 16

type orderedMap struct {
	hash                *maphash.Hash
	seed                maphash.Seed
	hashTable           []*mapEntry
	iterFirst, iterLast *mapEntry
	size                int

	chunk     []mapEntry // current entry chunk being filled; nil until the first insert
	chunkUsed int        // number of entries already handed out from chunk
	chunkSize int        // size of the next chunk to allocate; 0 means mapEntryChunkMin
}

func (m *orderedMap) allocEntry() *mapEntry {
	if m.chunkUsed == len(m.chunk) {
		size := m.chunkSize
		if size == 0 {
			size = mapEntryChunkMin
		}
		m.chunk = make([]mapEntry, size)
		m.chunkUsed = 0
		m.chunkSize = min(size*2, mapEntryChunkSize)
	}
	entry := &m.chunk[m.chunkUsed]
	m.chunkUsed++
	return entry
}

type orderedMapIter struct {
	m   *orderedMap
	cur *mapEntry
}

// Dense integer keys occupy distinct buckets. Use the canonical hash bits
// so integer and floating representations select the same bucket. Mix all
// other hashes with a private seed to avoid clustering on low zero bits.
func (m *orderedMap) bucket(h uint64, capacity int) int {
	f := math.Float64frombits(h)
	if i := int(f); uint(i) < uint(capacity) && float64(i) == f {
		return i
	}
	return int(maphash.Comparable(m.seed, h)) & (capacity - 1)
}

// Rebuild only the bucket chains. Iterators keep stable entry addresses
// and follow a separate insertion-order list, even across growth.
func (m *orderedMap) grow() {
	buckets := make([]*mapEntry, max(8, len(m.hashTable)*2))
	for e := m.iterFirst; e != nil; e = e.iterNext {
		i := m.bucket(e.hash, len(buckets))
		e.hNext = buckets[i]
		buckets[i] = e
	}
	m.hashTable = buckets
}

// insert adds a new entry for a key that lookup has already reported as
// absent. bi is the bucket index computed by that lookup; it is only
// valid if the table does not grow first, in which case it is recomputed.
func (m *orderedMap) insert(key, value Value, h uint64, bi int) {
	if isFloatZeroValue(key) {
		key = intToValue(0)
	}
	if m.size == len(m.hashTable) {
		m.grow()
		bi = m.bucket(h, len(m.hashTable))
	}
	entry := m.allocEntry()
	entry.key = key
	entry.value = value
	entry.hash = h
	entry.hNext = m.hashTable[bi]
	m.hashTable[bi] = entry
	if m.iterLast != nil {
		entry.iterPrev = m.iterLast
		m.iterLast.iterNext = entry
	} else {
		m.iterFirst = entry
	}
	m.iterLast = entry
	m.size++
}

// lookup finds the entry for key. It also returns the key's hash and the
// index of the bucket the entry is in (or would be inserted into), so
// callers do not have to compute the bucket a second time.
func (m *orderedMap) lookup(key Value) (h uint64, entry, hPrev *mapEntry, bi int) {
	if isFloatZeroValue(key) {
		key = intToValue(0)
	}
	h = key.hash(m.hash)
	if len(m.hashTable) != 0 {
		bi = m.bucket(h, len(m.hashTable))
		for entry = m.hashTable[bi]; entry != nil; entry = entry.hNext {
			if entry.hash == h && entry.key.SameAs(key) {
				break
			}
			hPrev = entry
		}
	}
	return
}

func (m *orderedMap) set(key, value Value) {
	h, entry, _, bi := m.lookup(key)
	if entry != nil {
		entry.value = value
	} else {
		m.insert(key, value, h, bi)
	}
}

func (m *orderedMap) get(key Value) Value {
	_, entry, _, _ := m.lookup(key)
	if entry != nil {
		return entry.value
	}

	return Value{}
}

func (m *orderedMap) getOrInsert(key, value Value) Value {
	h, entry, _, bi := m.lookup(key)
	if entry != nil {
		return entry.value
	}
	m.insert(key, value, h, bi)
	return value
}

func (m *orderedMap) remove(key Value) bool {
	_, entry, hPrev, bi := m.lookup(key)
	if entry != nil {
		entry.key = Value{}
		entry.value = Value{}

		// remove from the doubly-linked list
		if entry.iterPrev != nil {
			entry.iterPrev.iterNext = entry.iterNext
		} else {
			m.iterFirst = entry.iterNext
		}
		if entry.iterNext != nil {
			entry.iterNext.iterPrev = entry.iterPrev
		} else {
			m.iterLast = entry.iterPrev
		}

		// remove from the hashTable
		if hPrev == nil {
			m.hashTable[bi] = entry.hNext
		} else {
			hPrev.hNext = entry.hNext
		}

		entry.hNext = nil
		m.size--
		return true
	}

	return false
}

func (m *orderedMap) has(key Value) bool {
	_, entry, _, _ := m.lookup(key)
	return entry != nil
}

func (iter *orderedMapIter) next() *mapEntry {
	if iter.m == nil {
		// closed iterator
		return nil
	}

	cur := iter.cur
	// if the current item was deleted, track back to find the latest that wasn't
	for cur != nil && isEmptyValue(cur.key) {
		cur = cur.iterPrev
	}

	if cur != nil {
		cur = cur.iterNext
	} else {
		cur = iter.m.iterFirst
	}

	if cur == nil {
		iter.close()
	} else {
		iter.cur = cur
	}

	return cur
}

func (iter *orderedMapIter) close() {
	iter.m = nil
	iter.cur = nil
}

func newOrderedMap(h *maphash.Hash) *orderedMap {
	return &orderedMap{
		hash: h,
		seed: maphash.MakeSeed(),
	}
}

func (m *orderedMap) newIter() *orderedMapIter {
	iter := &orderedMapIter{
		m: m,
	}
	return iter
}

func (m *orderedMap) clear() {
	for item := m.iterFirst; item != nil; item = item.iterNext {
		item.hNext = nil
		item.key = Value{}
		item.value = Value{}
		if item.iterPrev != nil {
			item.iterPrev.iterNext = nil
		}
	}
	m.iterFirst = nil
	m.iterLast = nil
	m.hashTable = nil
	m.size = 0
	// The entries have been emptied by the walk above, so live iterators
	// observe an empty map; the chunks can now be dropped entirely.
	m.chunk = nil
	m.chunkUsed = 0
	m.chunkSize = 0
}

func (m *orderedMap) copyTo(dest *orderedMap) {
	for entry := m.iterFirst; entry != nil; entry = entry.iterNext {
		dest.set(entry.key, entry.value)
	}
}
