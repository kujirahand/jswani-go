package jswani

// opWord is the lowered form of one instruction (Issue #34). It sits at the
// same index as the instruction it was lowered from, so Program.ops and
// Program.code are parallel arrays and vm.pc indexes both.
type opWord struct {
	op uint16
	b  uint16
	a  int32
}

const (
	// opGeneric runs the instruction through code[pc].exec(vm). The zero
	// value is deliberately opGeneric, so a zeroed opWord is always valid.
	opGeneric uint16 = iota
)

// useLoweredOps is set to false by tests to force vm.run() onto the plain
// code[pc].exec loop so both execution modes can be compared. It must not
// be changed while any Runtime is running.
var useLoweredOps = true

// forceOpsLoop is set by tests to make vm.run() use the ops loop even for
// Programs without native ops. Like useLoweredOps, it must not be changed
// while any Runtime is running.
var forceOpsLoop = false

// opsLoopEntries counts entries into the ops loop while forceOpsLoop is set.
// Tests use it to check that the ops loop was really exercised.
var opsLoopEntries int64

// lower builds p.ops from p.code. It must be called once the code of p is
// final; ops is immutable afterwards, so a Program can still be shared
// between Runtimes without synchronisation.
func (p *Program) lower() {
	// All instructions are opGeneric for now (the zero opWord), so
	// hasNativeOps stays false and vm.run() uses the plain loop.
	p.ops = make([]opWord, len(p.code))
	p.hasNativeOps = false
	for _, w := range p.ops {
		if w.op != opGeneric {
			p.hasNativeOps = true
			break
		}
	}
}

// newProgram registers p with the compiler so that lowerAll can lower it
// once compilation has finished. Every Program that can end up in the
// compilation result must be created through this function.
func (c *compiler) newProgram(p *Program) *Program {
	c.progs = append(c.progs, p)
	return p
}

// lowerAll lowers every Program registered with newProgram. It is called
// after compilation, when no code is going to be patched any more.
func (c *compiler) lowerAll() {
	for _, p := range c.progs {
		p.lower()
	}
	c.progs = nil
}
