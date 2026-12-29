package emit

import (
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/wire"
)

// EmittedAssembly pairs a header path with its encoded
// Assembly (.fccb) message.
type EmittedAssembly struct {
	Path string
	Msg  *wire.Msg
}

const (
	assemblyTupleDeclare = 64
	componentBase        = 164 // builtin Component base ID (V1 validate.go)
)

// EmitAssemblies encodes one Assembly message per header file
// (results sorted by path). Graph files never produce
// assemblies in this shape; header files always do, even when
// every section is empty (V1 presence rule).
func EmitAssemblies(files []*ir.File, deps Deps) ([]EmittedAssembly, *contract.Bag) {
	b := newBuilder(files, &deps)
	var out []EmittedAssembly
	for _, f := range files {
		if f == nil {
			continue
		}
		isHeader := strings.HasSuffix(f.Path, ".fcc") || strings.HasSuffix(f.Path, ".fcgt")
		if !isHeader && len(f.Headers) == 0 {
			continue
		}
		if msg := b.emitAssemblyFile(f); msg != nil {
			out = append(out, EmittedAssembly{Path: f.Path, Msg: msg})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, b.bag
}

func (b *builder) tupleAssemblyOn() bool {
	return b.deps.Editor != nil && b.deps.Editor.Contract.TupleAssembly
}

// assemblyCtx is the per-header input of emit-assembly's
// decl-kind handler table (Phase 8R Inc3): each row's Try
// matches ctx.h.Kind and appends into ctx.acc in header order.
type assemblyCtx struct {
	b   *builder
	f   *ir.File
	h   ir.HeaderDecl
	acc *assemblyAccum
}

// assemblyAccum collects one file's assembly sections in
// emit order; rows append, the dispatcher renders.
type assemblyAccum struct {
	typeMap  []*wire.Msg
	cmpProps []*wire.Msg
	compList []*wire.Msg
	enums    []*wire.Msg
	events   []*wire.Msg
}

// assemblyHeaderRow couples one ir.HeaderKind with its
// ordered rule row (see lower.headerRow for the shape).
type assemblyHeaderRow struct {
	Kind ir.HeaderKind
	Row  contract.Row[assemblyCtx, bool]
}

// assemblyHeaderRows is emit's decl-kind handler table.
// Rows match disjoint kinds, so order is provenance, not
// priority.
var assemblyHeaderRows = []assemblyHeaderRow{
	{Kind: ir.HeaderEnum, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-enum", Why: "enum decl emits enum data + declare-1 type entry", Source: "V1 assembly switch HeaderEnum; V1 emit/assembly.go"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			if ctx.h.Kind != ir.HeaderEnum {
				return false, false
			}
			if em, um := ctx.b.emitEnumAssembly(ctx.h); em != nil {
				ctx.acc.enums = append(ctx.acc.enums, em)
				ctx.acc.typeMap = append(ctx.acc.typeMap, um)
			}
			return true, true
		}}},
	{Kind: ir.HeaderDefine, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-define", Why: "define decl emits declare-1 type entry over its domain", Source: "V1 assembly switch HeaderDefine; V1 emit/assembly.go"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			if ctx.h.Kind != ir.HeaderDefine {
				return false, false
			}
			if um := ctx.b.emitDefineAssembly(ctx.h); um != nil {
				ctx.acc.typeMap = append(ctx.acc.typeMap, um)
			}
			return true, true
		}}},
	{Kind: ir.HeaderAlias, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-alias", Why: "alias decl emits the recursive alias entry tree", Source: "V1 assembly switch HeaderAlias; V1 emit/aliases.go"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			if ctx.h.Kind != ir.HeaderAlias {
				return false, false
			}
			if pl, ok := ctx.h.Payload.(*ir.AliasHeaderPayload); ok {
				ctx.acc.typeMap = append(ctx.acc.typeMap, ctx.b.emitAliasEntries(pl.Type, ctx.h, ctx.f.Path+"#"+ctx.h.Name)...)
			}
			return true, true
		}}},
	{Kind: ir.HeaderTuple, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-tuple", Why: "tuple decl emits declare-64 entry + props + comp layout, gated on the tuple-assembly contract", Source: "V1 assembly switch HeaderTuple; V1 emit/assembly.go"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			if ctx.h.Kind != ir.HeaderTuple {
				return false, false
			}
			if ctx.b.assemblyTypes != nil {
				pl := ctx.h.Payload.(*ir.TupleHeaderPayload)
				um, props, comp := ctx.b.emitTupleAssembly(ctx.h, pl.Fields)
				if um != nil {
					ctx.acc.typeMap = append(ctx.acc.typeMap, um)
					ctx.acc.cmpProps = append(ctx.acc.cmpProps, props...)
					ctx.acc.compList = append(ctx.acc.compList, comp)
				}
			}
			return true, true
		}}},
	{Kind: ir.HeaderComponent, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-component", Why: "component decl emits declare-2 entry over builtin+bases + props + comp layout", Source: "V1 assembly switch HeaderComponent; V1 emit/assembly.go"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			if ctx.h.Kind != ir.HeaderComponent {
				return false, false
			}
			pl := ctx.h.Payload.(*ir.ComponentHeaderPayload)
			um, props, comp := ctx.b.emitComponentAssembly(ctx.h, pl)
			if um != nil {
				ctx.acc.typeMap = append(ctx.acc.typeMap, um)
				ctx.acc.cmpProps = append(ctx.acc.cmpProps, props...)
				ctx.acc.compList = append(ctx.acc.compList, comp)
			}
			return true, true
		}}},
	{Kind: ir.HeaderEvent, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-event", Why: "event decl emits custom-event entry with typed+named args", Source: "V1 assembly switch HeaderEvent; V1 emit/assembly.go"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			if ctx.h.Kind != ir.HeaderEvent {
				return false, false
			}
			if ev := ctx.b.emitEventAssembly(ctx.h); ev != nil {
				ctx.acc.events = append(ctx.acc.events, ev)
			}
			return true, true
		}}},
	{Kind: ir.HeaderFuncPoint, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-funcpoint-none", Why: "funcpoint decls carry no assembly declaration in stock blobs", Source: "V1 assembly switch has no case"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			return ctx.h.Kind == ir.HeaderFuncPoint, ctx.h.Kind == ir.HeaderFuncPoint
		}}},
	{Kind: ir.HeaderFunc, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-func-none", Why: "func header decls carry no assembly declaration in stock blobs", Source: "V1 assembly switch has no case"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			return ctx.h.Kind == ir.HeaderFunc, ctx.h.Kind == ir.HeaderFunc
		}}},
	{Kind: ir.HeaderDeclareGraph, Row: contract.Row[assemblyCtx, bool]{
		Rule: contract.Rule{ID: "asm-declaregraph-none", Why: "declare-graph decls carry no assembly declaration in stock blobs", Source: "V1 assembly switch has no case"},
		Try: func(ctx assemblyCtx) (bool, bool) {
			return ctx.h.Kind == ir.HeaderDeclareGraph, ctx.h.Kind == ir.HeaderDeclareGraph
		}}},
}

