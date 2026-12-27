package sema

import (
	"fmt"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

// FuncParam is one parameter of a function-point type.
type FuncParam struct {
	Name    string
	Type    TypeRef
	IsOut   bool
	Default *ast.LitExpr
}

// FuncSig is the resolved signature of a function-point type (GRAMMAR §9.3).
type FuncSig struct {
	Params []FuncParam
	Result TypeRef // zero value means void
	Async  bool
}

// TypeRef is the recursive resolved type identity (OB56 §3.1). Type spelling
// is never used as a semantic key; family, args and carrier are explicit.
type TypeRef struct {
	Name            string
	Family          string // "List", "Map", "entity", "" for named scalar
	Args            []TypeRef
	Carrier         string
	Nullable        bool
	AliasOf         string
	AliasOp         ast.AliasOp // union/intersection when Args are alias alternatives
	EntityComponent string
	Func            *FuncSig
	Unknown         bool
}

// Display renders the canonical diagnostic spelling of a resolved type.
// Named types display their declared name; collections/families render
// their arguments; function types use the stock Func(...)result form.
func (t TypeRef) Display() string {
	if t.Func != nil {
		return funcSpelling(t.Func)
	}
	if t.Name != "" {
		if len(t.Args) > 0 && !strings.Contains(t.Name, "<") {
			parts := make([]string, len(t.Args))
			for i, a := range t.Args {
				parts[i] = a.Display()
			}
			return t.Name + "<" + strings.Join(parts, ",") + ">"
		}
		return t.Name
	}
	if t.Family != "" {
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = a.Display()
		}
		return t.Family + "<" + strings.Join(parts, ",") + ">"
	}
	return ""
}

// TypeRef projects a TypeInfo back to a resolved reference, preserving
// function signatures and declared identity.
func (ti TypeInfo) TypeRef() TypeRef {
	if ti.Func != nil {
		return TypeRef{Name: ti.Name, Func: ti.Func}
	}
	return TypeRef{Name: ti.Name, Carrier: ti.Storage}
}

// TypeSpellingOf renders the canonical spelling of an AST type reference.
func TypeSpellingOf(t ast.TypeRef) string { return typeSpelling(t) }

// typeSpelling renders the canonical spelling of an AST type reference for
// legacy string-keyed consumers (signatures, TypeInfo names).
func typeSpelling(t ast.TypeRef) string {
	if len(t.Alternatives) > 0 {
		sep := " | "
		if t.AliasOp == ast.AliasIntersection {
			sep = " & "
		}
		parts := make([]string, len(t.Alternatives))
		for i, a := range t.Alternatives {
			parts[i] = typeSpelling(a)
		}
		return strings.Join(parts, sep)
	}
	if len(t.Args) > 0 {
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = typeSpelling(a)
		}
		return t.Name + "<" + strings.Join(parts, ",") + ">"
	}
	if t.Func != nil {
		return "func"
	}
	return t.Name
}

// ParseTypeRef builds a recursive TypeRef from AST type spelling using the
// index's known types and carrier registry.
func (ix *Registry) ParseTypeRef(t ast.TypeRef, carriers *CarrierRegistry) TypeRef {
	return ix.parseTypeRef(t, carriers, 0)
}

