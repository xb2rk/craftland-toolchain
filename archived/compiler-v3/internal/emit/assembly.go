package emit

import (
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/alloc"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/toolchain"
	"craftland/compiler-v3/internal/wire"
)

type EmittedAssembly struct {
	Path string
	Msg  *wire.Msg
}

func (b *builder) emitAssembly(file *ir.File, decl *ast.File) *wire.Msg {
	if decl == nil {
		return nil
	}
	var typeMap, cmpProps, compList, enums, events []*wire.Msg
	for _, d := range decl.HeaderDecls {
		switch v := d.(type) {
		case *ast.EventHeaderDecl:
			id := b.eventDeclID(file.Path, v.Name)
			if id == 0 {
				continue
			}
			ev := wire.NewMsg(map[int][]any{
				wire.CustomEventFieldID:   wire.V64(id),
				wire.CustomEventFieldName: wire.S1(v.Name),
			})
			events = append(events, ev)
		case *ast.EnumDecl:
			name := v.Name.Type.Name
			tid := b.typeDeclID(file.Path, name)
			if tid == 0 {
				continue
			}
			items := make([]*wire.Msg, 0, len(v.Members))
			itemType := b.enumElementTypeID(file.Path, v)
			if itemType == 0 {
				itemType = b.scalarTypeID("int")
			}
			next := int64(0)
			for _, m := range v.Members {
				valMsg := wire.VarValueInt(next)
				if lit, ok := m.Value.(*ast.LiteralExpr); ok && lit != nil {
					switch lit.Kind {
					case ast.LitInt:
						n, err := strconv.ParseInt(strings.ReplaceAll(strings.TrimPrefix(lit.Text, "-"), "_", ""), 10, 64)
						if err == nil {
							if lit.Neg || strings.HasPrefix(lit.Text, "-") {
								n = -n
							}
							next = n
							valMsg = wire.VarValueInt(n)
						}
					case ast.LitString:
						s := lit.Text
						if len(s) >= 2 && s[0] == '"' {
							if u, err := strconv.Unquote(s); err == nil {
								s = u
							}
						}
						valMsg = wire.VarValueString(s)
					}
				}
				items = append(items, wire.NewMsg(map[int][]any{
					wire.EnumItemFieldName:  wire.S1(m.Name),
					wire.EnumItemFieldValue: wire.Sub(valMsg),
				}))
				next++
			}
			enums = append(enums, wire.NewMsg(map[int][]any{
				wire.EnumTypeFieldTypeID:     wire.V64(tid),
				wire.EnumTypeFieldItemTypeID: wire.V64(itemType),
				wire.EnumTypeFieldItemData:   wire.MsgsToAny(items),
				wire.EnumTypeFieldName:       wire.S1(name),
			}))
			typeMap = append(typeMap, ugcTypeMsg(1, []uint64{itemType}, tid, name))
		case *ast.TupleDecl:
			name := v.Name.Type.Name
			tid := b.typeDeclID(file.Path, name)
			if tid == 0 {
				continue
			}
			props, propIDs := b.emitTupleProps(file.Path, name, v.Fields)
			cmpProps = append(cmpProps, props...)
			compList = append(compList, wire.NewMsg(map[int][]any{
				wire.TypeCompFieldID:    wire.V64(tid),
				wire.TypeCompFieldProps: packedU64(propIDs),
			}))
			typeMap = append(typeMap, ugcTypeMsg(2, []uint64{164}, tid, name))
		case *ast.ComponentDecl:
			name := v.Name.Type.Name
			tid := b.typeDeclID(file.Path, name)
			if tid == 0 {
				continue
			}
			props, propIDs := b.emitTupleProps(file.Path, name, v.Fields)
			cmpProps = append(cmpProps, props...)
			compList = append(compList, wire.NewMsg(map[int][]any{
				wire.TypeCompFieldID:    wire.V64(tid),
				wire.TypeCompFieldProps: packedU64(propIDs),
			}))
			typeMap = append(typeMap, ugcTypeMsg(2, []uint64{164}, tid, name))
		case *ast.AliasDecl:
			name := v.Name
			tid := b.typeDeclID(file.Path, name)
			if tid == 0 {
				continue
			}
			base := b.aliasBaseTypeID(file.Path, v)
			if base == 0 {
				base = tid
			}
			typeMap = append(typeMap, ugcTypeMsg(1, []uint64{base}, tid, name))
		case *ast.DefineTypeDecl:
			name := v.Name.Name
			tid := b.typeDeclID(file.Path, name)
			if tid == 0 {
				continue
			}
			base := uint64(0)
			if v.Domain != nil {
				base = b.typeIDForDomain(file.Path, *v.Domain)
			}
			if base == 0 {
				base = tid
			}
			typeMap = append(typeMap, ugcTypeMsg(1, []uint64{base}, tid, name))
		}
	}
	if len(typeMap) == 0 && len(cmpProps) == 0 && len(compList) == 0 && len(enums) == 0 && len(events) == 0 {
		return nil
	}
	m := wire.NewMsg(map[int][]any{})
	if len(typeMap) > 0 || len(cmpProps) > 0 || len(compList) > 0 {
		tree := wire.NewMsg(map[int][]any{})
		if len(typeMap) > 0 {
			tree.V[wire.TypeTreeFieldTypeMap] = wire.MsgsToAny(typeMap)
		}
		if len(cmpProps) > 0 {
			tree.V[wire.TypeTreeFieldCmpProps] = wire.MsgsToAny(cmpProps)
		}
		if len(compList) > 0 {
			tree.V[wire.TypeTreeFieldComponents] = wire.MsgsToAny(compList)
		}
		m.V[wire.AssemblyFieldCustomTypeMap] = wire.Sub(tree)
	}
	if len(enums) > 0 {
		m.V[wire.AssemblyFieldCustomEnumData] = wire.MsgsToAny(enums)
	}
	if len(events) > 0 {
		m.V[wire.AssemblyFieldCustomEventData] = wire.MsgsToAny(events)
	}
	return m
}

