package emit

// Phase 3 slice 2: assembly (.fccb) emitter for .fcc files.
// Field layout mirrors internal/compwire Schemas (vendored in
// ./wire) and is verified against stock dumps (phase3dump_test.go):
//
//   - enum decl   -> UgcType{declare:1, base:[itemType], id, name}
//     + EnumType{tid, itemType, items(name, VarValue), name}
//   - component   -> UgcType{declare:2, base:[164], id, name}
//     + TypeProp{id, type, default?, attributes:4, name}
//     + TypeComp{id, props:[...]}
//   - type/alias  -> UgcType{declare:1, base:[resolvedTarget], id, name}
//   - header event-> CustomEvent{id, name} (args filled in later slice)
//
// Comparison against stock is canonical (name/owner level), never
// byte level: numeric IDs come from the deterministic allocator.

import (
	"maps"
	"slices"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// TypeOperandPlan is one captured typeof witness from emission: the
// emitted wire root and the operand marks recorded while emitting it
// (see EmitCtx.TypeOperands). The parity comparator binds these
// structural anchors instead of replaying emission.
type TypeOperandPlan struct {
	Root   *wire.Msg
	Schema string
	Marks  map[*wire.Msg]uint64
}

type EmitCtx struct {
	Alloc         *alloc.Allocator
	Editor        *loader.EditorSnapshot
	Idx           *bind.Index
	BS            *loader.BuiltinSymbol
	Unresolved    map[string]bool
	File          string
	assemblyTypes map[uint64]*wire.Msg
	usedDerived   map[string]alloc.DerivedType
	TypeOperands  map[*wire.Msg]uint64
	// Opcodes/Carriers are the generation tables (descriptor-fed);
	// zero/nil falls back to the embedded defaults via helpers.
	Opcodes  bind.OpcodeTable
	Carriers *carrier.Registry
}

func (c *EmitCtx) carriers() *carrier.Registry {
	if c.Carriers != nil {
		return c.Carriers
	}
	return carrier.Table
}

func (c *EmitCtx) opcodes() bind.OpcodeTable {
	if c.Opcodes.InvokeGraphFunc != 0 {
		return c.Opcodes
	}
	return bind.DefaultOpcodeTable()
}

func (c *EmitCtx) recordDerived(key string) {
	if c.usedDerived == nil {
		return
	}
	if t, ok := c.Alloc.DerivedTable()[key]; ok {
		c.usedDerived[key] = t
	}
}

func (c *EmitCtx) unres(what string) {
	if c.Unresolved == nil {
		c.Unresolved = map[string]bool{}
	}
	c.Unresolved[c.File+":"+what] = true
}

// typeIDOf resolves a type-expression text to an ID.
func (c *EmitCtx) typeIDOf(text string) uint64 {
	return c.typeIDOfSource(syntax.SourceType{Text: strings.TrimSpace(text), File: c.File})
}

// typeIDOfSource delegates to bind type resolution (V2-3e-3b); the
// emit context shares its unresolved/usedDerived maps with the bind
// context so diagnostics and interning stay coherent.
func (c *EmitCtx) typeIDOfSource(t syntax.SourceType) uint64 {
	g := bind.GraphCtx{Editor: c.Editor, Alloc: c.Alloc, Idx: c.Idx, BS: c.BS, Unresolved: c.Unresolved, File: c.File, Display: displayPath(c.File), UsedDerived: c.usedDerived, TypeOperands: c.TypeOperands}
	id := g.TypeIDOfSource(t)
	c.Unresolved = g.Unresolved
	c.usedDerived = g.UsedDerived
	return id
}

// emitAssemblyForFile builds the Assembly Msg for one indexed file, or
// nil when the file declares nothing assembly-shaped.
func EmitAssemblyForFile(fi *syntax.FileIndex, ctx *EmitCtx) *wire.Msg {
	var typeMap, cmpProps, compList, enums, events []*wire.Msg
	ctx.assemblyTypes = nil
	if ctx.Editor != nil && ctx.Editor.Contract.TupleAssembly {
		ctx.assemblyTypes = map[uint64]*wire.Msg{}
	}
	for _, d := range fi.Decls {
		switch d.Kind {
		case "enum":
			tid := ctx.Alloc.Types[d.Name]
			items, itemType, valid := enumItems(d)
			if !valid || (d.ElementType != "" && ctx.BS.TypesByName[d.ElementType] != itemType) {
				ctx.unres("enum-value:" + d.Name)
			}
			enums = append(enums, &wire.Msg{V: map[int][]any{
				wire.EnumTypeFieldTypeID:   {tid},
				2:                          {itemType},
				wire.EnumTypeFieldItemData: wire.MsgsToAny(items),
				wire.EnumTypeFieldName:     {d.Name},
			}})
			typeMap = append(typeMap, ugcTypeMsg(1, []uint64{itemType}, tid, d.Name))
		case "type":
			ctx.unres("Error_IdentifierUndefined:" + d.Name)
		case "alias":
			typeMap = append(typeMap, ctx.emitAlias(d)...)
		case "funcpoint":
			// Function declaration types are bound from code sites. The stock
			// header blob carries no runtime type declaration for them.
		case "tuple":
			if ctx.assemblyTypes != nil {
				typ, props, layout := ctx.emitTupleDeclaration(d)
				typeMap = append(typeMap, typ)
				cmpProps = append(cmpProps, props...)
				compList = append(compList, layout)
			}
		case "component":
			cid := ctx.Alloc.Types[d.Name]
			// Component base ID is a pinned mirror ID from the carrier
			// registry (descriptor-fed), not a literal here.
			componentPin, _ := ctx.carriers().PinID("Component")
			bases := []uint64{componentPin}
			g := bind.GraphCtx{Editor: ctx.Editor, Idx: ctx.Idx, Alloc: ctx.Alloc, BS: ctx.BS, File: fi.Path, Opcodes: ctx.opcodes(), Carriers: ctx.carriers()}
			for _, base := range d.ComponentBases {
				id := g.ComponentType(base)
				if id == 0 || id == cid {
					ctx.unres("unresolved component relation:" + d.Name + ":" + base)
					continue
				}
				bases = append(bases, id)
			}
			typeMap = append(typeMap, ugcTypeMsg(2, bases, cid, d.Name))
			propIDs := []uint64{}
			for _, m := range d.Members {
				if m.Kind != "field" {
					continue
				}
				pid := ctx.Alloc.Props[d.Name+"."+m.Name]
				propIDs = append(propIDs, pid)
				attributes := uint64(4)
				if m.ReadOnly {
					attributes |= 32
				}
				pm := &wire.Msg{V: map[int][]any{
					wire.TypePropFieldID:   {pid},
					wire.TypePropFieldType: {ctx.assemblyPropertyTypeFor(syntax.SourceType{Text: m.TypeText, File: fi.Path, Node: m.TypeNode})},
					4:                      {attributes},
					wire.TypePropFieldName: {m.Name},
				}}
				if dv := defaultValueMsg(m, ctx); dv != nil {
					pm.V[3] = []any{dv}
				}
				cmpProps = append(cmpProps, pm)
			}
			compList = append(compList, &wire.Msg{V: map[int][]any{
				wire.TypeCompFieldID:    {cid},
				wire.TypeCompFieldProps: {propIDs},
			}})
		case "event":
			file := d.File
			if file == "" {
				file = fi.Path
			}
			ev := &wire.Msg{V: map[int][]any{
				wire.CustomEventFieldID:   {ctx.Alloc.EventID(file, d.Name)},
				wire.CustomEventFieldName: {d.Name},
			}}
			var types []uint64
			var names []any
			for _, p := range d.Params {
				types = append(types, ctx.typeIDOfSource(syntax.SourceType{Text: p.Type, File: file, Node: p.TypeNode}))
				names = append(names, p.Name)
			}
			if len(types) != 0 {
				ev.V[wire.CustomEventFieldArgsType] = []any{types}
				ev.V[5] = names
			}
			events = append(events, ev)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(ctx.assemblyTypes)) {
		typeMap = append(typeMap, ctx.assemblyTypes[id])
	}
	// Stock emits an (often empty) assembly for every header file,
	// including tuple-only files, but never for graph (.fcg) files.
	// Mirror that: header files always get an assembly; graph files
	// only when they declare assembly-shaped header decls (rare).
	isHeader := strings.HasSuffix(fi.Path, ".fcc") || strings.HasSuffix(fi.Path, ".fcgt")
	if len(typeMap) == 0 && len(enums) == 0 && len(events) == 0 {
		if !isHeader {
			return nil
		}
	}
	asm := &wire.Msg{V: map[int][]any{5: {displayPath(fi.Path)}}}
	tt := &wire.Msg{V: map[int][]any{}}
	if len(typeMap) > 0 {
		tt.V[wire.TypeTreeFieldTypeMap] = wire.MsgsToAny(typeMap)
	}
	if len(cmpProps) > 0 {
		tt.V[wire.TypeTreeFieldCmpProps] = wire.MsgsToAny(cmpProps)
	}
	if len(compList) > 0 {
		tt.V[wire.TypeTreeFieldComponents] = wire.MsgsToAny(compList)
	}
	if len(tt.V) > 0 {
		asm.V[wire.AssemblyFieldCustomTypeMap] = []any{tt}
	}
	if len(enums) > 0 {
		asm.V[wire.AssemblyFieldCustomEnumData] = wire.MsgsToAny(enums)
	}
	if len(events) > 0 {
		asm.V[wire.AssemblyFieldCustomEventData] = wire.MsgsToAny(events)
	}
	return asm
}

func ugcTypeMsg(declare uint64, base []uint64, id uint64, name string) *wire.Msg {
	return &wire.Msg{V: map[int][]any{
		wire.UgcTypeFieldDeclare:     {declare},
		wire.UgcTypeFieldBaseTypeIDs: {base},
		wire.UgcTypeFieldID:          {id},
		wire.UgcTypeFieldName:        {name},
	}}
}

// enumItems builds EnumItem messages and decides the item type:
// string if any explicit item value is a quoted string, else int.
// Missing values auto-increment from the previous explicit value
// (stock behaviour verified on ResultCode: UnknownError=-1 explicit,
// following items continue from it).
func enumItems(d syntax.Decl) ([]*wire.Msg, uint64, bool) {
	values, kind, valid := carrier.DecodeEnumValues(d)
	var items []*wire.Msg
	for _, item := range values {
		val := bind.EnumWireValue(item, "", false, carrier.Table)
		if val == nil {
			valid = false
			continue
		}
		items = append(items, wire.NewMsg(map[int][]any{wire.EnumItemFieldName: wire.S1(item.Name), wire.EnumItemFieldValue: wire.Sub(val)}))
	}
	return items, kind, valid
}

// Assembly int64 field defaults use an unboxed integer. Graph code boxes
// explicit int64 casts.
func defaultValueMsg(m syntax.Member, ctx *EmitCtx) *wire.Msg {
	t := strings.TrimSpace(m.InitText)
	if t == "" {
		return nil
	}
	tt := strings.TrimSpace(m.TypeText)
	if strings.HasPrefix(tt, "entity<") {
		return nil
	}
	if tt == "Type" {
		g := bind.GraphCtx{Editor: ctx.Editor, Alloc: ctx.Alloc, Idx: ctx.Idx, BS: ctx.BS, File: ctx.File,
			Unresolved: ctx.Unresolved, TypeOperands: ctx.TypeOperands}
		if value, ok := g.BindTypeValue(m.InitNode); ok {
			return g.LowerOperand(value)
		}
	}
	switch tt {
	case "bool", "float", "string":
		if value := ctx.carriers().EncodeLiteral(t, tt); value != nil {
			return value
		}
	default:
		if n, ok := syntax.ParseIntegerLiteral(t); ok {
			return wire.VarValueInt(n)
		}
	}
	ctx.unres(m.Name + ":default:" + tt + "=" + t)
	return nil
}

func displayPath(file string) string {
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}
