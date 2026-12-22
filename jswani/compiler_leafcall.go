package jswani

import (
	"sync/atomic"

	"github.com/kujirahand/jswani-go/ast"
	"github.com/kujirahand/jswani-go/token"
	"github.com/kujirahand/jswani-go/unistring"
)

// Guarded inlining of pure numeric leaf functions (Issue #206, stage 1a).
//
// A leaf function is a function declaration whose body is a single
// `return expr;` where expr consists only of number literals, the
// function's own parameters, binary + - * / and unary - +, e.g.
//
//	function A(i, j) { return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1); }
//
// When such a function is called by its binding name inside a numeric
// expression, the first instruction of the generic call sequence
//
//	loadUndef; calleeLoad; argLoads...; call(n)   (call may become callNum)
//
// is replaced by a leafCall. At run time leafCall checks that the
// callee value is a funcObject created from the leaf's own Program
// (an identity guard, so reassigning the binding is always honoured)
// and that every argument is already a number; it then evaluates the
// leaf's return expression directly and pushes the result, skipping
// the call. Any other case executes the original first instruction and
// continues with the untouched sequence. As with the other stack
// fusions only the first instruction is replaced, so the rest of the
// sequence stays in place for the decline path.

var enableLeafInline = true

// leafMaxParams bounds the parameter count so the argument values fit
// in a fixed-size array in leafCall.exec.
const leafMaxParams = 8

const (
	leafLiteral uint8 = iota
	leafParam
	leafBinary
	leafUnary
)

// leafExpr is one node of a leaf function's return expression.
type leafExpr struct {
	kind  uint8
	op    byte // '+', '-', '*', '/' for leafBinary; 'n' (neg) or 'p' (plus) for leafUnary
	idx   int  // parameter index for leafParam
	v     Value
	left  *leafExpr
	right *leafExpr // nil for leafUnary
}

// leafFuncInfo describes an eligible leaf function. It is attached to
// the function's binding before any function in the same declaration
// list is compiled, so callers compiled before the callee share it;
// prg is filled in once the callee itself has been compiled.
type leafFuncInfo struct {
	fn      *ast.FunctionLiteral
	prg     *Program
	root    *leafExpr
	nparams int
}

// analyseLeafFunction returns the leaf description of fn, or nil when
// fn is not a pure numeric leaf function.
func analyseLeafFunction(fn *ast.FunctionLiteral) *leafFuncInfo {
	if fn == nil || fn.Async || fn.Generator || len(fn.DeclarationList) != 0 {
		return nil
	}
	if fn.ParameterList == nil || fn.ParameterList.Rest != nil || fn.Body == nil {
		return nil
	}
	params := fn.ParameterList.List
	if len(params) > leafMaxParams {
		return nil
	}
	names := make(map[unistring.String]int, len(params))
	for i, p := range params {
		if p == nil || p.Initializer != nil {
			return nil
		}
		id, ok := p.Target.(*ast.Identifier)
		if !ok {
			return nil
		}
		if _, dup := names[id.Name]; dup {
			// Sloppy-mode duplicate parameters: keep it simple.
			return nil
		}
		names[id.Name] = i
	}
	if len(fn.Body.List) != 1 {
		return nil
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStatement)
	if !ok || ret.Argument == nil {
		return nil
	}
	root := buildLeafExpr(ret.Argument, names)
	if root == nil {
		return nil
	}
	return &leafFuncInfo{fn: fn, root: root, nparams: len(params)}
}

