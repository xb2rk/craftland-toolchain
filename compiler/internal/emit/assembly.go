package emit

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/parallel"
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
	componentBase        = 164 // builtin Component base ID
)

// EmitAssemblies encodes one Assembly message per header file
// (results sorted by path). Graph files never produce
// assemblies in this shape; header files always do, even when
// every section is empty.
// EmitAssemblies encodes assemblies in parallel: the index
// maps are read-only during encode (same audit as EmitGraphs)
// and the only per-file mutable state is
// curPath/assemblyTypes plus the Bag, so each file gets a
// builder clone and diagnostics merge back in input order.
// Results stay sorted by path.
func EmitAssemblies(files []*ir.File, deps Deps, workers int) ([]EmittedAssembly, *contract.Bag) {
	base := newBuilder(files, &deps)
	type emitted struct {
		msg *wire.Msg
		bag *contract.Bag
	}
	results := parallel.Map(context.Background(), parallel.Effective(workers), len(files), func(i int) emitted {
		f := files[i]
		if f == nil {
			return emitted{}
		}
		isHeader := strings.HasSuffix(f.Path, ".fcc") || strings.HasSuffix(f.Path, ".fcgt")
		if !isHeader && len(f.Headers) == 0 {
			return emitted{}
		}
		if deps.MsgCache != nil && deps.AssemblyKey != nil {
			if key := deps.AssemblyKey(f); key != "" {
				if msg, diags, ok := deps.MsgCache.Lookup(key, wire.MsgAssembly); ok {
					bag := &contract.Bag{}
					for _, d := range diags {
						bag.Add(d)
					}
					return emitted{msg: msg, bag: bag}
				}
				b := base.cloneForFile()
				em := emitted{msg: b.emitAssemblyFile(f), bag: b.bag}
				deps.MsgCache.Store(key, em.msg, em.bag.Items())
				return em
			}
		}
		b := base.cloneForFile()
		return emitted{msg: b.emitAssemblyFile(f), bag: b.bag}
	})
	bag := &contract.Bag{}
	var out []EmittedAssembly
	for i, f := range files {
		bag.Merge(results[i].bag)
		if results[i].msg != nil {
			out = append(out, EmittedAssembly{Path: f.Path, Msg: results[i].msg})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, bag
}

func (b *builder) tupleAssemblyOn() bool {
	return b.deps.TupleAssembly
}

// assemblyAccum collects one file's assembly sections in
// emit order; assemblyHeader appends, the dispatcher renders.
type assemblyAccum struct {
	typeMap  []*wire.Msg
	cmpProps []*wire.Msg
	compList []*wire.Msg
	enums    []*wire.Msg
	events   []*wire.Msg
}

// assemblyHeader appends one header's assembly sections
// into acc by direct switch on its kind, in header order.
// It reports whether the kind has an assembly case (the
// none kinds below carry no assembly declaration in stock
// blobs; anything else is unsupported by the caller).
func (b *builder) assemblyHeader(f *ir.File, h ir.HeaderDecl, acc *assemblyAccum) bool {
	switch h.Kind {
	case ir.HeaderEnum:
		if em, um := b.emitEnumAssembly(h); em != nil {
			acc.enums = append(acc.enums, em)
			acc.typeMap = append(acc.typeMap, um)
		}
	case ir.HeaderDefine:
		if um := b.emitDefineAssembly(h); um != nil {
			acc.typeMap = append(acc.typeMap, um)
		}
	case ir.HeaderAlias:
		if pl, ok := h.Payload.(*ir.AliasHeaderPayload); ok {
			acc.typeMap = append(acc.typeMap, b.emitAliasEntries(pl.Type, h, f.Path+"#"+h.Name)...)
		}
	case ir.HeaderTuple:
		if b.assemblyTypes != nil {
			pl := h.Payload.(*ir.TupleHeaderPayload)
			um, props, comp := b.emitTupleAssembly(h, pl.Fields)
			if um != nil {
				acc.typeMap = append(acc.typeMap, um)
				acc.cmpProps = append(acc.cmpProps, props...)
				acc.compList = append(acc.compList, comp)
			}
		}
	case ir.HeaderComponent:
		pl := h.Payload.(*ir.ComponentHeaderPayload)
		um, props, comp := b.emitComponentAssembly(h, pl)
		if um != nil {
			acc.typeMap = append(acc.typeMap, um)
			acc.cmpProps = append(acc.cmpProps, props...)
			acc.compList = append(acc.compList, comp)
		}
	case ir.HeaderEvent:
		if ev := b.emitEventAssembly(h); ev != nil {
			acc.events = append(acc.events, ev)
		}
	case ir.HeaderFuncPoint, ir.HeaderFunc, ir.HeaderDeclareGraph:
		// No assembly declaration in stock blobs.
	default:
		return false
	}
	return true
}

// AssemblyHeaderKinds lists the ir.HeaderKind values
// assemblyHeader handles, in switch order. Archguard proves
// this equal to ir.AllHeaderKinds.
func AssemblyHeaderKinds() []ir.HeaderKind {
	return []ir.HeaderKind{
		ir.HeaderEnum, ir.HeaderDefine, ir.HeaderAlias,
		ir.HeaderTuple, ir.HeaderComponent, ir.HeaderEvent,
		ir.HeaderFuncPoint, ir.HeaderFunc, ir.HeaderDeclareGraph,
	}
}

// assemblyHeaderOrder is stock's TypeMap emission order
// (OB56 probe, mini-facts Types/Types2): every
// non-component header first in source order (alias/enum/
// tuple/define entries in file order), then component
// headers in source order. The pass split is stock's; do not
// collapse it into plain source order.
func assemblyHeaderOrder(headers []ir.HeaderDecl) []int {
	order := make([]int, 0, len(headers))
	for pass := 0; pass < 2; pass++ {
		for i, h := range headers {
			isComp := h.Kind == ir.HeaderComponent
			if (pass == 1) == isComp {
				order = append(order, i)
			}
		}
	}
	return order
}

func (b *builder) emitAssemblyFile(f *ir.File) *wire.Msg {
	b.curPath = f.Path
	b.assemblyTypes = nil
	var genByHeader [][]genericDecl
	if b.tupleAssemblyOn() {
		// Generic declarations are collected from this
		// file's own header type positions grouped by first
		// referencing header (the pre-pass is internal to emit).
		// The
		// map remains the tuple-row gate (non-nil iff the
		// contract is on); messages materialize interleaved
		// after their referencing declaration below.
		genByHeader = b.collectHeaderGenericsByHeader(f)
		b.assemblyTypes = map[uint64]*wire.Msg{}
		for _, per := range genByHeader {
			for _, decl := range per {
				b.assemblyTypes[decl.id] = assemblyGenericMsg(decl.id, decl.family, decl.parts)
			}
		}
	}
	acc := &assemblyAccum{}
	for _, hi := range assemblyHeaderOrder(f.Headers) {
		h := f.Headers[hi]
		appendGroup := func() {
			if genByHeader == nil {
				return
			}
			for _, decl := range genByHeader[hi] {
				acc.typeMap = append(acc.typeMap, b.assemblyTypes[decl.id])
			}
		}
		// Stock order: generics first referenced by this
		// declaration follow its entry immediately, in
		// encounter order — not sorted at the end of the map.
		// Alias leaves are the exception: their generic
		// entries precede the alias entry itself (probe
		// 2026-12-30, AList shape).
		if h.Kind == ir.HeaderAlias {
			appendGroup()
		}
		if !b.assemblyHeader(f, h, acc) {
			b.unsupported(h.Span, "header kind %v assembly unsupported", h.Kind)
		}
		if h.Kind != ir.HeaderAlias {
			appendGroup()
		}
	}
	typeMap, cmpProps, compList, enums, events := acc.typeMap, acc.cmpProps, acc.compList, acc.enums, acc.events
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
	pl := h.Payload.(*ir.EnumHeaderPayload)
	itemType := uint64(3) // int pin fallback
	if pl.ElemCarrier != dialect.BuiltinUnknown {
		if pid, ok3 := pinOf(pl.ElemCarrier); ok3 {
			itemType = pid
		}
	}
	em := wire.NewMsg(wire.MsgEnumType)
	em.Set(wire.EnumType_TypeID, wire.VarintValue(tid.Uint64()))
	em.Set(wire.EnumType_ItemTypeID, wire.VarintValue(itemType))
	var next int64
	carrierT := scalarType(dialect.BuiltinInt)
	// Item carrier for literal encoding follows the item type pin;
	// the kind->target pick is the enumItemTargetByKind table
	// (carrier_behavior.go), defaulting to the int carrier.
	for _, mem := range pl.Members {
		var val *wire.Msg
		if mem.Value != nil {
			lt := carrierT
			if lp, ok := mem.Value.Payload.(*ir.LiteralPayload); ok {
				if tc, ok2 := enumItemTargetByKind[lp.Value.Kind]; ok2 {
					lt = scalarType(tc)
				}
				if n, ok3 := lp.Value.Int64(); ok3 {
					next = n + 1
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
	if lp, ok := e.Payload.(*ir.LiteralPayload); ok {
		return b.encodeLiteral(lp, target, e.Span)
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
		if id, ok2 := b.assemblyTypeID(*pl.Domain); ok2 && id != 0 {
			base = id
		}
	}
	return ugcTypeMsg(1, []uint64{base}, tid.Uint64(), h.Name)
}

// emitAliasEntries renders the recursive alias tree:
// leaves collect AcceptTypeIDs, `&` nodes collect
// BaseTypeIDs, non-leaf children get allocated child entries
// (post-order: children before parents).
func (b *builder) emitAliasEntries(t ir.TypeRef, h ir.HeaderDecl, site string) []*wire.Msg {
	var out []*wire.Msg
	// Cyclic aliases are legal source (stock accepts them);
	// the seen-set stops the entry recursion on a revisit
	// while both entries still reference each other's IDs.
	seen := map[dialect.ID]bool{}
	var emit func(t ir.TypeRef, id dialect.ID, name, site string)
	emit = func(t ir.TypeRef, id dialect.ID, name, site string) {
		if seen[id] {
			return
		}
		seen[id] = true
		field := wire.UgcType_AcceptTypeIDs
		var refs []uint64
		if _, isAlias := t.Payload.(*ir.AliasPayload); !isAlias {
			if rid, ok := b.assemblyTypeID(t); ok {
				refs = append(refs, rid)
			} else {
				b.diag(RuleEmitMissingID, h.Span, "alias %s leaf type unresolved", h.Name)
			}
		} else if ap, ok := t.Payload.(*ir.AliasPayload); ok {
			if ap.Op == ir.AliasAnd {
				field = wire.UgcType_BaseTypeIDs
			}
			for i, alt := range ap.Alternatives {
				if _, altIsAlias := alt.Payload.(*ir.AliasPayload); !altIsAlias {
					if rid, ok := b.assemblyTypeID(alt); ok {
						refs = append(refs, rid)
					} else {
						b.diag(RuleEmitMissingID, h.Span, "alias %s leaf type unresolved", h.Name)
					}
				} else {
					ap2, _ := alt.Payload.(*ir.AliasPayload)
					if ap2 == nil || !ap2.HasChildID {
						b.diag(RuleEmitMissingID, h.Span, "alias %s nested entry ID unresolved", h.Name)
						continue
					}
					childID := ap2.ChildID
					emit(alt, childID, "", site+"/"+strconv.Itoa(i))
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
	var props []*wire.Msg
	var positions []uint64
	for i := range fields {
		fld := &fields[i]
		pid, ok := fld.PropID.Uint64(), fld.HasPropID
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
		if bt.IDs.HasDeclared {
			bid = bt.IDs.Declared.Uint64()
		} else if bt.IDs.HasStorage {
			bid = bt.IDs.Storage.Uint64()
		}
		if bid == 0 || bid == tid.Uint64() {
			b.diag(RuleEmitMissingID, h.Span, "component %s base %s unresolved", h.Name, namedDisplayName(bt))
			continue
		}
		baseIDs = append(baseIDs, bid)
	}
	return ugcTypeMsg(2, baseIDs, tid.Uint64(), h.Name), props, comp
}

// assemblyPropertyType resolves a property type ID.
// Resolution uses derived-ID semantics (interned shapes and
// the 1/216 all-object collapse), not the
// storage projection used at graph call sites. Derived
// generic declarations are collected per file at encode
// time (collectHeaderGenerics, generics.go), never as a
// side-effect of property resolution.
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
	if _, isScalar := t.Payload.(*ir.ScalarTypePayload); isScalar {
		return pinOf(t.Carrier)
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity && len(gp.Args) == 0 {
		return pinOf(dialect.BuiltinEntity)
	}
	return b.storageTypeIDOK(t)
}

// emitFieldDefault encodes a field initializer default. Pure
// literal handling: unboxed int64 assembly ints, entity-typed
// fields skipped, nil omitted; other lowered values pass
// through the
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
	if lp, ok := init.Payload.(*ir.LiteralPayload); ok {
		if lp.Value.Kind == dialect.LitNil {
			return nil
		}
		if fld.Type != nil {
			if msg, ok := assemblyDefaultInt(lp.Value, *fld.Type); ok {
				return msg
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
