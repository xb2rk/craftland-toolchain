package compiler

// Callable lookup and call-candidate binding.

import (
	"craftland/compiler/internal/syntax"
	"fmt"
)

func (c *graphCtx) callCandidates(s callSyntax) []callable {
	if s.indirect != nil {
		if f, ok := c.functionSignature(s.indirect.source); ok {
			return []callable{f}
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
			var found []callable
			for _, m := range decl.Members {
				if m.Kind == "func" && m.Name == s.name {
					found = append(found, callable{file: target.Path, owner: decl.Name, name: m.Name, position: fmt.Sprintf("%s:%d:%d", displayPath(target.Path), m.Line, m.Col),
						params: m.Params, result: m.Result, async: m.IsAsync, graphID: gid, resultType: m.ResultNode})
				}
			}
			return found
		}
		if s.receiver != nil {
			return nil
		}
		r := c.declarations()
		module := r.qualifiedImport(r.sourceModule(c.file), s.qualifier, s.name)
		if module.origin != builtinDeclaration {
			return nil
		}
		var candidates []callable
		for _, b := range c.bs.callables[s.name] {
			if b.file == module.path {
				candidates = append(candidates, b)
			}
		}
		return candidates
	}
	if _, shadowed := c.scope.find(s.name); shadowed {
		return nil
	}
	var local []callable
	for _, d := range fi.Decls {
		if d.Kind != "graph" {
			continue
		}
		for _, m := range d.Members {
			if m.Kind == "func" && m.Name == s.name {
				local = append(local, callable{file: c.file, owner: d.Name, name: m.Name,
					position: fmt.Sprintf("%s:%d:%d", c.display, m.Line, m.Col), params: m.Params, result: m.Result, async: m.IsAsync, resultType: m.ResultNode})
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
func (c *graphCtx) visibleBuiltinCalls(fi *syntax.FileIndex, name string) []callable {
	candidates := c.bs.callables[name]
	if len(candidates) < 2 {
		return candidates
	}
	r := c.declarations()
	from := r.sourceModule(fi.Path)
	var visible []callable
	module := ""
	for _, candidate := range candidates {
		if !r.visible(from, declarationModule{builtinDeclaration, candidate.file}, "", name) {
			continue
		}
		if module != "" && module != candidate.file {
			return nil
		}
		module = candidate.file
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

func (c *graphCtx) bindCall(s callSyntax) (callIR, bool) {
	ir := callIR{position: s.position, mode: s.mode, receiver: s.receiver, indirect: s.indirect}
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
				return callIR{}, false
			}
			if _, exists := c.scope.values[name]; exists {
				return callIR{}, false
			}
			outNames[name] = true
			ir.operands = append(ir.operands, typedOperand{outName: name, position: c.pos(tokAt(q))})
			continue
		}
		val, ok := c.bindAfter(ir.inputPrefix(ir.operands), arg, "")
		if !ok {
			unbound = append(unbound, argumentGap{len(ir.operands), arg})
		}
		ir.operands = append(ir.operands, val)
	}
	args := ir.operands
	var matched []typedOperand
	found := false
	for _, f := range c.callCandidates(s) {
		if len(f.params) < len(args) || !c.acceptCallMode(f, s.mode) {
			continue
		}
		candidate := args
		if len(unbound) != 0 || len(f.params) > len(args) {
			candidate = append([]typedOperand(nil), args...)
			for _, gap := range unbound {
				p := f.params[gap.index]
				if value, ok := c.bindAfterType(ir.inputPrefix(candidate[:gap.index]), gap.node, sourceType{p.Type, f.file, p.TypeNode}); ok {
					candidate[gap.index] = value
				}
			}
			for _, p := range f.params[len(args):] {
				if p.DefaultExpr == nil || p.IsOut {
					break
				}
				value, ok := c.bindExpectedOperand(p.DefaultExpr, p.Type)
				if !ok || (value.literal == "" && !value.isNil) {
					break
				}
				candidate = append(candidate, value)
			}
		}
		if len(candidate) != len(f.params) {
			continue
		}
		match := true
		for i, p := range f.params {
			operation := candidate[i]
			if p.Type == "" || (operation.outName != "") != p.IsOut || (!p.IsOut && !c.callArgumentAssignable(f, p, operation)) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if found {
			return callIR{}, false
		}
		ir.target, found = f, true
		matched = candidate
	}
	if found {
		ir.result = sourceType{ir.target.result, ir.target.file, ir.target.resultType}
		c.checkPlatform(ir.target.platform, ir.target.name, s.position)
		ir.operands = matched
		for i := range ir.operands {
			if ir.operands[i].outName != "" {
				p := ir.target.params[i]
				ir.operands[i].typ = p.Type
				ir.operands[i].source = sourceType{p.Type, ir.target.file, p.TypeNode}
			}
		}
		if !c.validCallOutputs(ir) {
			return callIR{}, false
		}
		if ir.target.builtin && s.builtinPosition != "" {
			ir.position = s.builtinPosition
		}
	}
	return ir, found
}

func (ir callIR) inputReceiver() *typedOperand {
	if ir.indirect != nil {
		return ir.indirect
	}
	return ir.receiver
}

func (ir callIR) inputPrefix(args []typedOperand) []typedOperand {
	if receiver := ir.inputReceiver(); receiver != nil {
		return append([]typedOperand{*receiver}, args...)
	}
	return args
}

func (c *graphCtx) validCallOutputs(ir callIR) bool {
	var seen map[string]bool
	for out := range (typedOperand{call: &ir}).outputDeclarations() {
		if c.scope == nil || seen[out.outName] {
			return false
		}
		if _, duplicate := c.scope.values[out.outName]; duplicate {
			return false
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[out.outName] = true
	}
	return true
}

func (c *graphCtx) acceptCallMode(f callable, mode callMode) bool {
	switch mode {
	case callStart:
		return f.async
	case callWait:
		return f.async && c.asyncContext
	case callExpression:
		return !f.async && f.result != ""
	default:
		return !f.async || c.asyncContext
	}
}

// EventID alone does not prove that a dispatch carries the declared payload.
// Use the candidate declaration and the builtin's unique boxed-list parameter.
