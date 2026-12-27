package sema

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/policy"
)

func declDecorators(d ast.Decl) (string, []ast.Decorator, contract.Span, bool) {
	switch v := d.(type) {
	case *ast.EnumDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.DefineDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.DefineFuncPointDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.AliasDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.TupleDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.ComponentDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.FuncDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.EventDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.GraphDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.FieldDecl:
		return v.Name, v.Decorators, v.Span, true
	case *ast.DeclareGraphDecl:
		return v.Name, v.Decorators, v.Span, true
	}
	return "", nil, contract.Span{}, false
}

// checkAcceptDecorators rejects `[accept X]` where X is not entity<...>
// (GRAMMAR §4.1): stock reports the declaration itself as undefined.
func (b *binder) checkAcceptDecorators(d ast.Decl) {
	name, decs, span, ok := declDecorators(d)
	if !ok {
		return
	}
	for _, dec := range decs {
		if dec.Name != "accept" || len(dec.Args) == 0 {
			continue
		}
		arg := dec.Args[0]
		if arg.Name == "entity" && arg.Func == nil {
			continue
		}
		b.errorRule(span, contract.RuleIdentifierUndefined, name)
	}
}

func (b *binder) registerDecls(decls []ast.Decl) {
	for _, d := range decls {
		b.checkAcceptDecorators(d)
		switch v := d.(type) {
		case *ast.EnumDecl:
			b.declareType(v.Name, v.Span)
			b.bf.Facts.Enums[v.Name] = true
			storage := b.index.EnumBases[v.Name]
			if storage == "" {
				storage = "int"
			}
			b.addType(v.Name, DeclEnum, storage)
		case *ast.ComponentDecl:
			b.declareType(v.Name, v.Span)
			b.bf.Facts.Components[v.Name] = true
			b.addType(v.Name, DeclComponent, "")
			_ = b.sym(policy.SpaceType, v.Name)
			for _, fld := range v.Fields {
				_ = b.sym(policy.SpaceProp, v.Name+"."+fld.Name)
			}
		case *ast.TupleDecl:
			b.declareType(v.Name, v.Span)
			b.addType(v.Name, DeclTuple, "")
		case *ast.AliasDecl, *ast.DefineDecl:
			_, _, dspan, _ := declDecorators(d)
			b.declareType(declName(d), dspan)
			b.addType(declName(d), DeclAlias, "")
		case *ast.DefineFuncPointDecl:
			b.declareType(v.Name, v.Span)
			b.addType(v.Name, DeclDefine, "")
		case *ast.GraphDecl:
			b.declareType(v.Name, v.Span)
			b.addType(v.Name, DeclGraph, "")
			_ = b.sym(policy.SpaceType, v.Name)
			for _, child := range v.Decls {
				b.registerDecls([]ast.Decl{child})
			}
		case *ast.FieldDecl:
			_ = b.sym(policy.SpaceProp, v.Name)
		case *ast.FuncDecl:
			_ = b.sym(policy.SpaceType, v.Name)
			if len(b.scopes) > 0 {
				b.scopes[0][v.Name] = TypeInfo{Name: v.Name, Kind: DeclFunc, Func: b.funcSigOf(*v)}
			}
		case *ast.EventDecl:
			_ = b.sym(policy.SpaceEvent, b.path+"\x00"+v.Name)
			b.bf.Facts.Events[v.Name] = true
		}
	}
}

func declName(d ast.Decl) string {
	switch v := d.(type) {
	case *ast.AliasDecl:
		return v.Name
	case *ast.DefineDecl:
		return v.Name
	case *ast.DefineFuncPointDecl:
		return v.Name
	}
	return ""
}