var assemblyRunRows = func() []contract.Row[assemblyCtx, bool] {
	out := make([]contract.Row[assemblyCtx, bool], 0, len(assemblyHeaderRows))
	for _, r := range assemblyHeaderRows {
		out = append(out, r.Row)
	}
	return out
}()

// AssemblyHeaderKinds lists the ir.HeaderKind values
// emit-assembly's handler table handles, in table order.
// Archguard proves this equal to ir.AllHeaderKinds (Phase 8R
// Inc3 exhaustiveness).
func AssemblyHeaderKinds() []ir.HeaderKind {
	out := make([]ir.HeaderKind, 0, len(assemblyHeaderRows))
	for _, r := range assemblyHeaderRows {
		out = append(out, r.Kind)
	}
	return out
}

func (b *builder) emitAssemblyFile(f *ir.File) *wire.Msg {
	b.curPath = f.Path
	b.assemblyTypes = nil
	if ids, ok := b.deps.Generics[f.Path]; ok {
		// Session pre-registered this file's generic
		// declarations (PreRegisterGenerics); encode only
		// materializes them, never registers (Inc3).
		b.assemblyTypes = map[uint64]*wire.Msg{}
		for _, id := range ids {
			if m, ok2 := b.genericDeclFor(id); ok2 {
				b.assemblyTypes[id] = m
			}
		}
	} else if b.tupleAssemblyOn() {
		b.assemblyTypes = map[uint64]*wire.Msg{}
	}
	acc := &assemblyAccum{}
	for _, h := range f.Headers {
		if _, _, handled := contract.RunOrdered(assemblyCtx{b: b, f: f, h: h, acc: acc}, assemblyRunRows); !handled {
			b.unsupported(h.Span, "header kind %v assembly unsupported", h.Kind)
		}
	}
	typeMap, cmpProps, compList, enums, events := acc.typeMap, acc.cmpProps, acc.compList, acc.enums, acc.events
	if b.assemblyTypes != nil {
		ids := make([]uint64, 0, len(b.assemblyTypes))
		for id := range b.assemblyTypes {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			typeMap = append(typeMap, b.assemblyTypes[id])
		}
	}
	asm := wire.NewMsg(wire.MsgAssembly)
	asm.Set(wire.Assembly_OriginalScriptPath, wire.StringValue(b.displayPath(f.Path)))
	if len(typeMap) > 0 || len(cmpProps) > 0 || len(compList) > 0 {
		tree := wire.NewMsg(wire.MsgTypeTree)
		for _, m := range typeMap {
			tree.Add(wire.TypeTree_TypeMap, wire.MessageValue{Msg: m})
		}
		for _, m := range cmpProps {
			tree.Add(wire.TypeTree_CmpProps, wire.MessageValue{Msg: m})
		}
		for _, m := range compList {
			tree.Add(wire.TypeTree_Components, wire.MessageValue{Msg: m})
		}
		asm.Set(wire.Assembly_CustomTypeMap, wire.MessageValue{Msg: tree})
	}
	for _, m := range enums {
		asm.Add(wire.Assembly_CustomEnumData, wire.MessageValue{Msg: m})
	}
	for _, m := range events {
		asm.Add(wire.Assembly_CustomEventData, wire.MessageValue{Msg: m})
	}
	return asm
}

