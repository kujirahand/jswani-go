package jswani

import "io"

// Dispatch methods for the String struct: each switches on the kind and
// delegates to the string payload implementation (issue #37 stage 6).

// Dispatch methods: each switches on the kind and delegates to the string
// payload implementation.
func (s String) CharAt(idx int) uint16 {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).CharAt(idx)
	case kindUnicode:
		return asUnicodePayload(s.Value).CharAt(idx)
	case kindConcat:
		return asConcatPtr(s.Value).CharAt(idx)
	case kindImported:
		return asImportedPtr(s.Value).CharAt(idx)
	}
	panic("jswani: CharAt called on an invalid String")
}

func (s String) Length() int {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).Length()
	case kindUnicode:
		return asUnicodePayload(s.Value).Length()
	case kindConcat:
		return asConcatPtr(s.Value).Length()
	case kindImported:
		return asImportedPtr(s.Value).Length()
	}
	panic("jswani: Length called on an invalid String")
}

func (s String) Concat(other String) String {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).Concat(other)
	case kindUnicode:
		return asUnicodePayload(s.Value).Concat(other)
	case kindConcat:
		return asConcatPtr(s.Value).Concat(other)
	case kindImported:
		return asImportedPtr(s.Value).Concat(other)
	}
	panic("jswani: Concat called on an invalid String")
}

func (s String) Substring(start, end int) String {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).Substring(start, end)
	case kindUnicode:
		return asUnicodePayload(s.Value).Substring(start, end)
	case kindConcat:
		return asConcatPtr(s.Value).Substring(start, end)
	case kindImported:
		return asImportedPtr(s.Value).Substring(start, end)
	}
	panic("jswani: Substring called on an invalid String")
}

func (s String) CompareTo(other String) int {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).CompareTo(other)
	case kindUnicode:
		return asUnicodePayload(s.Value).CompareTo(other)
	case kindConcat:
		return asConcatPtr(s.Value).CompareTo(other)
	case kindImported:
		return asImportedPtr(s.Value).CompareTo(other)
	}
	panic("jswani: CompareTo called on an invalid String")
}

func (s String) Reader() io.RuneReader {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).Reader()
	case kindUnicode:
		return asUnicodePayload(s.Value).Reader()
	case kindConcat:
		return asConcatPtr(s.Value).Reader()
	case kindImported:
		return asImportedPtr(s.Value).Reader()
	}
	panic("jswani: Reader called on an invalid String")
}

func (s String) utf16Reader() utf16Reader {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).utf16Reader()
	case kindUnicode:
		return asUnicodePayload(s.Value).utf16Reader()
	case kindConcat:
		return asConcatPtr(s.Value).utf16Reader()
	case kindImported:
		return asImportedPtr(s.Value).utf16Reader()
	}
	panic("jswani: utf16Reader called on an invalid String")
}

func (s String) utf16RuneReader() io.RuneReader {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).utf16RuneReader()
	case kindUnicode:
		return asUnicodePayload(s.Value).utf16RuneReader()
	case kindConcat:
		return asConcatPtr(s.Value).utf16RuneReader()
	case kindImported:
		return asImportedPtr(s.Value).utf16RuneReader()
	}
	panic("jswani: utf16RuneReader called on an invalid String")
}

func (s String) utf16Runes() []rune {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).utf16Runes()
	case kindUnicode:
		return asUnicodePayload(s.Value).utf16Runes()
	case kindConcat:
		return asConcatPtr(s.Value).utf16Runes()
	case kindImported:
		return asImportedPtr(s.Value).utf16Runes()
	}
	panic("jswani: utf16Runes called on an invalid String")
}

func (s String) index(substr String, start int) int {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).index(substr, start)
	case kindUnicode:
		return asUnicodePayload(s.Value).index(substr, start)
	case kindConcat:
		return asConcatPtr(s.Value).index(substr, start)
	case kindImported:
		return asImportedPtr(s.Value).index(substr, start)
	}
	panic("jswani: index called on an invalid String")
}

func (s String) lastIndex(substr String, pos int) int {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).lastIndex(substr, pos)
	case kindUnicode:
		return asUnicodePayload(s.Value).lastIndex(substr, pos)
	case kindConcat:
		return asConcatPtr(s.Value).lastIndex(substr, pos)
	case kindImported:
		return asImportedPtr(s.Value).lastIndex(substr, pos)
	}
	panic("jswani: lastIndex called on an invalid String")
}

func (s String) toLower() String {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).toLower()
	case kindUnicode:
		return asUnicodePayload(s.Value).toLower()
	case kindConcat:
		return asConcatPtr(s.Value).toLower()
	case kindImported:
		return asImportedPtr(s.Value).toLower()
	}
	panic("jswani: toLower called on an invalid String")
}

func (s String) toUpper() String {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).toUpper()
	case kindUnicode:
		return asUnicodePayload(s.Value).toUpper()
	case kindConcat:
		return asConcatPtr(s.Value).toUpper()
	case kindImported:
		return asImportedPtr(s.Value).toUpper()
	}
	panic("jswani: toUpper called on an invalid String")
}

func (s String) toTrimmedUTF8() string {
	switch s.kind() {
	case kindASCII:
		return asASCIIPayload(s.Value).toTrimmedUTF8()
	case kindUnicode:
		return asUnicodePayload(s.Value).toTrimmedUTF8()
	case kindConcat:
		return asConcatPtr(s.Value).toTrimmedUTF8()
	case kindImported:
		return asImportedPtr(s.Value).toTrimmedUTF8()
	}
	panic("jswani: toTrimmedUTF8 called on an invalid String")
}

