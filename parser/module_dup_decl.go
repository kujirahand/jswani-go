package parser

import (
	"github.com/kujirahand/jswani-go/ast"
	"github.com/kujirahand/jswani-go/file"
	"github.com/kujirahand/jswani-go/unistring"
)

// checkModuleDuplicateDeclarations reports early errors for module top-level
// declarations: a lexically declared name (import, let/const, class, function)
// must not be declared twice, nor also be declared by a var statement.
func (self *_parser) checkModuleDuplicateDeclarations(program *ast.Program) {
	lexical := map[unistring.String]struct{}{}
	vars := map[unistring.String]struct{}{}

	declare := func(name unistring.String, idx file.Idx, isVar bool) {
		if name == "" {
			return
		}
		if isVar {
			if _, dup := lexical[name]; dup {
				self.error(idx, "Identifier '%s' has already been declared", name.String())
			}
			vars[name] = struct{}{}
			return
		}
		_, inLex := lexical[name]
		_, inVar := vars[name]
		if inLex || inVar {
			self.error(idx, "Identifier '%s' has already been declared", name.String())
		}
		lexical[name] = struct{}{}
	}

	var target func(e ast.Expression, isVar bool)
	target = func(e ast.Expression, isVar bool) {
		switch e := e.(type) {
		case *ast.Identifier:
			declare(e.Name, e.Idx, isVar)
		case *ast.AssignExpression:
			target(e.Left, isVar)
		case *ast.SpreadElement:
			target(e.Expression, isVar)
		case *ast.ArrayPattern:
			for _, el := range e.Elements {
				if el != nil {
					target(el, isVar)
				}
			}
			if e.Rest != nil {
				target(e.Rest, isVar)
			}
		case *ast.ObjectPattern:
			for _, p := range e.Properties {
				switch p := p.(type) {
				case *ast.PropertyShort:
					declare(p.Name.Name, p.Name.Idx, isVar)
				case *ast.PropertyKeyed:
					target(p.Value, isVar)
				}
			}
			if e.Rest != nil {
				target(e.Rest, isVar)
			}
		}
	}
	bindings := func(list []*ast.Binding, isVar bool) {
		for _, b := range list {
			if b != nil && b.Target != nil {
				target(b.Target, isVar)
			}
		}
	}
	ident := func(id *ast.Identifier) {
		if id != nil {
			declare(id.Name, id.Idx, false)
		}
	}
	fn := func(d *ast.FunctionDeclaration) {
		if d != nil && d.Function != nil {
			ident(d.Function.Name)
		}
	}
	class := func(d *ast.ClassDeclaration) {
		if d != nil && d.Class != nil {
			ident(d.Class.Name)
		}
	}

	for _, stmt := range program.Body {
		switch s := stmt.(type) {
		case *ast.ImportDeclaration:
			c := s.ImportClause
			if c == nil {
				continue
			}
			ident(c.ImportedDefaultBinding)
			if c.NameSpaceImport != nil {
				declare(c.NameSpaceImport.ImportedBinding, s.Idx, false)
			}
			if c.NamedImports != nil {
				for _, spec := range c.NamedImports.ImportsList {
					name := spec.Alias
					if name == "" {
						name = spec.IdentifierName
					}
					declare(name, s.Idx, false)
				}
			}
		case *ast.LexicalDeclaration:
			bindings(s.List, false)
		case *ast.ClassDeclaration:
			class(s)
		case *ast.FunctionDeclaration:
			fn(s)
		case *ast.VariableStatement:
			bindings(s.List, true)
		case *ast.ExportDeclaration:
			if s.LexicalDeclaration != nil {
				bindings(s.LexicalDeclaration.List, false)
			}
			class(s.ClassDeclaration)
			if s.HoistableDeclaration != nil {
				fn(s.HoistableDeclaration.FunctionDeclaration)
			}
			if s.Variable != nil {
				bindings(s.Variable.List, true)
			}
		}
	}
}