func ugcTypeMsg(declare uint64, base []uint64, id uint64, name string) *wire.Msg {
	m := wire.NewMsg(wire.MsgUgcType)
	m.Set(wire.UgcType_Declare, wire.VarintValue(declare))
	if len(base) > 0 {
		m.Set(wire.UgcType_BaseTypeIDs, wire.PackedValue(append([]uint64(nil), base...)))
	}
	m.Set(wire.UgcType_ID, wire.VarintValue(id))
	if name != "" {
		m.Set(wire.UgcType_Name, wire.StringValue(name))
	}
	return m
}

func (b *builder) emitEnumAssembly(h ir.HeaderDecl) (*wire.Msg, *wire.Msg) {
	if !h.HasSymbol {
		b.diag(RuleEmitMissingID, h.Span, "enum %s has no allocated ID", h.Name)
		return nil, nil
	}
	tid := h.SymbolID
	itemType := uint64(3) // int pin fallback (V1 kind default)
	if sym, ok := b.numToSym[tid]; ok && b.deps.Reg != nil {
		if car, ok2 := b.deps.Reg.ScalarCarrier(sema.NamedType(sym)); ok2 {
			if pid, ok3 := pinOf(car); ok3 {
				itemType = pid
			}
		}
	}
	pl := h.Payload.(*ir.EnumHeaderPayload)
	em := wire.NewMsg(wire.MsgEnumType)
	em.Set(wire.EnumType_TypeID, wire.VarintValue(tid.Uint64()))
	em.Set(wire.EnumType_ItemTypeID, wire.VarintValue(itemType))
	var next int64
	carrierT := scalarType(dialect.BuiltinInt)
	if row, ok := dialect.CarrierOf(dialect.BuiltinInt); ok {
		_ = row
	}
	// Item carrier for literal encoding follows the item type pin.
	for _, mem := range pl.Members {
		var val *wire.Msg
		if mem.Value != nil {
			lt := carrierT
			if mem.Value.Kind == ir.ExprLiteral {
				if lp, ok := mem.Value.Payload.(*ir.LiteralPayload); ok {
					if lp.Kind == ir.LitString {
						lt = scalarType(dialect.BuiltinString)
					} else if lp.Kind == ir.LitColor {
						lt = scalarType(dialect.BuiltinColor)
					}
					if lp.Kind == ir.LitInt {
						if n, ok2 := parseIntLiteral(litText(lp)); ok2 {
							next = n + 1
						}
					}
				}
			}
			val = b.encodeLiteralValue(mem.Value, lt)
		} else {
			val = wire.VarValueInt(next)
			next++
		}
		item := wire.NewMsg(wire.MsgEnumItem)
		item.Set(wire.EnumItem_Name, wire.StringValue(mem.Name))
		item.Set(wire.EnumItem_Value, wire.MessageValue{Msg: val})
		em.Add(wire.EnumType_ItemData, wire.MessageValue{Msg: item})
	}
	em.Set(wire.EnumType_Name, wire.StringValue(h.Name))
	return em, ugcTypeMsg(1, []uint64{itemType}, tid.Uint64(), h.Name)
}

