package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

func TestDateUTCFloatingPointOrder(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
[
  Date.UTC(1970, 0, 1, 80063993375, 29, 1, -288230376151711740) === 29312,
  Date.UTC(1970, 0, 213503982336, 0, 0, 0, -18446744073709552000) === 34447360,
  Date.UTC(2020, 0, 2, 3, 4, 5, 6) === 1577934245006,
  Date.UTC(99, 0, 1) === Date.UTC(1999, 0, 1),
  Date.UTC(2020, 12, 1) === Date.UTC(2021, 0, 1)
].join(",");
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := v.String(), "true,true,true,true,true"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDateUTCHugeMonthDoesNotPanic(t *testing.T) {
	r := jswani.New()
	// Float64 rounding in month - 12*floor(month/12) can leave the
	// 0..11 range at extreme magnitudes; this must be NaN, not a panic.
	v, err := r.RunString(`Number.isNaN(Date.UTC(1970, 123456789012345678))`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.String() != "true" {
		t.Fatalf("got %v, want true", v)
	}
}