func buildLeafExpr(e ast.Expression, params map[unistring.String]int) *leafExpr {
	if lit, ok := e.(*ast.NumberLiteral); ok {
		// Same conversion as compileNumberLiteral; a BigInt literal
		// is not a leaf.
		if num, ok := lit.Value.(int64); ok {
			return &leafExpr{kind: leafLiteral, v: intToValue(num)}
		} else if num, ok := lit.Value.(float64); ok {
			return &leafExpr{kind: leafLiteral, v: floatToValue(num)}
		}
		return nil
	} else if id, ok := e.(*ast.Identifier); ok {
		i, ok := params[id.Name]
		if !ok {
			return nil
		}
		return &leafExpr{kind: leafParam, idx: i}
	} else if bin, ok := e.(*ast.BinaryExpression); ok {
		var op byte
		switch bin.Operator {
		case token.PLUS:
			op = '+'
		case token.MINUS:
			op = '-'
		case token.MULTIPLY:
			op = '*'
		case token.SLASH:
			op = '/'
		default:
			return nil
		}
		l := buildLeafExpr(bin.Left, params)
		if l == nil {
			return nil
		}
		r := buildLeafExpr(bin.Right, params)
		if r == nil {
			return nil
		}
		return &leafExpr{kind: leafBinary, op: op, left: l, right: r}
	} else if un, ok := e.(*ast.UnaryExpression); ok {
		if un.Postfix {
			return nil
		}
		var op byte
		switch un.Operator {
		case token.MINUS:
			op = 'n'
		case token.PLUS:
			op = 'p'
		default:
			return nil
		}
		x := buildLeafExpr(un.Operand, params)
		if x == nil {
			return nil
		}
		return &leafExpr{kind: leafUnary, op: op, left: x}
	}
	return nil
}

// eval evaluates the leaf's return expression for argv (all numbers)
// and returns the result as a regular Value.
func (info *leafFuncInfo) eval(vm *vm, argv []Value) Value {
	return tmpValue(info.root.eval(vm, argv))
}

// eval computes the node in fusedTmp slot form, using the same helpers
// as the numeric expression instructions.
func (e *leafExpr) eval(vm *vm, argv []Value) Value {
	switch e.kind {
	case leafLiteral:
		return numericTmp(e.v)
	case leafParam:
		return numericTmp(argv[e.idx])
	case leafBinary:
		return vm.numericBinaryVals(e.left.eval(vm, argv), e.right.eval(vm, argv), e.op)
	default: // leafUnary
		x := e.left.eval(vm, argv)
		if e.op == 'n' {
			return numericNegVal(x)
		}
		return numericPlusVal(x)
	}
}

// registerLeafFunction attaches the leaf description of decl (or nil)
// to its binding in the current scope. A later declaration of the same
// name overwrites an earlier one, matching which function the binding
// ends up holding.
func (c *compiler) registerLeafFunction(decl *ast.FunctionDeclaration) {
	if !enableLeafInline {
		return
	}
	b := c.scope.boundNames[decl.Function.Name.Name]
	if b == nil {
		return
	}
	b.leaf = analyseLeafFunction(decl.Function)
}

// firstNewFuncPrg returns the Program of the first function-creating
// instruction in code, or nil.
func firstNewFuncPrg(code []instruction) *Program {
	for _, ins := range code {
		if nf, ok := ins.(newFuncInstruction); ok {
			return nf.getPrg()
		}
	}
	return nil
}

// tryEmitLeafCall emits the getter of a call expression in numeric
// context, marking it with a leafCall when the callee is a known leaf
// function. It returns false, having emitted nothing, when e is not a
// candidate; the caller then emits the getter itself. It returns true
// once the getter has been emitted, fused or not.
//
// Deviation from the original design: at emit time the callee and
// argument loads are still placeholders (binding.emitGet emits
// loadStack(0) / loadStackLex(0), rewritten later by finaliseVarAlloc),
// and the later fusion passes may still rewrite them (regUndefStash,
// regBin, loadStackPair, ...). So only the shape is checked here; the
// pure readers for the callee and the arguments are derived lazily on
// the first execution from the finalised code (see resolveLeafCallPlan).
// Replacing the leading loadUndef is safe for finaliseVarAlloc because
// it only rewrites the access point itself (the callee load after it).
func tryEmitLeafCall(c *compiler, e compiledExpr) bool {
	if !enableLeafInline {
		return false
	}
	ce, ok := e.(*compiledCallExpr)
	if !ok || ce.isVariadic {
		return false
	}
	id, ok := ce.callee.(*compiledIdentifierExpr)
	if !ok {
		return false
	}
	b, noDynamics := c.scope.lookupName(id.name)
	if !noDynamics || b == nil || b.leaf == nil || len(ce.args) != b.leaf.nparams {
		return false
	}
	start := len(c.p.code)
	ce.emitGetter(true)
	seq := c.p.code[start:]
	if len(seq) < 3 || seq[0] != instruction(loadUndef) {
		return true
	}
	if cl, ok := seq[len(seq)-1].(call); !ok || int(cl) != len(ce.args) {
		return true
	}
	c.p.code[start] = &leafCall{
		orig: seq[0],
		info: b.leaf,
		argc: len(ce.args),
		span: len(seq),
	}
	return true
}