// encodeLiteralValue encodes a literal expr's payload with a
// plain fnCtx (enum/default positions have no locals).
func (b *builder) encodeLiteralValue(e *ir.Expr, target ir.TypeRef) *wire.Msg {
	if e.Kind == ir.ExprLiteral {
		if lp, ok := e.Payload.(*ir.LiteralPayload); ok {
			return b.encodeLiteral(lp, target, e.Span)
		}
	}
	fc := newFnCtx(b, nil, b.curPath, nil, 0)
	return b.emitValueExpr(fc, e)
}

func (b *builder) emitDefineAssembly(h ir.HeaderDecl) *wire.Msg {
	if !h.HasSymbol {
		b.diag(RuleEmitMissingID, h.Span, "define %s has no allocated ID", h.Name)
		return nil
	}
	tid := h.SymbolID
	base := tid.Uint64()
	if pl, ok := h.Payload.(*ir.DefineHeaderPayload); ok && pl.Domain != nil {
		if id, ok2 := b.storageTypeIDOK(*pl.Domain); ok2 && id != 0 {
			base = id
		}
	}
	return ugcTypeMsg(1, []uint64{base}, tid.Uint64(), h.Name)
}

// emitAliasEntries renders the recursive alias tree (V1
// emitAlias): leaves collect AcceptTypeIDs, `&` nodes collect
// BaseTypeIDs, non-leaf children get allocated child entries
// (post-order: children before parents).
func (b *builder) emitAliasEntries(t ir.TypeRef, h ir.HeaderDecl, site string) []*wire.Msg {
	var out []*wire.Msg
	var emit func(t ir.TypeRef, id dialect.ID, name, site string)
	emit = func(t ir.TypeRef, id dialect.ID, name, site string) {
		field := wire.UgcType_AcceptTypeIDs
		var refs []uint64
		if t.Class != ir.TypeAlias {
			if rid, ok := b.storageTypeIDOK(t); ok {
				refs = append(refs, rid)
			} else {
				b.diag(RuleEmitMissingID, h.Span, "alias %s leaf type unresolved", h.Name)
			}
		} else if ap, ok := t.Payload.(*ir.AliasPayload); ok {
			if ap.Op == ir.AliasAnd {
				field = wire.UgcType_BaseTypeIDs
			}
			for i, alt := range ap.Alternatives {
				if alt.Class != ir.TypeAlias {
					if rid, ok := b.storageTypeIDOK(alt); ok {
						refs = append(refs, rid)
					} else {
						b.diag(RuleEmitMissingID, h.Span, "alias %s leaf type unresolved", h.Name)
					}
				} else {
					if b.deps.Alloc == nil {
						b.diag(RuleEmitMissingID, h.Span, "alias %s nested entry needs allocator", h.Name)
						continue
					}
					childSite := site + "/" + strconv.Itoa(i)
					childID := b.deps.Alloc.StableID("alias", childSite)
					emit(alt, childID, "", childSite)
					refs = append(refs, childID.Uint64())
				}
			}
		}
		m := wire.NewMsg(wire.MsgUgcType)
		m.Set(wire.UgcType_Declare, wire.VarintValue(4))
		m.Set(wire.UgcType_ID, wire.VarintValue(id.Uint64()))
		if len(refs) > 0 {
			m.Set(field, wire.PackedValue(refs))
		}
		if name != "" {
			m.Set(wire.UgcType_Name, wire.StringValue(name))
		}
		out = append(out, m)
	}
	emit(t, h.SymbolID, h.Name, site)
	return out
}

