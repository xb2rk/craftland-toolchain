package bind

import (
	"strings"

	"craftland/compiler2/internal/alloc"
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/diag"
	"craftland/compiler2/internal/ir"
	"craftland/compiler2/internal/toolchain"
)

// This file resolves ast.TypeExpr into ir.TypeRef: canonical text,
// numeric identities (mirror/editor/allocator), carrier facts and
// derived-type registration. Resolution is scope-aware (the
// registry's lookup rules) and cycle-safe for aliases/defines.

func (r *Registry) unresolvedType(coll *diag.Collector, file string, span ast.Span, name string) ir.TypeRef {
	if coll != nil {
		coll.Errorf("unresolved-type", file, span, "cannot resolve type %s", name)
	}
	return ir.TypeRef{Kind: ir.TypeUnknown, Head: name, Text: name}
}

// resolveType is the memoized entry point. The symbol phase walks
// every TypeExpr and resolution recurses into children, so without
// memoization nested generics resolve repeatedly. A memo hit also
// suppresses duplicate diagnostics (the first resolution already
// reported).
func (r *Registry) resolveType(t *ast.TypeExpr, fromFile string, a *alloc.Allocator, register bool, coll *diag.Collector) ir.TypeRef {
	if t == nil {
		return ir.UnknownType()
	}
	if r.typeMemo == nil {
		return r.resolveTypeUncached(t, fromFile, a, register, coll)
	}
	key := typeMemoKey{t: t, from: fromFile}
	r.typeMemoMu.RLock()
	cached, ok := r.typeMemo[key]
	r.typeMemoMu.RUnlock()
	if ok {
		return cached
	}
	ref := r.resolveTypeUncached(t, fromFile, a, register, coll)
	r.typeMemoMu.Lock()
	r.typeMemo[key] = ref
	r.typeMemoMu.Unlock()
	return ref
}

// resolveTypeUncached resolves one type expression. register=true
// is the symbol phase: derived types are interned in the allocator.
// register=false is lowering: lookups only, misses stay zero
// (diagnosed by the caller when the zero matters).
func (r *Registry) resolveTypeUncached(t *ast.TypeExpr, fromFile string, a *alloc.Allocator, register bool, coll *diag.Collector) ir.TypeRef {
	if t == nil {
		return ir.UnknownType()
	}
	switch t.Kind {
	case ast.TypeNamed:
		return r.resolveNamed(t, fromFile, a, register, coll, map[string]bool{})
	case ast.TypeGeneric:
		return r.resolveGeneric(t, fromFile, a, register, coll)
	case ast.TypeFunc:
		return r.resolveFuncType(t, fromFile, a, register, coll)
	case ast.TypeUnion, ast.TypeIntersect:
		parts := make([]ir.TypeRef, len(t.Parts))
		for i, p := range t.Parts {
			parts[i] = r.resolveType(p, fromFile, a, register, coll)
		}
		kind := ir.TypeUnion
		if t.Kind == ast.TypeIntersect {
			kind = ir.TypeIntersect
		}
		return ir.TypeRef{Kind: kind, Text: t.String(), Parts: parts}
	}
	return ir.UnknownType()
}