func packedU64(ids []uint64) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	return out
}

func ugcTypeMsg(declare uint64, base []uint64, id uint64, name string) *wire.Msg {
	msg := wire.NewMsg(map[int][]any{
		wire.UgcTypeFieldDeclare: wire.V64(declare),
		wire.UgcTypeFieldID:      wire.V64(id),
		wire.UgcTypeFieldName:    wire.S1(name),
	})
	if len(base) > 0 {
		msg.V[wire.UgcTypeFieldBaseTypeIDs] = packedU64(base)
	}
	return msg
}

func (b *builder) emitTupleProps(module, owner string, fields []ast.FieldDecl) ([]*wire.Msg, []uint64) {
	props := make([]*wire.Msg, 0, len(fields))
	ids := make([]uint64, 0, len(fields))
	for _, f := range fields {
		pid := b.propDeclID(module, owner, f.Name)
		if pid == 0 {
			continue
		}
		ids = append(ids, pid)
		pm := wire.NewMsg(map[int][]any{
			wire.TypePropFieldID:   wire.V64(pid),
			wire.TypePropFieldName: wire.S1(f.Name),
		})
		tid := uint64(0)
		if f.Type != nil {
			tid = b.typeIDForDomain(module, *f.Type)
		}
		if tid != 0 {
			pm.V[wire.TypePropFieldType] = wire.V64(tid)
		}
		props = append(props, pm)
	}
	sort.Slice(props, func(i, j int) bool {
		return firstU64(props[i], wire.TypePropFieldID) < firstU64(props[j], wire.TypePropFieldID)
	})
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return props, ids
}

func firstU64(m *wire.Msg, field int) uint64 {
	if m == nil {
		return 0
	}
	if len(m.V[field]) == 0 {
		return 0
	}
	v, _ := m.V[field][0].(uint64)
	return v
}

func (b *builder) typeDeclID(module, name string) uint64 {
	if b.alloc != nil {
		if id, ok := b.alloc.TypeIDFor(module + "\x00" + name); ok {
			return id
		}
		if id, ok := b.alloc.TypeID(name); ok {
			return id
		}
	}
	if b.ix != nil {
		for _, s := range b.ix.Symbols() {
			if s.ID.Module == module && s.ID.Name == name && s.HasWireID && s.WireID > 0 {
				return uint64(s.WireID)
			}
		}
	}
	return 0
}

