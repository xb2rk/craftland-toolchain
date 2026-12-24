package bind

import (
	"sort"
	"strconv"
	"strings"

	"craftland/compiler2/internal/alloc"
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/cliteral"
	"craftland/compiler2/internal/diag"
	"craftland/compiler2/internal/dialect"
	"craftland/compiler2/internal/ir"
)

// Assembly declaration lowering: header declarations (enums,
// components, tuples, aliases, events) become ir.AssemblyFile
// records with final numeric identities. This lives in bind — not
// emit — because resolving declarations to identities is bind's job;
// emit only encodes these records to wire messages. Shapes without
// evidence diagnose instead of guessing an encoding.

// registerAliasSubtreeIDs allocates IDs for nested union/intersection
// subtrees of an alias target. The path scheme ("/0/1" child indices)
// must mirror aliasEntries below exactly.
func (r *Registry) registerAliasSubtreeIDs(a *alloc.Allocator, siteKey string, t *ast.TypeExpr, path string) {
	if t == nil || (t.Kind != ast.TypeUnion && t.Kind != ast.TypeIntersect) {
		return
	}
	for i, part := range t.Parts {
		childPath := path + "/" + strconv.Itoa(i)
		if part.Kind == ast.TypeUnion || part.Kind == ast.TypeIntersect {
			a.StableID("alias", siteKey+childPath)
			r.registerAliasSubtreeIDs(a, siteKey, part, childPath)
		}
	}
}

// lowerAssemblies binds assembly declarations for every project
// file in canonical order. Called after the allocator is frozen.
func (r *Registry) lowerAssemblies(a *alloc.Allocator, coll *diag.Collector) []*ir.AssemblyFile {
	var out []*ir.AssemblyFile
	for _, path := range r.idxOrder() {
		if !r.projectPaths[path] {
			continue
		}
		f := r.fileOf(path)
		if f == nil {
			continue
		}
		out = append(out, r.lowerAssemblyFile(path, f, a, coll))
	}
	return out
}

func (r *Registry) typeIDOfDecl(a *alloc.Allocator, file, name string) uint64 {
	id, _ := a.Lookup(alloc.SpaceType, file+"\x00"+name)
	return id
}

func (r *Registry) propIDOfDecl(a *alloc.Allocator, file, decl, member string) uint64 {
	id, _ := a.Lookup(alloc.SpaceProp, file+"\x00"+decl+"\x00"+member)
	return id
}

func (la *assemblyLowerer) resolve(t *ast.TypeExpr, file string) ir.TypeRef {
	return la.r.resolveType(t, file, la.a, false, la.coll)
}

type assemblyLowerer struct {
	r    *Registry
	a    *alloc.Allocator
	coll *diag.Collector
	asm  *ir.AssemblyFile
	// generics collected from prop types, appended sorted by ID.
	generics map[uint64]ir.UgcTypeIR
}

func (r *Registry) lowerAssemblyFile(path string, f *ast.File, a *alloc.Allocator, coll *diag.Collector) *ir.AssemblyFile {
	la := &assemblyLowerer{r: r, a: a, coll: coll, asm: &ir.AssemblyFile{Path: path}, generics: map[uint64]ir.UgcTypeIR{}}
	for _, d := range f.Decls {
		switch d.Kind {
		case ast.DeclEnum:
			la.lowerEnum(d, path)
		case ast.DeclAlias:
			la.lowerAlias(d, path)
		case ast.DeclComponent:
			la.lowerComponent(d, path)
		case ast.DeclTuple:
			if r.gen.Descriptor.Features.Has(dialect.FeatureTupleAssembly) {
				la.lowerTuple(d, path)
			}
		case ast.DeclEvent:
			la.lowerEvent(d, path)
		case ast.DeclDefine:
			// define declarations have no assembly entry (stock
			// emits none for project headers; proven by parity).
		}
	}
	if len(la.generics) > 0 {
		ids := make([]uint64, 0, len(la.generics))
		for id := range la.generics {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			la.asm.Types = append(la.asm.Types, la.generics[id])
		}
	}
	return la.asm
}