func (r *Registry) resolveNamed(t *ast.TypeExpr, fromFile string, a *alloc.Allocator, register bool, coll *diag.Collector, seen map[string]bool) ir.TypeRef {
	name := t.Name
	if name == "entity" {
		ref := ir.TypeRef{Kind: ir.TypeEntity, Head: "entity", Text: "entity"}
		if comp, ok := r.gen.Mirror.Components["entity"]; ok {
			ref.MirrorID = comp.ID
		}
		return ref
	}
	if strings.Contains(name, ".") {
		alias, rest, _ := strings.Cut(name, ".")
		if info := r.lookupQualified(alias, rest, fromFile); info != nil {
			return r.refForDecl(info, t, a, register, coll, seen)
		}
		return r.unresolvedType(coll, fromFile, t.Span, name)
	}
	if info := r.lookupTypeDecl(name, fromFile); info != nil {
		return r.refForDecl(info, t, a, register, coll, seen)
	}
	// Import-alias-as-type: `entity<PlayerCommissionUI>` where the
	// alias denotes a whole .fcg file whose graph is the component.
	if g := r.graphImportDecl(name, fromFile, false); g != nil {
		return r.refForDecl(g, t, a, register, coll, seen)
	}
	if g := r.graphImportDecl(name, fromFile, true); g != nil {
		return r.refForDecl(g, t, a, register, coll, seen)
	}
	// EditorGen enums that exist only in the symbol table (generated
	// ERes* resource enums): resolve from the snapshot by name.
	if en, ok := r.editorEnumByName(name); ok {
		return ir.TypeRef{
			Kind: ir.TypeEnum, Head: name, Text: name,
			EditorID: en.ID, Carrier: carrierFromEnumItems(en.Items),
			DeclSite: en.Site.File + "\x00" + en.Site.Name,
		}
	}
	// Mirror fallback, scope-limited: StdLibrary types and scalar
	// pins are ambient; other libraries' types require an import
	// (stock rejects e.g. `Random` as a type without `Math`).
	if comp, ok := r.gen.Mirror.Components[name]; ok && (comp.Library == r.stdLibBasename || r.isScalarName(name)) {
		return r.mirrorRef(comp)
	}
	return r.unresolvedType(coll, fromFile, t.Span, name)
}

// refForDecl builds the TypeRef for one declaration.
func (r *Registry) refForDecl(info *declInfo, written *ast.TypeExpr, a *alloc.Allocator, register bool, coll *diag.Collector, seen map[string]bool) ir.TypeRef {
	d := info.decl
	siteKey := info.file + "\x00" + d.Name
	switch d.Kind {
	case ast.DeclDefine, ast.DeclAlias:
		if seen[siteKey] {
			return r.unresolvedType(coll, info.file, written.Span, d.Name)
		}
		// Library/editor defines that exist in the mirror resolve
		// to the mirror identity directly (e.g. BigFloat, UUID).
		if ref, ok := r.mirrorOrEditorNamed(info); ok {
			return ref
		}
		seen[siteKey] = true
		target := r.resolveType(d.Target, info.file, a, register, coll)
		delete(seen, siteKey)
		ref := target
		ref.Text = d.Name
		ref.DeclSite = siteKey
		if info.origin == OriginProject && a != nil {
			ref.AllocID = a.StableID(alloc.SpaceType, siteKey)
			// Project aliases/defines store values erased to
			// object on the wire (stock storage projection);
			// the object pin itself is 0.
			ref.StorageID = r.gen.Descriptor.CarrierPins["object"]
			ref.HasStorage = true
		}
		return ref
	case ast.DeclEnum:
		ref := ir.TypeRef{Kind: ir.TypeEnum, Head: d.Name, Text: d.Name, DeclSite: siteKey}
		ref.Carrier = enumCarrier(d, r, info, a, coll)
		r.fillDeclIDs(&ref, info, a)
		return ref
	case ast.DeclComponent:
		ref := ir.TypeRef{Kind: ir.TypeComponent, Head: d.Name, Text: d.Name, DeclSite: siteKey}
		r.fillDeclIDs(&ref, info, a)
		return ref
	case ast.DeclTuple:
		ref := ir.TypeRef{Kind: ir.TypeTuple, Head: d.Name, Text: d.Name, DeclSite: siteKey}
		r.fillDeclIDs(&ref, info, a)
		// Tuple values store erased as the List family carrier.
		ref.StorageID = r.gen.Descriptor.GenericsTags["List"]
		ref.HasStorage = true
		return ref
	case ast.DeclGraph:
		// A graph used as a component type (entity<Peer>): identity
		// is the graph registration, resolved at emit; carry the
		// decl site for lookup.
		return ir.TypeRef{Kind: ir.TypeComponent, Head: d.Name, Text: d.Name, DeclSite: siteKey}
	}
	return r.unresolvedType(coll, info.file, written.Span, d.Name)
}

