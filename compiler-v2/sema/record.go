package sema

import (
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

func ensureCalls(m map[string]map[string]CallSignature, owner string) map[string]CallSignature {
	if m[owner] == nil {
		m[owner] = map[string]CallSignature{}
	}
	return m[owner]
}

func (ix *Registry) recordFile(decls []ast.Decl, origin Origin, module string) {
	for _, d := range decls {
		switch v := d.(type) {
		case *ast.EnumDecl:
			holder, _ := EnumCarrierOf(v)
			if holder == "" {
				holder = "int"
			}
			for _, dec := range v.Decorators {
				if dec.Name == "element" && len(dec.Args) > 0 {
					ix.EnumElements[v.Name] = typeSpelling(dec.Args[0])
				}
			}
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclEnum, Site: v.Span,
				Storage: holder, Type: ast.TypeRef{Name: holder},
				ReadOnly: readOnlyOf(v.Decorators), Platform: platformOf(v.Decorators)})
			if _, exists := ix.EnumBases[v.Name]; !exists || holder != "" {
				ix.EnumBases[v.Name] = holder
			}
			for _, m := range v.Members {
				if ev, ok := decodeEnumValue(m.Value); ok {
					if ix.EnumItems[v.Name] == nil {
						ix.EnumItems[v.Name] = map[string]ElementValue{}
					}
					ix.EnumItems[v.Name][m.Name] = ev
				}
			}
		case *ast.ComponentDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclComponent, Site: v.Span,
				ReadOnly: readOnlyOf(v.Decorators), Platform: platformOf(v.Decorators)})
			for _, fld := range v.Fields {
				ix.Properties[v.Name+"."+fld.Name] = PropertyRef{Owner: v.Name, Name: fld.Name, Type: fld.Type, Origin: origin,
					ReadOnly: readOnlyOf(fld.Decorators), Platform: platformOf(fld.Decorators)}
			}
		case *ast.TupleDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclTuple, Site: v.Span,
				ReadOnly: readOnlyOf(v.Decorators), Platform: platformOf(v.Decorators)})
			for _, fld := range v.Fields {
				ix.Properties[v.Name+"."+fld.Name] = PropertyRef{Owner: v.Name, Name: fld.Name, Type: fld.Type, Origin: origin,
					ReadOnly: readOnlyOf(fld.Decorators), Platform: platformOf(fld.Decorators)}
			}
		case *ast.AliasDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclAlias, Site: v.Span, Type: v.Target,
				ReadOnly: readOnlyOf(v.Decorators), NotNull: notNullOf(v.Decorators), Platform: platformOf(v.Decorators)})
		case *ast.DefineDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclDefine, Site: v.Span, Type: v.Target,
				ReadOnly: readOnlyOf(v.Decorators), NotNull: notNullOf(v.Decorators), Platform: platformOf(v.Decorators)})
		case *ast.DefineFuncPointDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclDefine, Site: v.Span,
				Type:     ast.TypeRef{Func: &v.Target},
				ReadOnly: readOnlyOf(v.Decorators), NotNull: notNullOf(v.Decorators), Platform: platformOf(v.Decorators)})
		case *ast.EventDecl:
			ix.Events[v.Name] = true
			ix.Callables[v.Name] = true
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclEvent, Site: v.Span,
				ReadOnly: readOnlyOf(v.Decorators), Platform: platformOf(v.Decorators)})
		case *ast.FuncDecl:
			ix.recordFunc(module, v.Name, v.Params, v.Result, v.Async, origin, v.Span, v.Decorators)
		case *ast.GraphDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclGraph, Site: v.Span,
				ReadOnly: readOnlyOf(v.Decorators), Platform: platformOf(v.Decorators)})
			ix.GraphNames[v.Name] = v.Name
			for _, m := range v.Decls {
				switch g := m.(type) {
				case *ast.FieldDecl:
					ix.Properties[v.Name+"."+g.Name] = PropertyRef{Owner: v.Name, Name: g.Name, Type: g.Type, Origin: origin,
						ReadOnly: readOnlyOf(g.Decorators), Platform: platformOf(g.Decorators)}
				case *ast.FuncDecl:
					ix.recordFunc(v.Name, g.Name, g.Params, g.Result, g.Async, origin, g.Span, g.Decorators)
				case *ast.EventDecl:
					ix.Events[g.Name] = true
					ix.Callables[g.Name] = true
				}
			}
		case *ast.DeclareGraphDecl:
			ix.addDecl(DeclRef{Origin: origin, Module: module, Name: v.Name, Kind: DeclGraph, Site: v.Span,
				ReadOnly: readOnlyOf(v.Decorators), Platform: platformOf(v.Decorators)})
			ix.GraphNames[v.Name] = v.Name
			for _, fld := range v.Fields {
				ix.Properties[v.Name+"."+fld.Name] = PropertyRef{Owner: v.Name, Name: fld.Name, Type: fld.Type, Origin: origin,
					ReadOnly: readOnlyOf(fld.Decorators), Platform: platformOf(fld.Decorators)}
			}
			for _, fn := range v.Funcs {
				ix.recordFunc(v.Name, fn.Name, fn.Params, fn.Result, fn.Async, origin, fn.Span, fn.Decorators)
			}
		}
	}
}

