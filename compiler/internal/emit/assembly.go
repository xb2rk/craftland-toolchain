package emit

import (
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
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
	assemblyTupleDeclare   = 64
	assemblyGenericDeclare = 16
	componentBase          = 164 // builtin Component base ID (V1 validate.go)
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

func (b *builder) emitAssemblyFile(f *ir.File) *wire.Msg {
	b.curPath = f.Path
	b.assemblyTypes = nil
	if b.tupleAssemblyOn() {
		b.assemblyTypes = map[uint64]*wire.Msg{}
	}
	var typeMap, cmpProps, compList, enums, events []*wire.Msg
	for _, h := range f.Headers {
		switch h.Kind {
		case ir.HeaderEnum:
			if em, um := b.emitEnumAssembly(h); em != nil {
				enums = append(enums, em)
				typeMap = append(typeMap, um)
			}
		case ir.HeaderDefine:
			if um := b.emitDefineAssembly(h); um != nil {
				typeMap = append(typeMap, um)
			}
		case ir.HeaderAlias:
			if pl, ok := h.Payload.(*ir.AliasHeaderPayload); ok {
				typeMap = append(typeMap, b.emitAliasEntries(pl.Type, h, f.Path+"#"+h.Name)...)
			}
		case ir.HeaderTuple:
			if b.assemblyTypes != nil {
				pl := h.Payload.(*ir.TupleHeaderPayload)
				um, props, comp := b.emitTupleLikeAssembly(h, pl.Fields, nil)
				if um != nil {
					typeMap = append(typeMap, um)
					cmpProps = append(cmpProps, props...)
					compList = append(compList, comp)
				}
			}
		case ir.HeaderComponent:
			pl := h.Payload.(*ir.ComponentHeaderPayload)
			um, props, comp := b.emitTupleLikeAssembly(h, pl.Fields, pl.Bases)
			if um != nil {
				typeMap = append(typeMap, um)
				cmpProps = append(cmpProps, props...)
				compList = append(compList, comp)
			}
		case ir.HeaderEvent:
			if ev := b.emitEventAssembly(h); ev != nil {
				events = append(events, ev)
			}
		case ir.HeaderFuncPoint, ir.HeaderFunc, ir.HeaderDeclareGraph:
			// No assembly declaration: stock header blobs carry
			// no runtime type/function declarations for these
			// (V1 assembly switch has no cases for them).
		default:
			b.unsupported(h.Span, "header kind %v assembly unsupported", h.Kind)
		}
	}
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
	em.Set(wire.EnumType_TypeID, wire.VarintValue(tid))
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
	return em, ugcTypeMsg(1, []uint64{itemType}, tid, h.Name)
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
	base := tid
	if pl, ok := h.Payload.(*ir.DefineHeaderPayload); ok && pl.Domain != nil {
		if id, ok2 := b.storageTypeIDOK(*pl.Domain); ok2 && id != 0 {
			base = id
		}
	}
	return ugcTypeMsg(1, []uint64{base}, tid, h.Name)
}

// emitAliasEntries renders the recursive alias tree (V1
// emitAlias): leaves collect AcceptTypeIDs, `&` nodes collect
// BaseTypeIDs, non-leaf children get allocated child entries
// (post-order: children before parents).
func (b *builder) emitAliasEntries(t ir.TypeRef, h ir.HeaderDecl, site string) []*wire.Msg {
	var out []*wire.Msg
	var emit func(t ir.TypeRef, id uint64, name, site string)
	emit = func(t ir.TypeRef, id uint64, name, site string) {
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
					refs = append(refs, childID)
				}
			}
		}
		m := wire.NewMsg(wire.MsgUgcType)
		m.Set(wire.UgcType_Declare, wire.VarintValue(4))
		m.Set(wire.UgcType_ID, wire.VarintValue(id))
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