func (la *assemblyLowerer) lowerEnum(d *ast.Decl, file string) {
	info := la.r.declAt(file, d.Name)
	if info == nil {
		info = &declInfo{decl: d, file: file, origin: OriginProject}
	}
	carrier := enumCarrier(d, la.r, info, la.a, la.coll)
	itemTypeID := la.r.gen.Descriptor.CarrierPins[carrier]
	if carrier == "" || itemTypeID == 0 {
		la.coll.Errorf("assembly-enum-carrier", file, d.Span, "enum %s carrier %q has no pinned item type", d.Name, carrier)
		return
	}
	enumRef := ir.TypeRef{Kind: ir.TypeEnum, Head: d.Name, Text: d.Name, Carrier: carrier, AllocID: la.r.typeIDOfDecl(la.a, file, d.Name)}
	tid := enumRef.AllocID
	if tid == 0 {
		la.coll.Errorf("assembly-enum-id", file, d.Span, "enum %s type ID not registered", d.Name)
		return
	}
	var items []ir.EnumItemIR
	var next int64
	numeric := carrier == "int" || carrier == "int64" || carrier == "Color"
	for _, m := range d.Members {
		if m.Kind != ast.MemberEnumValue {
			continue
		}
		var val *ir.Operand
		if m.Init != nil {
			val = la.bindConst(m.Init, file, enumRef)
			if val != nil && val.Lit == ir.LitInt {
				if n, err := cliteral.Int(val.Text); err == nil {
					next = n + 1
				}
			}
		} else if numeric {
			val = &ir.Operand{Kind: ir.OpLit, Span: m.Span, Lit: ir.LitInt, Text: strconv.FormatInt(next, 10), Type: enumRef}
			next++
		} else {
			la.coll.Errorf("assembly-enum-value", file, m.Span, "enum %s.%s needs an explicit value for carrier %s", d.Name, m.Name, carrier)
			continue
		}
		if val == nil {
			la.coll.Errorf("assembly-enum-value", file, m.Span, "enum %s.%s value is not a literal", d.Name, m.Name)
			continue
		}
		items = append(items, ir.EnumItemIR{Name: m.Name, Value: val})
	}
	la.asm.Enums = append(la.asm.Enums, ir.EnumIR{Name: d.Name, TypeID: tid, ItemTypeID: itemTypeID, Items: items})
	la.asm.Types = append(la.asm.Types, ir.UgcTypeIR{Name: d.Name, ID: tid, Declare: 1, Bases: []uint64{itemTypeID}})
}

func (la *assemblyLowerer) lowerAlias(d *ast.Decl, file string) {
	siteKey := file + "\x00" + d.Name
	id := la.r.typeIDOfDecl(la.a, file, d.Name)
	if id == 0 {
		la.coll.Errorf("assembly-alias-id", file, d.Span, "alias %s type ID not registered", d.Name)
		return
	}
	la.aliasEntries(d.Target, id, d.Name, siteKey, file, "")
}

func (la *assemblyLowerer) aliasEntries(t *ast.TypeExpr, id uint64, name, siteKey, file, path string) {
	entry := ir.UgcTypeIR{Name: name, ID: id, Declare: 4}
	if t == nil || (t.Kind != ast.TypeUnion && t.Kind != ast.TypeIntersect) {
		ref := la.resolve(t, file)
		entry.Accept = []uint64{ref.ID()}
		la.asm.Types = append(la.asm.Types, entry)
		return
	}
	var refs []uint64
	for i, part := range t.Parts {
		childPath := path + "/" + strconv.Itoa(i)
		if part.Kind == ast.TypeUnion || part.Kind == ast.TypeIntersect {
			childID, _ := la.a.Lookup("alias", siteKey+childPath)
			if childID == 0 {
				la.coll.Errorf("assembly-alias-id", file, part.Span, "alias subtree %s%s not registered", name, childPath)
				continue
			}
			la.aliasEntries(part, childID, "", siteKey, file, childPath)
			refs = append(refs, childID)
		} else {
			refs = append(refs, la.resolve(part, file).ID())
		}
	}
	if t.Kind == ast.TypeIntersect {
		entry.Bases = refs
	} else {
		entry.Accept = refs
	}
	la.asm.Types = append(la.asm.Types, entry)
}