func (ix *Registry) recordFunc(owner, name string, params []ast.Param, result *ast.TypeRef, async bool, origin Origin, site contract.Span, decorators []ast.Decorator) {
	ix.Callables[name] = true
	sig := CallSignature{Owner: owner, Name: name, Async: async, Platform: platformOf(decorators)}
	if result != nil {
		sig.Result = result
	}
	for _, p := range params {
		sig.Params = append(sig.Params, ParamRef{Name: p.Name, Type: p.Type, IsOut: p.IsOut, Default: p.Default})
	}
	byOwner := ensureCalls(ix.Calls, owner)
	byOwner[name] = sig
	ix.addDecl(DeclRef{Origin: origin, Module: owner, Owner: owner, Name: name, Kind: DeclFunc, Site: site,
		ReadOnly: readOnlyOf(decorators), Platform: platformOf(decorators)})
}

// decodeEnumValue decodes one enum member initializer into a typed value.
// Member ordinals without an initializer are left implicit.
func decodeEnumValue(expr ast.Expr) (ElementValue, bool) {
	if expr == nil {
		return ElementValue{}, false
	}
	switch e := expr.(type) {
	case *ast.LitExpr:
		if e == nil {
			return ElementValue{}, false
		}
		switch e.Kind {
		case ast.LitString:
			if s, err := strconv.Unquote(e.Text); err == nil {
				return ElementValue{Kind: ElementString, Str: s}, true
			}
			return ElementValue{Kind: ElementString, Str: strings.Trim(e.Text, "\"")}, true
		case ast.LitInt:
			if n, ok := ParseIntLiteral(e.Text); ok {
				return ElementValue{Kind: ElementInt, Int: n}, true
			}
		case ast.LitFloat:
			return ElementValue{Kind: ElementLiteral, Literal: e.Text, Carrier: "float"}, true
		case ast.LitBool:
			return ElementValue{Kind: ElementLiteral, Literal: e.Text, Carrier: "bool"}, true
		case ast.LitColor:
			return ElementValue{Kind: ElementLiteral, Literal: e.Text, Carrier: "Color"}, true
		}
	case *ast.VectorLitExpr:
		arity, known := VectorArity(e.Kind)
		if !known || len(e.Items) != arity {
			return ElementValue{}, false
		}
		parts := make([]string, len(e.Items))
		for i, it := range e.Items {
			txt, ok := LiteralTextOf(it)
			if !ok {
				return ElementValue{}, false
			}
			parts[i] = txt
		}
		return ElementValue{Kind: ElementLiteral, Carrier: e.Kind, Literal: e.Kind + "{" + strings.Join(parts, ",") + "}"}, true
	}
	return ElementValue{}, false
}

func (ix *Registry) addDecl(ref DeclRef) {
	ix.Decls[ref.Name] = append(ix.Decls[ref.Name], ref)
	if ref.Kind == DeclEnum || ref.Kind == DeclComponent || ref.Kind == DeclTuple || ref.Kind == DeclAlias || ref.Kind == DeclDefine || ref.Kind == DeclGraph {
		if _, exists := ix.Types[ref.Name]; !exists && ref.Origin != OriginMirror {
			r := TypeRef{Name: ref.Name, Carrier: ref.Storage}
			ix.Types[ref.Name] = TypeInfo{Name: ref.Name, Kind: ref.Kind, Storage: ref.Storage, Ref: &r}
		}
	}
}

// resolveAliases folds alias chains acyclically into canonical TypeInfo.
func (ix *Registry) resolveAliases() {
	// Iterate in sorted name order: alias folding must be identical on every
	// run regardless of Go map iteration order.
	for _, name := range ix.SortedDecls() {
		for _, ref := range ix.Decls[name] {
			if (ref.Kind != DeclAlias && ref.Kind != DeclDefine) || ref.Type.Name == "" {
				continue
			}
			if target, ok := ix.Types[ref.Type.Name]; ok {
				r := TypeRef{Name: ref.Name, Carrier: target.Storage}
				ix.Types[ref.Name] = TypeInfo{Name: ref.Name, ID: target.ID, Kind: ref.Kind, Storage: target.Storage, Fixed: target.Fixed, Ref: &r}
			}
		}
	}
	// Resolve transitive aliases with a bounded fixed point and cycle guard.
	sortedTypeNames := func() []string {
		names := make([]string, 0, len(ix.Types))
		for name := range ix.Types {
			names = append(names, name)
		}
		sort.Strings(names)
		return names
	}
	for range ix.Types {
		changed := false
		for _, name := range sortedTypeNames() {
			ti := ix.Types[name]
			if (ti.Kind != DeclAlias && ti.Kind != DeclDefine) || ti.Name == name {
				continue
			}
			visited := map[string]bool{name: true}
			cur := ti
			for (cur.Kind == DeclAlias || cur.Kind == DeclDefine) && cur.Name != "" && !visited[cur.Name] {
				visited[cur.Name] = true
				next, ok := ix.Types[cur.Name]
				if !ok {
					break
				}
				cur = next
			}
			if !visited[cur.Name] && cur.Name != name && cur.ID != ti.ID {
				ti.Name, ti.ID, ti.Storage, ti.Fixed = cur.Name, cur.ID, cur.Storage, cur.Fixed
				ix.Types[name] = ti
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}
