package main

import "testing"

func TestRun(t *testing.T) {
	got, err := run()
	if err != nil {
		t.Fatalf("run() returned unexpected error: %v", err)
	}

	want := "知恵は賢い者を10人の戦士よりも強くする"
	if got != want {
		t.Errorf("run() = %q, want %q", got, want)
	}
}