// fillDeclIDs sets mirror/editor/allocator IDs for a named decl ref
// according to its origin. Project types use the allocator (already
// registered during the symbol phase; lookup-only here, except the
// explicit StableID call which is idempotent pre-freeze).
func (r *Registry) fillDeclIDs(ref *ir.TypeRef, info *declInfo, a *alloc.Allocator) {
	d := info.decl
	switch info.origin {
	case OriginLibrary:
		// Mirror IDs are a single global space: the same component
		// name carries the same ID in every library file that
		// re-exports it, so the by-name entry is authoritative
		// even when the surviving map entry came from another file.
		if comp, ok := r.gen.Mirror.Components[d.Name]; ok && comp.ID != 0 {
			ref.MirrorID = comp.ID
			return
		}
		if en, ok := r.gen.Mirror.EnumByName[d.Name]; ok {
			ref.MirrorID = uint64(en.ID) // only reached for non-negative enum IDs
			if en.ID < 0 {
				ref.MirrorID = 0
			}
			return
		}
		// Library types without mirror rows (rare): allocate by site
		// so emit still has a stable identity.
		if a != nil {
			ref.AllocID = a.StableID(alloc.SpaceType, info.file+"\x00"+d.Name)
		}
	case OriginEditor:
		site := toolchain.Site{File: info.file, Name: d.Name}
		if c, ok := r.gen.Editor.Components[site]; ok {
			ref.EditorID = int64(c.ID)
			return
		}
		if en, ok := r.gen.Editor.Enums[site]; ok {
			ref.EditorID = en.ID
			return
		}
		if id, ok := r.gen.Editor.Tuples[site]; ok {
			ref.EditorID = int64(id)
			return
		}
		if a != nil {
			ref.AllocID = a.StableID(alloc.SpaceType, info.file+"\x00"+d.Name)
		}
	case OriginProject:
		if a != nil {
			ref.AllocID = a.StableID(alloc.SpaceType, info.file+"\x00"+d.Name)
		}
	}
}

func toolchainLibraryBase(file string) string {
	if i := strings.LastIndex(file, "/"); i >= 0 {
		return file[i+1:]
	}
	return file
}

// mirrorOrEditorNamed resolves library/editor define/alias decls
// through their pinned mirror/editor identities when present.
func (r *Registry) mirrorOrEditorNamed(info *declInfo) (ir.TypeRef, bool) {
	d := info.decl
	siteKey := info.file + "\x00" + d.Name
	if info.origin == OriginLibrary {
		if comp, ok := r.gen.Mirror.Components[d.Name]; ok {
			return r.mirrorRef(comp), true
		}
		return ir.TypeRef{}, false
	}
	if info.origin == OriginEditor {
		site := toolchain.Site{File: info.file, Name: d.Name}
		if c, ok := r.gen.Editor.Components[site]; ok {
			return ir.TypeRef{Kind: ir.TypeComponent, Head: d.Name, Text: d.Name, EditorID: int64(c.ID), DeclSite: siteKey}, true
		}
		if en, ok := r.gen.Editor.Enums[site]; ok {
			return ir.TypeRef{Kind: ir.TypeEnum, Head: d.Name, Text: d.Name, EditorID: en.ID, DeclSite: siteKey}, true
		}
		if id, ok := r.gen.Editor.Tuples[site]; ok {
			return ir.TypeRef{Kind: ir.TypeTuple, Head: d.Name, Text: d.Name, EditorID: int64(id), DeclSite: siteKey}, true
		}
	}
	return ir.TypeRef{}, false
}

func (r *Registry) mirrorRef(comp toolchain.Component) ir.TypeRef {
	kind := ir.TypeComponent
	carrier := ""
	if r.isScalarName(comp.Name) {
		kind = ir.TypeScalar
		carrier = comp.Name
		// Identity types are pinned but are not value carriers.
		switch comp.Name {
		case "object", "Type", "EventID", "Property", "Component":
			carrier = ""
		}
	}
	ref := ir.TypeRef{
		Kind: kind, Head: comp.Name, Text: comp.Name,
		MirrorID: comp.ID, Carrier: carrier,
	}
	if comp.Name == "Property" {
		// Property values store as int64 on the wire.
		ref.StorageID = r.gen.Descriptor.CarrierPins["int64"]
		ref.HasStorage = true
	}
	return ref
}

func (r *Registry) isScalarName(name string) bool {
	_, ok := r.gen.Descriptor.CarrierPins[name]
	return ok
}