// emitLayoutProps is the shared tuple/component layout
// helper: property messages in field order plus the
// TypeComp entry packing resolved prop IDs. The decl-kind
// entry (declare 64 vs declare 2) is each handler's own
// difference.
func (b *builder) emitLayoutProps(h ir.HeaderDecl, fields []ir.Field) (dialect.ID, []*wire.Msg, *wire.Msg, bool) {
	if !h.HasSymbol {
		b.diag(RuleEmitMissingID, h.Span, "decl %s has no allocated ID", h.Name)
		return 0, nil, nil, false
	}
	tid := h.SymbolID
	owner, hasOwner := b.numToSym[tid]
	var props []*wire.Msg
	var positions []uint64
	for i := range fields {
		fld := &fields[i]
		pid, ok := b.propIDFor(owner, hasOwner, fld.Name)
		if !ok {
			b.diag(RuleEmitMissingID, fld.Span, "prop %s.%s ID unresolved", h.Name, fld.Name)
			continue
		}
		positions = append(positions, pid)
		pm := wire.NewMsg(wire.MsgTypeProp)
		pm.Set(wire.TypeProp_ID, wire.VarintValue(pid))
		pm.Set(wire.TypeProp_Name, wire.StringValue(fld.Name))
		attrs := uint64(4)
		if fld.ReadOnly {
			attrs |= 32
		}
		pm.Set(wire.TypeProp_Attributes, wire.VarintValue(attrs))
		if fld.Type != nil {
			if pt := b.assemblyPropertyType(*fld.Type, fld.Span); pt != 0 {
				pm.Set(wire.TypeProp_Type, wire.VarintValue(pt))
			}
		}
		if dv := b.emitFieldDefault(fld); dv != nil {
			pm.Set(wire.TypeProp_DefaultValue, wire.MessageValue{Msg: dv})
		}
		props = append(props, pm)
	}
	comp := wire.NewMsg(wire.MsgTypeComp)
	comp.Set(wire.TypeComp_ID, wire.VarintValue(tid.Uint64()))
	if len(positions) > 0 {
		comp.Set(wire.TypeComp_Props, wire.PackedValue(positions))
	}
	return tid, props, comp, true
}