// leafCallPlan holds the pure readers of a leafCall site, derived from
// the finalised code. ok is false when the sequence contains a load
// that cannot be read purely; the site then always declines.
type leafCallPlan struct {
	ok     bool
	callee strCallArg
	args   []strCallArg
}

type leafCall struct {
	orig instruction // the replaced loadUndef
	info *leafFuncInfo
	argc int
	// span is the number of code slots from the leafCall through the
	// call instruction, inclusive.
	span int
	// plan is resolved on first execution. A Program may be shared
	// between Runtimes and goroutines, so it is only accessed
	// atomically and never modified after publication; concurrent
	// resolutions produce equivalent plans.
	plan atomic.Pointer[leafCallPlan]
}

// resolveLeafCallPlan absorbs code[pc+1 : pc+span-1] into one callee
// reader followed by argc argument readers, and checks that
// code[pc+span-1] is still the matching call (or its callNum form).
func resolveLeafCallPlan(code []instruction, pc, argc, span int) *leafCallPlan {
	fail := &leafCallPlan{}
	end := pc + span - 1
	if pc < 0 || end >= len(code) {
		return fail
	}
	if cl, ok := code[end].(call); ok {
		if int(cl) != argc {
			return fail
		}
	} else if cn, ok := code[end].(callNum); ok {
		if int(cn.numargs) != argc {
			return fail
		}
	} else {
		return fail
	}
	var readers []strCallArg
	for j := pc + 1; j < end; {
		a, slots, ok := absorbStrCallArg(code[j])
		if !ok || slots <= 0 {
			return fail
		}
		readers = append(readers, a...)
		j += slots
		if j > end {
			return fail
		}
	}
	if len(readers) != argc+1 {
		return fail
	}
	return &leafCallPlan{ok: true, callee: readers[0], args: readers[1:]}
}

func (l *leafCall) exec(vm *vm) {
	if !enableLeafInline || l.info.prg == nil {
		l.orig.exec(vm)
		return
	}
	p := l.plan.Load()
	if p == nil {
		p = resolveLeafCallPlan(vm.prg.code, vm.pc, l.argc, l.span)
		l.plan.Store(p)
	}
	if !p.ok {
		l.orig.exec(vm)
		return
	}
	callee, st := p.callee.read(vm)
	if st == strReadThrew {
		return
	}
	if st != strReadOK {
		l.orig.exec(vm)
		return
	}
	// Same extraction as vm.callDirect: only a plain funcObject created
	// from the leaf's own Program passes the guard.
	obj, ok := asObject(callee)
	if !ok {
		l.orig.exec(vm)
		return
	}
	fo, ok := obj.self.(*funcObject)
	if !ok || fo.prg != l.info.prg {
		l.orig.exec(vm)
		return
	}
	var buf [leafMaxParams]Value
	argv := buf[:len(p.args)]
	for i := range p.args {
		v, st := p.args[i].read(vm)
		if st == strReadThrew {
			return
		}
		if st != strReadOK || !isIntOrFloat(v) {
			l.orig.exec(vm)
			return
		}
		argv[i] = v
	}
	res := l.info.eval(vm, argv)
	countLeafCall()
	vm.push(res)
	vm.pc += l.span
}