// editorEnumByName finds an EditorGen enum by bare name in the
// snapshot. Duplicate names across sites are ambiguous and return
// false (stock generated enum names are unique in practice).
func (r *Registry) editorEnumByName(name string) (toolchain.EditorEnum, bool) {
	if r.editorEnumMap == nil {
		return toolchain.EditorEnum{}, false
	}
	en, ok := r.editorEnumMap[name]
	return en, ok
}

func carrierFromEnumItems(items []toolchain.EnumItem) string {
	carrier := ""
	for _, it := range items {
		kind := classifyJSONToken(it.Value)
		if kind == "" {
			continue
		}
		if carrier == "" {
			carrier = kind
		} else if carrier != kind {
			return ""
		}
	}
	if carrier == "" {
		return "int"
	}
	return carrier
}

func classifyJSONToken(v string) string {
	if len(v) >= 2 && v[0] == '"' {
		return "string"
	}
	if v == "true" || v == "false" {
		return "bool"
	}
	if v != "" && v != "null" {
		return "int"
	}
	return ""
}

// resolveEntityArg resolves the component argument of entity<T>.
func (r *Registry) resolveEntityArg(t *ast.TypeExpr, fromFile string, a *alloc.Allocator, register bool, coll *diag.Collector) ir.TypeRef {
	if t == nil {
		return ir.UnknownType()
	}
	// Entity component identities are mirror identities even when
	// the declaring library was not imported (entity<Player> with
	// no Camera import is stock-valid on real projects). A declared
	// type still shadows the mirror, so check declarations first
	// without diagnosing, then the mirror, then full resolution.
	if t.Kind == ast.TypeNamed && !strings.Contains(t.Name, ".") {
		if info := r.lookupTypeDecl(t.Name, fromFile); info == nil {
			if comp, ok := r.gen.Mirror.Components[t.Name]; ok {
				return ir.TypeRef{Kind: ir.TypeComponent, Head: comp.Name, Text: comp.Name, MirrorID: comp.ID}
			}
		}
	}
	// Entity args are named types (possibly qualified); reuse named
	// resolution but allow graph declarations as components.
	ref := r.resolveNamed(t, fromFile, a, register, coll, map[string]bool{})
	if ref.Kind == ir.TypeUnknown {
		return ref
	}
	if ref.Kind == ir.TypeComponent || ref.Kind == ir.TypeEnum || ref.Kind == ir.TypeTuple {
		return ref
	}
	// Scalars/other kinds are not valid entity components; keep the
	// ref (diagnosed at emit parity time if stock rejects) rather
	// than inventing a second error here.
	return ref
}

func (r *Registry) resolveGeneric(t *ast.TypeExpr, fromFile string, a *alloc.Allocator, register bool, coll *diag.Collector) ir.TypeRef {
	head := t.Name
	last := head
	if i := strings.LastIndex(head, "."); i >= 0 {
		last = head[i+1:]
	}
	if last == "entity" {
		var arg ir.TypeRef
		if len(t.Args) > 0 {
			arg = r.resolveEntityArg(t.Args[0], fromFile, a, register, coll)
		}
		text := "entity"
		if len(t.Args) > 0 {
			text = "entity<" + arg.Text + ">"
		}
		ref := ir.TypeRef{Kind: ir.TypeEntity, Head: "entity", Text: text, Args: []ir.TypeRef{arg}}
		if comp, ok := r.gen.Mirror.Components["entity"]; ok {
			ref.MirrorID = comp.ID
		}
		if len(t.Args) > 0 {
			// entity<T> stores as the component type T (stock
			// storage projection, proven by listener parity).
			ref.StorageID = arg.ID()
			ref.HasStorage = true
		}
		return ref
	}

	// Builtin generic families.
	if last == "List" || last == "Map" {
		args := make([]ir.TypeRef, len(t.Args))
		for i, at := range t.Args {
			args[i] = r.resolveType(at, fromFile, a, register, coll)
		}
		ref := ir.TypeRef{Kind: ir.TypeGeneric, Head: last, Args: args}
		if comp, ok := r.gen.Mirror.Components[last]; ok {
			ref.MirrorID = comp.ID
		}
		ref.Text = renderGeneric(last, args)
		r.registerDerived(&ref, a, register, coll, fromFile, t.Span)
		// Graph storage erases collections to their family carrier
		// (the generics-tagged builtin ID), unlike assembly prop
		// types which keep the instantiation's derived ID.
		ref.StorageID = r.gen.Descriptor.GenericsTags[last]
		ref.HasStorage = true
		return ref
	}

	// Custom generic instantiation: resolve the head declaration.
	headType := &ast.TypeExpr{Kind: ast.TypeNamed, Name: head, Span: t.Span}
	base := r.resolveNamed(headType, fromFile, a, register, coll, map[string]bool{})
	if base.Kind == ir.TypeUnknown {
		return base
	}
	args := make([]ir.TypeRef, len(t.Args))
	for i, at := range t.Args {
		args[i] = r.resolveType(at, fromFile, a, register, coll)
	}
	ref := base
	ref.Kind = ir.TypeGeneric
	ref.Args = args
	ref.Text = renderGeneric(base.Head, args)
	r.registerDerived(&ref, a, register, coll, fromFile, t.Span)
	ref.StorageID = ref.AllocID
	ref.HasStorage = true
	return ref
}