func (la *assemblyLowerer) lowerComponent(d *ast.Decl, file string) {
	cid := la.r.typeIDOfDecl(la.a, file, d.Name)
	if cid == 0 {
		la.coll.Errorf("assembly-component-id", file, d.Span, "component %s type ID not registered", d.Name)
		return
	}
	componentPin := la.r.gen.Descriptor.CarrierPins["Component"]
	if componentPin == 0 {
		la.coll.Errorf("assembly-component-pin", file, d.Span, "descriptor has no Component carrier pin")
		return
	}
	bases := []uint64{componentPin}
	for _, dec := range d.Decorators {
		if dec.Name != "combine" {
			continue
		}
		for _, bt := range dec.Types {
			id := la.resolve(bt, file).ID()
			if id == 0 || id == cid {
				la.coll.Errorf("assembly-component-base", file, bt.Span, "component %s base %s unresolved", d.Name, bt.String())
				continue
			}
			bases = append(bases, id)
		}
	}
	la.asm.Types = append(la.asm.Types, ir.UgcTypeIR{Name: d.Name, ID: cid, Declare: 2, Bases: bases})
	var propIDs []uint64
	for _, m := range d.Members {
		if m.Kind != ast.MemberField {
			continue
		}
		propIDs = append(propIDs, la.lowerProp(d, m, file, true).ID)
	}
	la.asm.Comps = append(la.asm.Comps, ir.CompIR{ID: cid, Props: propIDs})
}

func (la *assemblyLowerer) lowerTuple(d *ast.Decl, file string) {
	id := la.r.typeIDOfDecl(la.a, file, d.Name)
	if id == 0 {
		la.coll.Errorf("assembly-tuple-id", file, d.Span, "tuple %s type ID not registered", d.Name)
		return
	}
	la.asm.Types = append(la.asm.Types, ir.UgcTypeIR{Name: d.Name, ID: id, Declare: 64})
	var propIDs []uint64
	for _, m := range d.Members {
		if m.Kind != ast.MemberField {
			continue
		}
		propIDs = append(propIDs, la.lowerProp(d, m, file, false).ID)
	}
	la.asm.Comps = append(la.asm.Comps, ir.CompIR{ID: id, Props: propIDs})
}

// lowerProp binds one component/tuple field into a PropIR and
// appends it to the assembly. It returns the appended record.
func (la *assemblyLowerer) lowerProp(d *ast.Decl, m *ast.Member, file string, isComponent bool) ir.PropIR {
	pid := la.r.propIDOfDecl(la.a, file, d.Name, m.Name)
	if pid == 0 {
		la.coll.Errorf("assembly-prop-id", file, m.Span, "prop %s.%s ID not registered", d.Name, m.Name)
	}
	var typeRef ir.TypeRef
	if m.Type != nil {
		typeRef = la.resolve(m.Type, file)
	}
	attrs := uint64(4)
	if isComponent && memberReadonly(m) {
		attrs |= 32
	}
	prop := ir.PropIR{Name: m.Name, ID: pid, TypeID: typeRef.ID(), Attributes: attrs}
	if m.Init != nil && typeRef.Head != "entity" {
		// entity<T> defaults have no wire default (evidence: v1
		// emit skipped them); everything else binds as a constant.
		prop.Default = la.bindConst(m.Init, file, typeRef)
	}
	la.collectGenerics(typeRef, file, m.Span)
	la.asm.Props = append(la.asm.Props, prop)
	return prop
}

// collectGenerics records declare=16 assembly entries for derived
// generic prop types (List/Map families), recursing into arguments.
func (la *assemblyLowerer) collectGenerics(ref ir.TypeRef, file string, span ast.Span) {
	tags := la.r.gen.Descriptor.GenericsTags
	if ref.Kind == ir.TypeGeneric {
		tag, isFamily := tags[ref.Head]
		if !isFamily {
			la.coll.Errorf("assembly-generic", file, span, "generic type %s has no assembly family tag", ref.Text)
			return
		}
		id := ref.AllocID
		if id == 0 && len(ref.Args) == 0 {
			id = tag // erased carrier (bare List/Map)
		}
		if id == 0 {
			la.coll.Errorf("assembly-generic", file, span, "generic type %s has no derived ID", ref.Text)
			return
		}
		if _, seen := la.generics[id]; !seen {
			entry := ir.UgcTypeIR{ID: id, Declare: 16, GenericsID: tag}
			if len(ref.Args) > 0 {
				entry.T0 = ref.Args[0].ID()
			}
			if len(ref.Args) > 1 {
				entry.T1 = ref.Args[1].ID()
			}
			la.generics[id] = entry
		}
		for _, arg := range ref.Args {
			la.collectGenerics(arg, file, span)
		}
		return
	}
	// Bare erased family carriers used as plain named types.
	if tag, isFamily := tags[ref.Head]; isFamily && ref.ID() == tag && ref.AllocID == 0 {
		if _, seen := la.generics[tag]; !seen {
			la.generics[tag] = ir.UgcTypeIR{ID: tag, Declare: 16, GenericsID: tag}
		}
	}
}