func (b *builder) eventDeclID(module, name string) uint64 {
	if b.alloc != nil {
		if id, ok := b.alloc.EventIDFor(module, name); ok {
			return id
		}
	}
	if b.ix != nil {
		for _, s := range b.ix.Symbols() {
			if s.ID.Kind == sema.KindEvent && s.ID.Module == module && s.ID.Name == name && s.HasWireID && s.WireID > 0 {
				return uint64(s.WireID)
			}
		}
	}
	return 0
}

func (b *builder) propDeclID(module, owner, member string) uint64 {
	if b.alloc != nil {
		if id, ok := b.alloc.PropIDFor(module, owner, member); ok {
			return id
		}
	}
	if b.ix != nil {
		for _, s := range b.ix.Symbols() {
			if s.ID.Kind == sema.KindField && s.ID.Module == module && s.ID.Owner == owner && s.ID.Name == member && s.HasWireID && s.WireID > 0 {
				return uint64(s.WireID)
			}
		}
	}
	return 0
}

func (b *builder) typeIDForDomain(_ string, dt ast.DomainType) uint64 {
	if b.ix == nil {
		return b.scalarTypeID(dt.Type.Name)
	}
	ti := b.ix.Classify(0, dt)
	if ti.Symbol != nil && ti.Symbol.HasWireID && ti.Symbol.WireID > 0 {
		return uint64(ti.Symbol.WireID)
	}
	if ti.Builtin != dialect.BuiltinUnknown {
		if id := b.scalarTypeID(dt.Type.Name); id != 0 {
			return id
		}
		if id := b.scalarTypeID(string(ti.Builtin)); id != 0 {
			return id
		}
	}
	if id := b.scalarTypeID(dt.Type.Name); id != 0 {
		return id
	}
	return 0
}

func (b *builder) scalarTypeID(name string) uint64 {
	if b.gen != nil && b.gen.Mirror != nil {
		if id := b.gen.Mirror.TypesByName[name]; id > 0 {
			return uint64(id)
		}
	}
	if b.alloc != nil {
		if id, ok := b.alloc.TypeID(name); ok {
			return id
		}
	}
	return 0
}

func (b *builder) aliasBaseTypeID(module string, a *ast.AliasDecl) uint64 {
	if a == nil {
		return 0
	}
	// AliasExpr is an interface in V3 AST; support domain aliases when present.
	type domainAlias interface{ Domain() ast.DomainType }
	if da, ok := a.Type.(domainAlias); ok {
		return b.typeIDForDomain(module, da.Domain())
	}
	return 0
}

func (b *builder) enumElementTypeID(module string, e *ast.EnumDecl) uint64 {
	if e == nil {
		return 0
	}
	for _, d := range e.Decorators {
		if d.Kind == ast.DecoratorElement && d.Type != nil {
			if id := b.typeIDForDomain(module, *d.Type); id != 0 {
				return id
			}
		}
	}
	return 0
}

func EmitAssemblies(ix *sema.Index, gen *toolchain.Generation, a *alloc.Allocator) []EmittedAssembly {
	b := &builder{
		gen:         gen,
		ix:          ix,
		alloc:       a,
		graphFields: map[string]map[string]fieldInfo{},
		graphFuncs:  map[string]map[string]graphFuncInfo{},
		graphIDs:    map[string]string{},
	}
	desc := dialect.OB56Descriptor()
	if gen != nil && gen.Descriptor != nil {
		desc = gen.Descriptor
	}
	b.ops = dialect.NewLookup(desc)

	var out []EmittedAssembly
	if ix == nil {
		return nil
	}
	for _, info := range ix.Files() {
		if info == nil || info.Tier != sema.TierProject || info.Parsed == nil {
			continue
		}
		if info.Parsed.Kind != ast.HeaderFileKind {
			continue
		}
		irf := &ir.File{Path: info.Path, FileID: info.ID}
		msg := b.emitAssembly(irf, info.Parsed)
		if msg == nil {
			continue
		}
		out = append(out, EmittedAssembly{Path: info.Path, Msg: msg})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