func (r *Registry) resolveFuncType(t *ast.TypeExpr, fromFile string, a *alloc.Allocator, register bool, coll *diag.Collector) ir.TypeRef {
	sig := &ir.FuncSig{Async: t.Async}
	for _, p := range t.Params {
		sig.Params = append(sig.Params, ir.ParamSig{
			Name: p.Name,
			Type: r.resolveType(p.Type, fromFile, a, register, coll),
			Out:  p.Out,
		})
	}
	if t.Result != nil {
		sig.Result = r.resolveType(t.Result, fromFile, a, register, coll)
	}
	ref := ir.TypeRef{Kind: ir.TypeFunc, Text: t.String(), Func: sig}
	r.registerDerived(&ref, a, register, coll, fromFile, t.Span)
	// Function values store through the FuncPoint carrier.
	ref.HasStorage = true
	if comp, ok := r.gen.Mirror.Components["FuncPoint"]; ok {
		ref.StorageID = comp.ID
	}
	return ref
}

func renderGeneric(head string, args []ir.TypeRef) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = a.Text
	}
	return head + "<" + strings.Join(parts, ",") + ">"
}

// registerDerived interns a generic/func type in the allocator
// during the symbol phase, or looks the entry up during lowering.
func (r *Registry) registerDerived(ref *ir.TypeRef, a *alloc.Allocator, register bool, coll *diag.Collector, file string, span ast.Span) {
	if a == nil {
		return
	}
	key := derivedKey(*ref)
	parts := derivedParts(*ref)
	if register {
		ref.AllocID = a.InternDerived(key, derivedKind(*ref), parts)
		if ref.AllocID == 0 && coll != nil {
			coll.Errorf("unresolved-type", file, span, "cannot allocate derived type %s", key)
		}
		return
	}
	if d, ok := a.DerivedLookup(key); ok {
		ref.AllocID = d.ID
	}
}

func derivedKind(ref ir.TypeRef) string {
	if ref.Kind == ir.TypeFunc {
		return "func"
	}
	return "struct"
}

func derivedParts(ref ir.TypeRef) []uint64 {
	var parts []uint64
	appendRef := func(t ir.TypeRef) { parts = append(parts, t.ID()) }
	switch ref.Kind {
	case ir.TypeGeneric, ir.TypeEntity, ir.TypeTuple:
		for _, a := range ref.Args {
			appendRef(a)
		}
	case ir.TypeFunc:
		if ref.Func != nil {
			for _, p := range ref.Func.Params {
				appendRef(p.Type)
			}
			appendRef(ref.Func.Result)
		}
	}
	return parts
}

// derivedKey is the structural identity of a derived type. It is
// built from child identities (mirror/editor/alloc IDs and decl
// sites), never from rendered text alone, so two spellings of the
// same type share one key while distinct structures never collide
// through text ambiguity.
func derivedKey(ref ir.TypeRef) string {
	return derivedKind(ref) + ":" + identityOf(ref)
}