func (la *assemblyLowerer) lowerEvent(d *ast.Decl, file string) {
	bare := d.Name
	if i := strings.LastIndex(bare, "."); i >= 0 {
		bare = bare[i+1:]
	}
	id := la.r.eventBySite[file+"\x00"+bare]
	if id == 0 {
		id = la.r.eventByName[bare]
	}
	if id == 0 {
		la.coll.Errorf("assembly-event-id", file, d.Span, "event %s ID not registered", d.Name)
		return
	}
	ev := ir.EventIR{Name: d.Name, ID: id}
	for _, p := range d.Params {
		ref := la.resolve(p.Type, file)
		if ref.ID() == 0 {
			la.coll.Errorf("assembly-event-arg", file, p.Span, "event %s param %s type unresolved", d.Name, p.Name)
		}
		ev.ArgTypes = append(ev.ArgTypes, ref.ID())
		ev.ArgNames = append(ev.ArgNames, p.Name)
	}
	la.asm.Events = append(la.asm.Events, ev)
}

// bindConst binds a constant expression (literal, negated literal,
// or composite of constants) for assembly defaults and enum values.
// Non-constant shapes diagnose: guessing a wire encoding without
// evidence is how silent corruption starts.
func (la *assemblyLowerer) bindConst(e *ast.Expr, file string, expected ir.TypeRef) *ir.Operand {
	if e == nil {
		return nil
	}
	switch e.Kind {
	case ast.ExprLit:
		op := &ir.Operand{Kind: ir.OpLit, Span: e.Span, Lit: ir.LitKind(e.Lit), Text: e.Text, Type: expected}
		if op.Type.IsZero() {
			op.Type = la.scalarRefForLit(e.Lit)
		}
		return op
	case ast.ExprUnary:
		if (e.Op == "-" || e.Op == "+") && e.Operand != nil && e.Operand.Kind == ast.ExprLit {
			inner := la.bindConst(e.Operand, file, expected)
			if inner == nil {
				return nil
			}
			if e.Op == "-" && (inner.Lit == ir.LitInt || inner.Lit == ir.LitFloat) {
				inner.Text = "-" + inner.Text
			}
			return inner
		}
	case ast.ExprComposite:
		op := &ir.Operand{Kind: ir.OpComposite, Span: e.Span, Type: expected}
		for _, el := range e.Elems {
			entry := ir.Elem{}
			if el.Named {
				la.coll.Errorf("assembly-const", file, el.Value.Span, "named composite entries have no assembly encoding yet")
				return nil
			}
			if el.Key != nil {
				entry.Key = la.bindConst(el.Key, file, ir.TypeRef{})
				if entry.Key == nil {
					return nil
				}
			}
			entry.Value = la.bindConst(el.Value, file, ir.TypeRef{})
			if entry.Value == nil {
				return nil
			}
			op.Elems = append(op.Elems, entry)
		}
		return op
	case ast.ExprIdent:
		// Type-valued constants (typeof(T) written bare as a type
		// name in a Type-typed default) witness the named type.
		if expected.Head == "Type" && !strings.Contains(e.Name, ".") {
			ref := la.resolve(&ast.TypeExpr{Kind: ast.TypeNamed, Name: e.Name, Span: e.Span}, file)
			if !ref.IsZero() {
				return &ir.Operand{Kind: ir.OpTypeOf, Span: e.Span, Type: expected, RefType: &ref}
			}
		}
	}
	la.coll.Errorf("assembly-const", file, e.Span, "assembly default is not a constant literal")
	return nil
}

func (la *assemblyLowerer) scalarRefForLit(lit ast.LitKind) ir.TypeRef {
	name := "int"
	switch lit {
	case ast.LitFloat:
		name = "float"
	case ast.LitString, ast.LitRawString:
		name = "string"
	case ast.LitBool:
		name = "bool"
	case ast.LitColor:
		name = "Color"
	case ast.LitNil:
		name = "object"
	}
	return ir.TypeRef{Kind: ir.TypeScalar, Head: name, Text: name, Carrier: name, MirrorID: la.r.gen.Descriptor.CarrierPins[name]}
}
