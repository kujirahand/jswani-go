package parser

import (
	"strings"
	"testing"
)

func TestNewParenthesizedImport(t *testing.T) {
	for _, src := range []string{
		`new (import(''))`,
		`new (function() {}, import(''))`,
	} {
		if _, _, err := testParse(src); err != nil {
			t.Errorf("%q: unexpected error: %v", src, err)
		}
	}
}

func TestNewBareImportStillErrors(t *testing.T) {
	_, _, err := testParse(`new import('')`)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(firstErr(err).Error(), "You can't use new with import()") {
		t.Fatalf("unexpected error: %v", err)
	}
}
