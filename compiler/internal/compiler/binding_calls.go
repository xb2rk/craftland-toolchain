package compiler

// Callable lookup and call-candidate binding.

import (
	"craftland/compiler/internal/bind"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
	"fmt"
)

func (c *graphCtx) callCandidates(s callSyntax) []loader.Callable {
	if s.indirect != nil {
		if f, ok := c.functionSignature(s.indirect.Source); ok {
			return []loader.Callable{f}
		}
		return nil
	}
	fi := c.idx.Files[c.file]
	if fi == nil {
		return nil
	}
	if s.qualifier != "" {
		// A local or field shadows an import in value position. Receiver-style
		// dispatch needs instance type and method evidence, so leave it open.
		if _, shadow := c.value(s.qualifier); shadow && s.receiver == nil {
			return nil
		}
		if target, decl, gid, ok := c.graphProjection(s.qualifier, s.receiver); ok {
			var found []loader.Callable
			for _, m := range decl.Members {
				if m.Kind == "func" && m.Name == s.name {
					found = append(found, loader.Callable{File: target.Path, Owner: decl.Name, Name: m.Name, Position: fmt.Sprintf("%s:%d:%d", displayPath(target.Path), m.Line, m.Col),
						Params: m.Params, Result: m.Result, Async: m.IsAsync, GraphID: gid, ResultType: m.ResultNode})
				}
			}
			return found
		}
		if s.receiver != nil {
			return nil
		}
		r := c.declarations()
		module := r.QualifiedImport(r.SourceModule(c.file), s.qualifier, s.name)
		if module.Origin != bind.BuiltinDeclaration {
			return nil
		}
		var candidates []loader.Callable
		for _, b := range c.bs.Callables[s.name] {
			if b.File == module.Path {
				candidates = append(candidates, b)
			}
		}
		return candidates
	}
	if _, shadowed := c.scope.Find(s.name); shadowed {
		return nil
	}
	var local []loader.Callable
	for _, d := range fi.Decls {
		if d.Kind != "graph" {
			continue
		}
		for _, m := range d.Members {
			if m.Kind == "func" && m.Name == s.name {
				local = append(local, loader.Callable{File: c.file, Owner: d.Name, Name: m.Name,
					Position: fmt.Sprintf("%s:%d:%d", c.display, m.Line, m.Col), Params: m.Params, Result: m.Result, Async: m.IsAsync, ResultType: m.ResultNode})
			}
		}
	}
	if len(local) != 0 {
		return local
	}
	return c.visibleBuiltinCalls(fi, s.name)
}

// Resolve the package before considering argument conversions. In stock,
// two imported modules exporting Length are ambiguous even when the
// argument is valid for only one of their declarations.
func (c *graphCtx) visibleBuiltinCalls(fi *syntax.FileIndex, name string) []loader.Callable {
	candidates := c.bs.Callables[name]
	if len(candidates) < 2 {
		return candidates
	}
	r := c.declarations()
	from := r.SourceModule(fi.Path)
	var visible []loader.Callable
	module := ""
	for _, candidate := range candidates {
		if !r.Visible(from, bind.DeclarationModule{Origin: bind.BuiltinDeclaration, Path: candidate.File}, "", name) {
			continue
		}
		if module != "" && module != candidate.File {
			return nil
		}
		module = candidate.File
		visible = append(visible, candidate)
	}
	if len(visible) != 0 {
		return visible
	}
	// Stock resolves a bare API name only through an imported package
	// (otherIdentifierPackageMapping); without an import the name is
	// undefined even when exactly one library declares it.
	return nil
}