// emitTupleAssembly renders a tuple header: declare-64
// entry over the shared layout.
func (b *builder) emitTupleAssembly(h ir.HeaderDecl, fields []ir.Field) (*wire.Msg, []*wire.Msg, *wire.Msg) {
	tid, props, comp, ok := b.emitLayoutProps(h, fields)
	if !ok {
		return nil, nil, nil
	}
	um := wire.NewMsg(wire.MsgUgcType)
	um.Set(wire.UgcType_Declare, wire.VarintValue(assemblyTupleDeclare))
	um.Set(wire.UgcType_ID, wire.VarintValue(tid.Uint64()))
	um.Set(wire.UgcType_Name, wire.StringValue(h.Name))
	return um, props, comp
}

// emitComponentAssembly renders a component header:
// declare-2 entry over [builtin Component, ...bases] plus
// the shared layout.
func (b *builder) emitComponentAssembly(h ir.HeaderDecl, pl *ir.ComponentHeaderPayload) (*wire.Msg, []*wire.Msg, *wire.Msg) {
	tid, props, comp, ok := b.emitLayoutProps(h, pl.Fields)
	if !ok {
		return nil, nil, nil
	}
	baseIDs := []uint64{componentBase}
	for _, bt := range pl.Bases {
		bid := uint64(0)
		if bt.HasSymbol {
			bid = bt.SymbolID.Uint64()
		} else if bt.IDs.HasDeclared {
			bid = bt.IDs.Declared.Uint64()
		} else if bt.IDs.HasStorage {
			bid = bt.IDs.Storage.Uint64()
		}
		if bid == 0 || bid == tid.Uint64() {
			b.diag(RuleEmitMissingID, h.Span, "component %s base %s unresolved", h.Name, bt.Name)
			continue
		}
		baseIDs = append(baseIDs, bid)
	}
	return ugcTypeMsg(2, baseIDs, tid.Uint64(), h.Name), props, comp
}

func (b *builder) propIDFor(owner sema.SymbolID, hasOwner bool, member string) (uint64, bool) {
	if !hasOwner || b.deps.Reg == nil {
		return 0, false
	}
	id, _, ok := b.deps.Reg.PropBinding(owner, member, b.deps.Alloc)
	return id.Uint64(), ok
}

// assemblyPropertyType resolves a property type ID.
// Resolution follows V1 typeIDOfSource (derived-ID semantics:
// interned shapes and the 1/216 all-object collapse), not the
// storage projection used at graph call sites. Derived
// generic declarations are NOT registered here any more:
// session pre-registers them via PreRegisterGenerics before
// EmitAssemblies (Phase 8R Inc3), so encode has no
// side-effect beyond reading stamps.
func (b *builder) assemblyPropertyType(t ir.TypeRef, span contract.Span) uint64 {
	id, ok := b.assemblyTypeID(t)
	if !ok {
		b.diag(RuleEmitMissingID, span, "property type unresolved")
		return 0
	}
	return id
}