func identityOf(t ir.TypeRef) string {
	switch t.Kind {
	case ir.TypeGeneric:
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = identityOf(a)
		}
		return "g:" + t.Head + "<" + strings.Join(parts, ",") + ">"
	case ir.TypeEntity:
		if len(t.Args) > 0 {
			return "entity<" + identityOf(t.Args[0]) + ">"
		}
		return "entity"
	case ir.TypeFunc:
		var sb strings.Builder
		sb.WriteString("func(")
		if t.Func != nil {
			for i, p := range t.Func.Params {
				if i > 0 {
					sb.WriteByte(',')
				}
				if p.Out {
					sb.WriteString("out ")
				}
				sb.WriteString(identityOf(p.Type))
			}
			sb.WriteString(")")
			sb.WriteString(identityOf(t.Func.Result))
		}
		return sb.String()
	case ir.TypeUnion:
		parts := make([]string, len(t.Parts))
		for i, p := range t.Parts {
			parts[i] = identityOf(p)
		}
		return "u:(" + strings.Join(parts, "|") + ")"
	case ir.TypeIntersect:
		parts := make([]string, len(t.Parts))
		for i, p := range t.Parts {
			parts[i] = identityOf(p)
		}
		return "i:(" + strings.Join(parts, "&") + ")"
	}
	if t.MirrorID != 0 {
		return "m:" + uitoa(t.MirrorID)
	}
	if t.EditorID != 0 {
		return "e:" + itoa64(t.EditorID)
	}
	if t.AllocID != 0 {
		return "a:" + uitoa(t.AllocID)
	}
	if t.DeclSite != "" {
		return "s:" + strings.ReplaceAll(t.DeclSite, "\x00", "/")
	}
	return "n:" + t.Head
}

func uitoa(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func itoa64(v int64) string {
	if v < 0 {
		return "-" + uitoa(uint64(-v))
	}
	return uitoa(uint64(v))
}

// enumCarrier determines an enum's value carrier: the [element T]
// decorator wins; otherwise the common literal kind of members
// (empty members abstain, matching stock auto-increment where the
// carrier defaults to int). Mixed carriers diagnose once.
func enumCarrier(d *ast.Decl, r *Registry, info *declInfo, a *alloc.Allocator, coll *diag.Collector) string {
	cacheKey := info.file + "\x00" + d.Name
	if r.enumCarrierCache != nil {
		r.carrierMu.Lock()
		cached, ok := r.enumCarrierCache[cacheKey]
		r.carrierMu.Unlock()
		if ok {
			return cached
		}
	}
	result := enumCarrierUncached(d, r, info, a, coll)
	if r.enumCarrierCache != nil {
		r.carrierMu.Lock()
		r.enumCarrierCache[cacheKey] = result
		r.carrierMu.Unlock()
	}
	return result
}

func enumCarrierUncached(d *ast.Decl, r *Registry, info *declInfo, a *alloc.Allocator, coll *diag.Collector) string {
	for _, dec := range d.Decorators {
		if dec.Name == "element" && len(dec.Types) > 0 {
			ref := r.resolveType(dec.Types[0], info.file, a, false, nil)
			if ref.Carrier != "" {
				return ref.Carrier
			}
			return ref.Head
		}
	}
	carrier := ""
	for _, m := range d.Members {
		if m.Init == nil {
			continue
		}
		kind := classifyLiteral(m.Init)
		if kind == "" {
			continue
		}
		if carrier == "" {
			carrier = kind
		} else if carrier != kind {
			if coll != nil {
				coll.Errorf("enum-carrier", info.file, m.Span, "enum %s mixes carriers %s and %s", d.Name, carrier, kind)
			}
			return ""
		}
	}
	if carrier == "" {
		return "int"
	}
	return carrier
}

func classifyLiteral(e *ast.Expr) string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case ast.ExprLit:
		switch e.Lit {
		case ast.LitInt:
			return "int"
		case ast.LitFloat:
			return "float"
		case ast.LitString, ast.LitRawString:
			return "string"
		case ast.LitBool:
			return "bool"
		case ast.LitColor:
			return "Color"
		}
	case ast.ExprUnary:
		if e.Op == "-" {
			return classifyLiteral(e.Operand)
		}
	case ast.ExprComposite:
		if e.Type != nil {
			switch e.Type.HeadName() {
			case "Vector2", "Vector3", "Quaternion":
				return e.Type.HeadName()
			}
		}
	}
	return ""
}