func (c *graphCtx) bindCall(s callSyntax) (irpkg.CallIR, bool) {
	ir := irpkg.CallIR{Position: s.position, Mode: s.mode, Receiver: s.receiver, Indirect: s.indirect}
	outNames := map[string]bool{}
	type argumentGap struct {
		index int
		node  *syntax.Node
	}
	var unbound []argumentGap
	for _, arg := range s.args {
		if arg.Kind == syntax.KindOutVarArgExpr {
			q := findChild(arg, syntax.KindQualifiedIdent)
			name := identOf(q)
			if name == "" || outNames[name] || c.scope == nil {
				return irpkg.CallIR{}, false
			}
			if _, exists := c.scope.Values[name]; exists {
				return irpkg.CallIR{}, false
			}
			outNames[name] = true
			ir.Operands = append(ir.Operands, irpkg.TypedOperand{OutName: name, Position: c.pos(tokAt(q))})
			continue
		}
		val, ok := c.bindAfter(ir.InputPrefix(ir.Operands), arg, "")
		if !ok {
			unbound = append(unbound, argumentGap{len(ir.Operands), arg})
		}
		ir.Operands = append(ir.Operands, val)
	}
	args := ir.Operands
	var matched []irpkg.TypedOperand
	found := false
	for _, f := range c.callCandidates(s) {
		if len(f.Params) < len(args) || !c.acceptCallMode(f, s.mode) {
			continue
		}
		candidate := args
		if len(unbound) != 0 || len(f.Params) > len(args) {
			candidate = append([]irpkg.TypedOperand(nil), args...)
			for _, gap := range unbound {
				p := f.Params[gap.index]
				if value, ok := c.bindAfterType(ir.InputPrefix(candidate[:gap.index]), gap.node, syntax.SourceType{Text: p.Type, File: f.File, Node: p.TypeNode}); ok {
					candidate[gap.index] = value
				}
			}
			for _, p := range f.Params[len(args):] {
				if p.DefaultExpr == nil || p.IsOut {
					break
				}
				value, ok := c.bindExpectedOperand(p.DefaultExpr, p.Type)
				if !ok || (value.Literal == "" && !value.IsNil) {
					break
				}
				candidate = append(candidate, value)
			}
		}
		if len(candidate) != len(f.Params) {
			continue
		}
		match := true
		for i, p := range f.Params {
			operation := candidate[i]
			if p.Type == "" || (operation.OutName != "") != p.IsOut || (!p.IsOut && !c.callArgumentAssignable(f, p, operation)) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if found {
			return irpkg.CallIR{}, false
		}
		ir.Target, found = f, true
		matched = candidate
	}
	if found {
		ir.Result = syntax.SourceType{Text: ir.Target.Result, File: ir.Target.File, Node: ir.Target.ResultType}
		c.checkPlatform(ir.Target.Platform, ir.Target.Name, s.position)
		ir.Operands = matched
		for i := range ir.Operands {
			if ir.Operands[i].OutName != "" {
				p := ir.Target.Params[i]
				ir.Operands[i].Typ = p.Type
				ir.Operands[i].Source = syntax.SourceType{Text: p.Type, File: ir.Target.File, Node: p.TypeNode}
			}
		}
		if !c.validCallOutputs(ir) {
			return irpkg.CallIR{}, false
		}
		if ir.Target.Builtin && s.builtinPosition != "" {
			ir.Position = s.builtinPosition
		}
	}
	return ir, found
}

func (c *graphCtx) validCallOutputs(ir irpkg.CallIR) bool {
	var seen map[string]bool
	for out := range (irpkg.TypedOperand{Call: &ir}).OutputDeclarations() {
		if c.scope == nil || seen[out.OutName] {
			return false
		}
		if _, duplicate := c.scope.Values[out.OutName]; duplicate {
			return false
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[out.OutName] = true
	}
	return true
}

func (c *graphCtx) acceptCallMode(f loader.Callable, mode irpkg.CallMode) bool {
	switch mode {
	case irpkg.CallStart:
		return f.Async
	case irpkg.CallWait:
		return f.Async && c.asyncContext
	case irpkg.CallExpression:
		return !f.Async && f.Result != ""
	default:
		return !f.Async || c.asyncContext
	}
}

// EventID alone does not prove that a dispatch carries the declared payload.
// Use the candidate declaration and the builtin's unique boxed-list parameter.