func (b *builder) emitTupleLikeAssembly(h ir.HeaderDecl, fields []ir.Field, bases []ir.TypeRef) (*wire.Msg, []*wire.Msg, *wire.Msg) {
	if !h.HasSymbol {
		b.diag(RuleEmitMissingID, h.Span, "decl %s has no allocated ID", h.Name)
		return nil, nil, nil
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
	comp.Set(wire.TypeComp_ID, wire.VarintValue(tid))
	if len(positions) > 0 {
		comp.Set(wire.TypeComp_Props, wire.PackedValue(positions))
	}
	if h.Kind == ir.HeaderTuple {
		um := wire.NewMsg(wire.MsgUgcType)
		um.Set(wire.UgcType_Declare, wire.VarintValue(assemblyTupleDeclare))
		um.Set(wire.UgcType_ID, wire.VarintValue(tid))
		um.Set(wire.UgcType_Name, wire.StringValue(h.Name))
		return um, props, comp
	}
	baseIDs := []uint64{componentBase}
	for _, bt := range bases {
		bid := uint64(0)
		if bt.HasSymbol {
			bid = bt.SymbolID
		} else if id, ok := b.mirrorOrEditorTypeID(bt.Name); ok {
			bid = id
		}
		if bid == 0 || bid == tid {
			b.diag(RuleEmitMissingID, h.Span, "component %s base %s unresolved", h.Name, bt.Name)
			continue
		}
		baseIDs = append(baseIDs, bid)
	}
	return ugcTypeMsg(2, baseIDs, tid, h.Name), props, comp
}

func (b *builder) propIDFor(owner sema.SymbolID, hasOwner bool, member string) (uint64, bool) {
	if !hasOwner || b.deps.Reg == nil || b.deps.Alloc == nil {
		return 0, false
	}
	for _, m := range b.deps.Reg.MembersOf(owner) {
		if m.ID.Kind == sema.KindField && m.ID.Name == member {
			if id, ok := b.deps.Alloc.IDFor(alloc.SpaceProp, m.ID.String()); ok {
				return id, true
			}
		}
	}
	return 0, false
}

// assemblyPropertyType resolves a property type ID and
// registers derived generic declarations it references.
// Resolution follows V1 typeIDOfSource (derived-ID semantics:
// interned shapes and the 1/216 all-object collapse), not the
// storage projection used at graph call sites.
func (b *builder) assemblyPropertyType(t ir.TypeRef, span contract.Span) uint64 {
	id, ok := b.assemblyTypeID(t)
	if !ok {
		b.diag(RuleEmitMissingID, span, "property type unresolved")
		return 0
	}
	b.registerGeneric(id)
	return id
}

func (b *builder) assemblyTypeID(t ir.TypeRef) (uint64, bool) {
	if t.HasSymbol {
		return t.SymbolID, true
	}
	if t.Class == ir.TypeScalar {
		return pinOf(t.Carrier)
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity && len(gp.Args) == 0 {
		return pinOf(dialect.BuiltinEntity)
	}
	return b.storageTypeIDOK(t)
}

// registerGeneric records the assembly generic declaration
// for an interned derived ID (V1 emitAssemblyGeneric),
// recursing into part IDs. Erased all-object families (1/216)
// register bare family entries.
func (b *builder) registerGeneric(id uint64) {
	if b.assemblyTypes == nil || id == 0 {
		return
	}
	if _, exists := b.assemblyTypes[id]; exists {
		return
	}
	if id == dialect.AssemblyFamilyList || id == dialect.AssemblyFamilyMap {
		b.assemblyTypes[id] = assemblyGenericMsg(id, id, nil)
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
		b.assemblyTypes[id] = assemblyGenericMsg(id, family, dt.Parts)
		for _, part := range dt.Parts {
			b.registerGeneric(part)
		}
		return
	}
}

func assemblyGenericMsg(id, family uint64, parts []uint64) *wire.Msg {
	m := wire.NewMsg(wire.MsgUgcType)
	m.Set(wire.UgcType_Declare, wire.VarintValue(assemblyGenericDeclare))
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
	ev.Set(wire.CustomEvent_ID, wire.VarintValue(h.SymbolID))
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
