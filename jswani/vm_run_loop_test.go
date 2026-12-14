package jswani

import (
	"errors"
	"testing"
)

func TestVMRunLoopProgramChanges(t *testing.T) {
	r := New()
	v, err := r.RunString(`
		function descend(n) {
			if (n === 0) throw 7;
			return descend(n - 1);
		}
		function* produce() {
			yield 11;
			try { descend(6); }
			catch (e) { yield e; }
			return 13;
		}
		const g = produce();
		const mapped = [2].map(value => value + 3)[0];
		[g.next().value, g.next().value, g.next().value, g.next().done, mapped].join(",");
	`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "11,7,13,true,5" {
		t.Fatalf("got %s, want 11,7,13,true,5", got)
	}
}

func TestVMRunLoopInterruptBeforeNextInstruction(t *testing.T) {
	r := New()
	if err := r.Set("interruptVM", func() { r.Interrupt("interrupt marker") }); err != nil {
		t.Fatal(err)
	}
	_, err := r.RunString(`var reached = false; function f() { interruptVM(); reached = true; } f();`)
	var interrupted *InterruptedError
	if !errors.As(err, &interrupted) || interrupted.Value() != "interrupt marker" {
		t.Fatalf("expected interrupt with original value, got %v", err)
	}
	r.ClearInterrupt()
	if r.Get("reached").ToBoolean() {
		t.Fatal("executed a JavaScript instruction after interruption")
	}
	v, err := r.RunString(`2 + 3`)
	if err != nil || v.ToInteger() != 5 {
		t.Fatalf("restart: got %v, %v", v, err)
	}
}

func TestVMRunLoopOutOfBounds(t *testing.T) {
	vm := New().vm
	vm.pc = -1
	vm.run() // Native re-entry can restore a negative PC in a nil program.
	vm.prg = &Program{code: []instruction{nil}}
	for _, pc := range []int{-1, 1, 2} {
		vm.pc = pc
		vm.run()
		if vm.pc != pc {
			t.Fatalf("halted pc was changed: got %d, want %d", vm.pc, pc)
		}
	}
}