func (b *builder) assemblyTypeID(t ir.TypeRef) (uint64, bool) {
	if t.IDs.HasDeclared {
		return t.IDs.Declared.Uint64(), true
	}
	if t.HasSymbol {
		return t.SymbolID.Uint64(), true
	}
	if t.Class == ir.TypeScalar {
		return pinOf(t.Carrier)
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity && len(gp.Args) == 0 {
		return pinOf(dialect.BuiltinEntity)
	}
	return b.storageTypeIDOK(t)
}

// genericDeclFor materializes the assembly generic
// declaration for one pre-registered derived ID (V1
// emitAssemblyGeneric shape). Erased all-object families
// (1/216) are bare family entries; an ID with no frozen
// derived shape (or a non-List/Map kind) has no declaration.
func (b *builder) genericDeclFor(id uint64) (*wire.Msg, bool) {
	if id == 0 {
		return nil, false
	}
	if id == dialect.AssemblyFamilyList || id == dialect.AssemblyFamilyMap {
		return assemblyGenericMsg(id, id, nil), true
	}
	if b.deps.Alloc == nil {
		return nil, false
	}
	for _, dt := range b.deps.Alloc.DerivedTypes() {
		if dt.ID != id || len(dt.Parts) == 0 {
			continue
		}
		family := uint64(0)
		switch dt.Kind {
		case "List":
			family = dialect.AssemblyFamilyList
		case "Map":
			family = dialect.AssemblyFamilyMap
		}
		if family == 0 {
			return nil, false
		}
		return assemblyGenericMsg(id, family, dt.Parts), true
	}
	return nil, false
}

// genericCollectCtx is the per-header input of the pre-pass
// collect table: Collect reports each derived generic ID the
// header's property/event types reference, in encounter order.
type genericCollectCtx struct {
	b       *builder
	h       ir.HeaderDecl
	collect func(id uint64)
}

// genericCollectRow couples one ir.HeaderKind with its
// collect action for the generic pre-pass. Unlike the
// assembly handler table this is a gather (every header is
// visited), so rows are kind-keyed actions, not decisions.
type genericCollectRow struct {
	Kind    ir.HeaderKind
	Collect func(*genericCollectCtx)
}

func collectFieldGenerics(ctx *genericCollectCtx, fields []ir.Field) {
	for i := range fields {
		if fields[i].Type == nil {
			continue
		}
		if id, ok := ctx.b.assemblyTypeID(*fields[i].Type); ok {
			ctx.collect(id)
		}
	}
}

// genericCollectRows walks the type positions whose
// derived IDs need assembly declarations: tuple/component
// field types and event param types, per header in file
// order. All other kinds reference no property/event type
// and collect nothing.
var genericCollectRows = []genericCollectRow{
	{Kind: ir.HeaderTuple, Collect: func(ctx *genericCollectCtx) {
		collectFieldGenerics(ctx, ctx.h.Payload.(*ir.TupleHeaderPayload).Fields)
	}},
	{Kind: ir.HeaderComponent, Collect: func(ctx *genericCollectCtx) {
		collectFieldGenerics(ctx, ctx.h.Payload.(*ir.ComponentHeaderPayload).Fields)
	}},
	{Kind: ir.HeaderEvent, Collect: func(ctx *genericCollectCtx) {
		for _, prm := range ctx.h.Payload.(*ir.EventHeaderPayload).Params {
			if id, ok := ctx.b.assemblyTypeID(prm.Type); ok {
				ctx.collect(id)
			}
		}
	}},
	{Kind: ir.HeaderEnum, Collect: func(*genericCollectCtx) {}},
	{Kind: ir.HeaderDefine, Collect: func(*genericCollectCtx) {}},
	{Kind: ir.HeaderFuncPoint, Collect: func(*genericCollectCtx) {}},
	{Kind: ir.HeaderFunc, Collect: func(*genericCollectCtx) {}},
	{Kind: ir.HeaderDeclareGraph, Collect: func(*genericCollectCtx) {}},
	{Kind: ir.HeaderAlias, Collect: func(*genericCollectCtx) {}},
}

// PreRegisterGenerics computes, per header file, the derived
// generic IDs its assembly must declare, in encounter order
// recursing into derived part IDs. Session calls this
// explicitly after lower and passes the result in
// Deps.Generics; EmitAssemblies only materializes entries
// via genericDeclFor. Without the tuple-assembly contract
// the result is nil.
func PreRegisterGenerics(files []*ir.File, deps Deps) map[string][]uint64 {
	if deps.Editor == nil || !deps.Editor.Contract.TupleAssembly {
		return nil
	}
	b := newBuilder(files, &deps)
	out := map[string][]uint64{}
	for _, f := range files {
		if f == nil {
			continue
		}
		seen := map[uint64]bool{}
		var order []uint64
		var collect func(id uint64)
		collect = func(id uint64) {
			if id == 0 || seen[id] {
				return
			}
			if id == dialect.AssemblyFamilyList || id == dialect.AssemblyFamilyMap {
				seen[id] = true
				order = append(order, id)
				return
			}
			if b.deps.Alloc == nil {
				return
			}
			for _, dt := range b.deps.Alloc.DerivedTypes() {
				if dt.ID != id || len(dt.Parts) == 0 {
					continue
				}
				family := uint64(0)
				switch dt.Kind {
				case "List":
					family = dialect.AssemblyFamilyList
				case "Map":
					family = dialect.AssemblyFamilyMap
				}
				if family == 0 {
					return
				}
				seen[id] = true
				order = append(order, id)
				for _, part := range dt.Parts {
					collect(part)
				}
				return
			}
		}
		for _, h := range f.Headers {
			for _, row := range genericCollectRows {
				if row.Kind == h.Kind {
					row.Collect(&genericCollectCtx{b: b, h: h, collect: collect})
					break
				}
			}
		}
		if len(order) > 0 {
			out[f.Path] = order
		}
	}
	return out
}

func assemblyGenericMsg(id, family uint64, parts []uint64) *wire.Msg {
	m := wire.NewMsg(wire.MsgUgcType)
	m.Set(wire.UgcType_Declare, wire.VarintValue(dialect.AssemblyGenericDeclare))
	m.Set(wire.UgcType_ID, wire.VarintValue(id))
	m.Set(wire.UgcType_GenericsID, wire.VarintValue(family))
	if len(parts) > 0 && parts[0] != 0 {
		m.Set(wire.UgcType_T0ID, wire.VarintValue(parts[0]))
	}
	if len(parts) > 1 && parts[1] != 0 {
		m.Set(wire.UgcType_T1ID, wire.VarintValue(parts[1]))
	}
	return m
}

// emitFieldDefault encodes a field initializer default. Pure
// literal handling mirrors V1 defaultValueMsg where shapes
// overlap (unboxed int64 assembly ints, entity-typed fields
// skipped, nil omitted); other lowered values pass through the
// value encoder with an empty frame.
func (b *builder) emitFieldDefault(fld *ir.Field) *wire.Msg {
	if fld.Init == nil {
		return nil
	}
	if fld.Type != nil {
		if gp, ok := fld.Type.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity {
			return nil
		}
	}
	init := fld.Init
	if lp, ok := init.Payload.(*ir.LiteralPayload); ok && init.Kind == ir.ExprLiteral {
		if lp.Kind == ir.LitNil {
			return nil
		}
		if lp.Kind == ir.LitInt && fld.Type != nil && carrierOf(*fld.Type) == dialect.BuiltinInt64 {
			if n, ok := parseIntLiteral(litText(lp)); ok {
				return wire.VarValueInt(n)
			}
		}
	}
	fc := newFnCtx(b, nil, b.curPath, nil, 0)
	v := b.emitValueExpr(fc, init)
	if v == nil || len(v.V) == 0 {
		return nil
	}
	return v
}

func (b *builder) emitEventAssembly(h ir.HeaderDecl) *wire.Msg {
	if !h.HasSymbol {
		b.diag(RuleEmitMissingID, h.Span, "event %s has no allocated ID", h.Name)
		return nil
	}
	pl := h.Payload.(*ir.EventHeaderPayload)
	ev := wire.NewMsg(wire.MsgCustomEvent)
	ev.Set(wire.CustomEvent_ID, wire.VarintValue(h.SymbolID.Uint64()))
	ev.Set(wire.CustomEvent_Name, wire.StringValue(h.Name))
	if len(pl.Params) > 0 {
		var types []uint64
		for _, prm := range pl.Params {
			types = append(types, b.assemblyPropertyType(prm.Type, prm.Span))
		}
		ev.Set(wire.CustomEvent_ArgsType, wire.PackedValue(types))
		for _, prm := range pl.Params {
			ev.Add(wire.CustomEvent_ArgsName, wire.StringValue(prm.Name))
		}
	}
	return ev
}