func (ix *Registry) parseTypeRef(t ast.TypeRef, carriers *CarrierRegistry, depth int) TypeRef {
	if depth > 32 {
		return TypeRef{Unknown: true}
	}
	if t.Func != nil {
		sig := &FuncSig{Async: t.Func.Async}
		for _, p := range t.Func.Params {
			sig.Params = append(sig.Params, FuncParam{Name: p.Name, Type: ix.parseTypeRef(p.Type, carriers, depth+1), IsOut: p.IsOut, Default: p.Default})
		}
		if t.Func.Result != nil {
			sig.Result = ix.parseTypeRef(*t.Func.Result, carriers, depth+1)
		}
		return TypeRef{Name: "func", Func: sig}
	}
	if len(t.Alternatives) > 0 {
		if len(t.Alternatives) == 1 && t.AliasOp == ast.AliasNone {
			return ix.parseTypeRef(t.Alternatives[0], carriers, depth+1)
		}
		out := TypeRef{AliasOp: t.AliasOp}
		for _, alt := range t.Alternatives {
			out.Args = append(out.Args, ix.parseTypeRef(alt, carriers, depth+1))
		}
		return out
	}
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return TypeRef{Unknown: true}
	}
	// Structured generic arguments from the parser (List/Map/entity): use them
	// directly instead of re-splitting the spelling. The string-split fallback
	// below serves synthetic refs built from spellings (call signatures).
	if len(t.Args) > 0 {
		out := TypeRef{Family: name}
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			out.Args = append(out.Args, ix.parseTypeRef(a, carriers, depth+1))
			parts[i] = out.Args[i].Name
		}
		out.Name = name + "<" + strings.Join(parts, ",") + ">"
		if name == "entity" && len(out.Args) == 1 {
			out.EntityComponent = out.Args[0].Name
		}
		return out
	}
	if name == "entity" {
		return TypeRef{Name: "entity", Family: "entity"}
	}
	ti, ok := ix.Types[name]
	// Named alias with a union/intersection RHS expands to its alternatives
	// (GRAMMAR §4.3/§9.4) whenever such a declaration exists; single-target
	// defines keep flat nominal identity below.
	{
		for _, d := range ix.Decls[name] {
			if (d.Kind == DeclAlias || d.Kind == DeclDefine) && len(d.Type.Alternatives) > 0 {
				if depth >= 8 {
					// Cyclic alias chain: stop eager expansion; assignability falls
					// back to plain name identity for the shallow node.
					return TypeRef{Name: name, AliasOf: name, AliasOp: d.Type.AliasOp}
				}
				out := ix.parseTypeRef(d.Type, carriers, depth+1)
				out.AliasOf = name
				if out.Name == "" {
					out.Name = name
				}
				return out
			}
		}
	}
	if !ok {
		if carriers != nil && carriers.IsVectorCarrier(name) {
			return TypeRef{Name: name, Carrier: name}
		}
		// Scalar primitives are known without a mirror registration.
		if scalarCarrierNames[name] {
			return TypeRef{Name: name, Carrier: name}
		}
		// Qualified names (Module.Type from domainType, GRAMMAR §9.1) keep
		// their dotted identity when the suffix is declared anywhere.
		if i := strings.LastIndex(name, "."); i > 0 && i+1 < len(name) {
			suffix := name[i+1:]
			if len(ix.Decls[suffix]) > 0 {
				for _, d := range ix.Decls[suffix] {
					if d.Type.Func != nil {
						out := ix.parseTypeRef(d.Type, carriers, depth+1)
						out.Name = name
						return out
					}
				}
				return TypeRef{Name: name, Carrier: ix.ScalarCarrier(suffix)}
			}
		}
		// A declaration exists (define/alias/component/...): known identity
		// with its scalar carrier chain, even absent from Types.
		if len(ix.Decls[name]) > 0 {
			return TypeRef{Name: name, Carrier: ix.ScalarCarrier(name)}
		}
		return TypeRef{Name: name, Unknown: true}
	}
	// Named function-point type (`define Callback: func(...)`).
	for _, d := range ix.Decls[name] {
		if (d.Kind == DeclAlias || d.Kind == DeclDefine) && d.Type.Func != nil {
			out := ix.parseTypeRef(d.Type, carriers, depth+1)
			out.Name = name
			return out
		}
	}
	// Declared identity wins over the folded alias target: diagnostics and
	// strict identity checks must see the name the program wrote.
	return TypeRef{Name: name, Carrier: ti.Storage, AliasOf: ti.Name}
}

// AssignContext distinguishes the conversion rules of each syntactic position
// (OB56 §3.2: strict argument/local, declared return, cast, assignment, ...).
func (ts *TypeSystem) isNumeric(carrier string) bool {
	return numericCarrierNames[carrier]
}

// ElementType returns the element carrier of List<T> or value carrier of Map<K,V>.
func (t TypeRef) ElementType() (TypeRef, bool) {
	if t.Family == "List" && len(t.Args) == 1 {
		return t.Args[0], true
	}
	if t.Family == "Map" && len(t.Args) == 2 {
		return t.Args[1], true
	}
	return TypeRef{}, false
}

// KeyType returns the key carrier of Map<K,V>.
func (t TypeRef) KeyType() (TypeRef, bool) {
	if t.Family == "Map" && len(t.Args) == 2 {
		return t.Args[0], true
	}
	return TypeRef{}, false
}

// TypeInfoFromRef projects a resolved TypeRef back to the flat metadata
// consumed by lower and assembly.
func (t TypeRef) TypeInfoFromRef() TypeInfo {
	r := t
	return TypeInfo{Name: t.Name, Storage: t.Carrier, Func: t.Func, Ref: &r}
}

// Diagnostic helper for unresolvable types (fail-closed, no TypeText guessing).
func TypeUnresolved(name string) contract.Diagnostic {
	info, _ := contract.RuleTypeUndefined.Info()
	return contract.Diagnostic{
		Rule: contract.RuleTypeUndefined, Severity: contract.SeverityError,
		Phase: contract.PhaseBind, Message: fmt.Sprintf(info.Template, name),
	}
}
