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
	switch e := e.(type) {
	case *compiledIdentifierExpr:
		return stageEShape{width: 1}
	case *compiledLiteral:
		if _, ok := stageENumber(e); ok {
			return stageEShape{width: 1}
		}
	case *compiledUnaryExpr:
		if !e.postfix && (e.operator == token.PLUS || e.operator == token.MINUS) {
			return planStageE(e.operand)
		}
	case *compiledBinaryExpr:
		if !isNumericArithOp(e.operator) {
			break
		}
		l, r := planStageE(e.left), planStageE(e.right)
		if l.width == 0 || r.width == 0 {
			break
		}
		_, li := stageENumber(e.left)
		_, ri := stageENumber(e.right)
		// Both-immediate subtrees keep the compiler's existing treatment.
		if li != ri {
			if li {
				l, r = r, l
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
	switch e := e.(type) {
	case *compiledBinaryExpr:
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
	case *compiledUnaryExpr:
		emitStageE(c, e.operand, dst)
		e.addSrcMap()
		if e.operator == token.MINUS {
			c.emit(_nNeg{idx: dst})
		} else {
			c.emit(_nPlus{idx: dst})
		}
	default:
		// Binding resolution, TDZ checks and any global getter are exactly
		// the same as the legacy numeric expression path.
		emitNumericRec(c, e, dst)
	}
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
