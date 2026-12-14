package jswani

import (
	"os"

	"github.com/kujirahand/jswani-go/token"
)

// Stage E is opt-in until interleaved measurements justify making it the
// default. Read once at process start, before any program is compiled.
var enableStageE = os.Getenv("JSWANI_STAGE_E") == "1"

type stageEShape struct {
	width  int
	direct bool
}

func stageENumber(e compiledExpr) (float64, bool) {
	if lit, ok := e.(*compiledLiteral); ok && isIntOrFloat(lit.val) {
		return asFloat(numericTmp(lit.val))
	}
	return 0, false
}

// planStageE computes the size of the fixed register window. An inline
// immediate has no live register. A subexpression's result stays in its
// first register; all remaining registers can immediately be reused.
//
// A zero width rejects the whole tree. In particular, don't try to hold
// these registers across a call, property access, await or assignment.
func planStageE(e compiledExpr) stageEShape {
	if _, ok := e.(*compiledIdentifierExpr); ok {
		return stageEShape{width: 1}
	}
	if _, ok := stageENumber(e); ok {
		return stageEShape{width: 1}
	}
	if u, ok := e.(*compiledUnaryExpr); ok && !u.postfix && (u.operator == token.PLUS || u.operator == token.MINUS) {
		return planStageE(u.operand)
	}
	if b, ok := e.(*compiledBinaryExpr); ok && isNumericArithOp(b.operator) {
		l, r := planStageE(b.left), planStageE(b.right)
		if l.width == 0 || r.width == 0 {
			return stageEShape{}
		}
		_, li := stageENumber(b.left)
		_, ri := stageENumber(b.right)
		// Both-immediate subtrees keep the compiler's existing treatment.
		if li != ri {
			if li {
				return stageEShape{width: r.width, direct: true}
			}
			return stageEShape{width: l.width, direct: true}
		}
		return stageEShape{width: max(l.width, 1+r.width), direct: l.direct || r.direct}
	}
	return stageEShape{}
}

// emitStageE emits directly from the tree, not by rewriting a stack
// sequence. In the two-register case, keep the existing adjacent
// register op so slot/load/store specialisations can still match it.
func emitStageE(c *compiler, e compiledExpr, dst uint32) {
	if e, ok := e.(*compiledBinaryExpr); ok {
		left, li := stageENumber(e.left)
		right, ri := stageENumber(e.right)
		op := stageEBinOp(e.operator)
		if li != ri {
			if li {
				emitStageE(c, e.right, dst)
			} else {
				emitStageE(c, e.left, dst)
				left = right
			}
			e.addSrcMap()
			c.emit(&stageEImmediate{op: op, dst: dst, src: dst, imm: left, immFirst: li, store: -1})
			return
		}
		emitStageE(c, e.left, dst)
		emitStageE(c, e.right, dst+1)
		e.addSrcMap()
		switch op {
		case '+':
			c.emit(_nAdd{idx: dst})
		case '-':
			c.emit(_nSub{idx: dst})
		case '*':
			c.emit(_nMul{idx: dst})
		case '/':
			c.emit(_nDiv{idx: dst})
		}
		return
	}
	if e, ok := e.(*compiledUnaryExpr); ok {
		emitStageE(c, e.operand, dst)
		e.addSrcMap()
		if e.operator == token.MINUS {
			c.emit(_nNeg{idx: dst})
		} else {
			c.emit(_nPlus{idx: dst})
		}
		return
	}
	// Binding resolution, TDZ checks and any global getter are exactly
	// the same as the legacy numeric expression path.
	emitNumericRec(c, e, dst)
}

func stageEBinOp(t token.Token) byte {
	switch t {
	case token.PLUS:
		return '+'
	case token.MINUS:
		return '-'
	case token.MULTIPLY:
		return '*'
	case token.SLASH:
		return '/'
	}
	panic("invalid Stage E operator")
}