func (b *binder) bindDecls(decls []ast.Decl) {
	for _, d := range decls {
		g, ok := d.(*ast.GraphDecl)
		if !ok {
			continue
		}
		// S-001 (GRAMMAR §5/§7.5; V1 bind/graphfile.go:276-308): graph fields
		// are ambient value symbols for every function in the graph, seeded
		// into the base scope before any member is bound.
		// Graph fields are ambient value symbols for every function in the graph
		// (V1 bind/graphfile.go:276-308).
		for _, m := range g.Decls {
			if fld, ok := m.(*ast.FieldDecl); ok {
				ti := b.resolveType(fld.Type, fld.Span)
				if _, exists := b.bf.Types[fld.Name]; !exists {
					b.bf.Types[fld.Name] = ti
				}
				b.scopes[0][fld.Name] = ti
			}
		}
		prevGraph, prevPlatform := b.curGraph, b.curPlatform
		b.curGraph, b.curPlatform = g.Name, platformOf(g.Decorators)
		for _, m := range g.Decls {
			switch v := m.(type) {
			case *ast.FieldDecl:
				want := b.resolveType(v.Type, v.Span)
				if v.Init != nil {
					got := b.bindExpr(v.Init)
					if v.Type.Name == "" && got.Name != "" {
						// Untyped field: infer from the initializer (GRAMMAR §5
						// fieldDecl type is optional) and publish to base scope.
						want = got
						b.scopes[0][v.Name] = want
						if _, exists := b.bf.Types[v.Name]; !exists || b.bf.Types[v.Name].Name == "" {
							b.bf.Types[v.Name] = want
						}
					} else if !b.ts.Assignable(want, got, AssignField) && got.Name != "" && want.Name != "" {
						b.errorRule(v.Span, contract.RuleAssignmentTypeNotMatch, typeDisplayName(want), typeDisplayName(got))
					}
				}
			case *ast.FuncDecl:
				prevFunc, prevAsync, prevEvent, prevSaw := b.curFunc, b.curAsync, b.curEvent, b.sawCallMode
				b.curFunc, b.curAsync, b.curEvent, b.sawCallMode = v.Name, v.Async, false, false
				if v.Async && v.Result != nil {
					b.errorRule(v.Span, contract.RuleNoReturnInAsyncFunc, v.Name)
				}
				b.pushScope()
				for _, p := range v.Params {
					b.scopes[len(b.scopes)-1][p.Name] = b.resolveType(p.Type, p.Span)
				}
				var ret TypeInfo
				if v.Result != nil {
					ret = b.resolveType(*v.Result, v.Span)
				}
				if v.Body != nil {
					b.bindStmts(v.Body.Stmts, ret)
				}
				b.popScope()
				if b.sawCallMode && !v.Async {
					b.errorRule(v.Span, contract.RuleFuncDefMissAsync, v.Name)
				}
				for _, p := range v.Params {
					if p.IsOut && v.Body != nil && !stmtsAssignName(v.Body.Stmts, p.Name) {
						b.errorRule(v.Span, contract.RuleOutParamMissAssignment, p.Name, p.Name)
					}
				}
				b.curFunc, b.curAsync, b.curEvent, b.sawCallMode = prevFunc, prevAsync, prevEvent, prevSaw
			case *ast.EventDecl:
				// Listening to an opposite-platform event from this graph is
				// rejected like a cross-platform call (GRAMMAR §4.1).
				bare := v.Name
				if i := strings.LastIndex(bare, "."); i >= 0 {
					bare = bare[i+1:]
				}
				for _, ref := range b.index.Decls[bare] {
					if b.curPlatform == PlatformServer && ref.Platform == PlatformClient {
						b.errorRule(v.Span, contract.RuleCallNonServerMetaWithServer, bare)
					}
					if b.curPlatform == PlatformClient && ref.Platform == PlatformServer {
						b.errorRule(v.Span, contract.RuleCallNonClientMetaWithClient, bare)
					}
				}
				prevFunc, prevAsync, prevEvent := b.curFunc, b.curAsync, b.curEvent
				b.curFunc, b.curAsync, b.curEvent = v.Name, false, true
				b.pushScope()
				for _, p := range v.Params {
					b.scopes[len(b.scopes)-1][p.Name] = b.resolveType(p.Type, p.Span)
				}
				if v.Body != nil {
					b.bindStmts(v.Body.Stmts, TypeInfo{})
				}
				b.popScope()
				b.curFunc, b.curAsync, b.curEvent = prevFunc, prevAsync, prevEvent
			}
		}
		b.curGraph, b.curPlatform = prevGraph, prevPlatform
	}
}

// stmtsAssignName reports whether any assignment in the statement tree
// targets the given plain identifier (out-param presence check, OB56 B-05).
