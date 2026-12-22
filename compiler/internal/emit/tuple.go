package emit

import (
	"encoding/json"
	"fmt"
	"strings"

	bindpkg "craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

const (
	assemblyTupleDeclare   = 64
	assemblyGenericDeclare = 16
)

// GenericsID is the family tag carried by UgcType, distinct from the
// erased parameter carrier used by graph callers.
var assemblyGenericFamily = map[string]uint64{"List": 1, "Map": 216}

func (c *EmitCtx) emitTupleDeclaration(decl syntax.Decl) (*wire.Msg, []*wire.Msg, *wire.Msg) {
	id := c.Alloc.Types[decl.Name]
	typ := wire.NewMsg(map[int][]any{
		1:                     wire.V64(assemblyTupleDeclare),
		wire.UgcTypeFieldID:   wire.V64(id),
		wire.UgcTypeFieldName: wire.S1(decl.Name),
	})
	var fields []*wire.Msg
	var positions []uint64
	binder := bindpkg.GraphCtx{Editor: c.Editor, Alloc: c.Alloc, BS: c.BS, Idx: c.Idx, Unresolved: c.Unresolved,
		File: c.File, Display: displayPath(c.File), TypeOperands: c.TypeOperands}
	for _, member := range decl.Members {
		if member.Kind != "tuple-field" {
			continue
		}
		pid := c.Alloc.Props[decl.Name+"."+member.Name]
		positions = append(positions, pid)
		p := wire.NewMsg(map[int][]any{
			wire.TypePropFieldID:   wire.V64(pid),
			wire.TypePropFieldName: wire.S1(member.Name),
			4:                      wire.V64(4),
		})
		if fieldType := c.assemblyPropertyTypeFor(syntax.TypeAt(member.TypeNode, decl.File)); fieldType != 0 {
			p.V[wire.TypePropFieldType] = wire.V64(fieldType)
		}
		if member.InitNode != nil {
			expected := syntax.TypeAt(member.TypeNode, decl.File)
			if value, ok := binder.BindTupleDefault(&decl, member.InitNode, expected); !ok {
				c.unres("tuple default " + decl.Name + "." + member.Name)
			} else if v := binder.LowerOperand(value); v != nil && !value.IsNil {
				p.V[3] = wire.Sub(v)
			}
		}
		fields = append(fields, p)
	}
	return typ, fields, wire.NewMsg(map[int][]any{
		wire.TypeCompFieldID:    wire.V64(id),
		wire.TypeCompFieldProps: {positions},
	})
}

func (c *EmitCtx) assemblyPropertyTypeFor(t syntax.SourceType) uint64 {
	id := c.typeIDOfSource(t)
	if c.assemblyTypes == nil {
		return id
	}
	c.emitAssemblyGeneric(id)
	return id
}

func (c *EmitCtx) emitAssemblyGeneric(id uint64) {
	if c.assemblyTypes[id] != nil {
		return
	}
	for _, family := range assemblyGenericFamily {
		if id == family {
			c.assemblyTypes[id] = AssemblyGeneric(id, family, nil)
			return
		}
	}
	for _, typ := range c.Alloc.DerivedTable() {
		family := assemblyGenericFamily[typ.Kind]
		if typ.ID != id || family == 0 || len(typ.Parts) == 0 {
			continue
		}
		c.assemblyTypes[id] = AssemblyGeneric(id, family, typ.Parts)
		for _, part := range typ.Parts {
			c.emitAssemblyGeneric(part)
		}
		return
	}
}

func AssemblyGeneric(id, family uint64, parts []uint64) *wire.Msg {
	fields := map[int][]any{
		1:                           wire.V64(assemblyGenericDeclare),
		wire.UgcTypeFieldID:         wire.V64(id),
		wire.UgcTypeFieldGenericsID: wire.V64(family),
	}
	for i, field := range []int{wire.UgcTypeFieldT0ID, wire.UgcTypeFieldT1ID} {
		if i < len(parts) && parts[i] != 0 {
			fields[field] = wire.V64(parts[i])
		}
	}
	return wire.NewMsg(fields)
}

func BindAssemblyGenerics(assemblies map[string]*wire.Msg, ids bindpkg.Bindings, bs *loader.BuiltinSymbol) error {
	generics := map[uint64]*wire.Msg{}
	for _, asm := range assemblies {
		for _, t := range wire.MsgList(wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap), wire.TypeTreeFieldTypeMap) {
			declare, _ := wire.MsgVar(t, 1)
			id, _ := wire.MsgVar(t, wire.UgcTypeFieldID)
			if declare == assemblyGenericDeclare {
				if other := generics[id]; other != nil &&
					string(wire.EncodeMsg(t, "UgcType")) != string(wire.EncodeMsg(other, "UgcType")) {
					return fmt.Errorf("conflicting assembly generic type %d", id)
				}
				generics[id] = t
			}
		}
	}
	// Erased generic carriers are the assembly-level family declarations
	// whose arguments are all "object". Their IDs are fixed by the contract
	// and graph event witnesses may refer to them directly.
	erased := map[uint64]struct {
		name  string
		parts []string
	}{
		assemblyGenericFamily["List"]: {"List", []string{"object"}},
		assemblyGenericFamily["Map"]:  {"Map", []string{"object", "object"}},
	}
	text := map[uint64]string{}
	for _, names := range []map[string]uint64{bs.TypesByName, bs.EnumsByName} {
		for name, id := range names {
			if text[id] == "" || name < text[id] {
				text[id] = name
			}
		}
	}
	for id, name := range ids[bindpkg.TypeSpace] {
		text[id] = name
	}
	active := map[uint64]bool{}
	bindName := func(id uint64, family string, parts []string) (string, error) {
		sig, _ := json.Marshal(parts)
		if err := ids.Bind(bindpkg.TypeSpace, id, "struct:"+family+string(sig)); err != nil {
			return "", err
		}
		return family + "<" + strings.Join(parts, ",") + ">", nil
	}
	var bind func(uint64) (string, error)
	bind = func(id uint64) (string, error) {
		if id == 0 {
			return "object", nil
		}
		t := generics[id]
		if erasedEntry, ok := erased[id]; ok {
			if t != nil {
				tag, _ := wire.MsgVar(t, wire.UgcTypeFieldGenericsID)
				a, _ := wire.MsgVar(t, wire.UgcTypeFieldT0ID)
				b, _ := wire.MsgVar(t, wire.UgcTypeFieldT1ID)
				if tag != id || a != 0 || b != 0 {
					return "", fmt.Errorf("invalid erased generic declaration %d", id)
				}
			}
			name, err := bindName(id, erasedEntry.name, erasedEntry.parts)
			if err != nil {
				return "", err
			}
			text[id] = name
			return name, nil
		}
		if t == nil || ids[bindpkg.TypeSpace][id] != "" {
			if name := text[id]; name != "" {
				return name, nil
			}
			return "", fmt.Errorf("undeclared generic argument %d", id)
		}
		if active[id] {
			return "", fmt.Errorf("cyclic assembly generic %d", id)
		}
		active[id] = true
		tag, _ := wire.MsgVar(t, wire.UgcTypeFieldGenericsID)
		a, _ := wire.MsgVar(t, wire.UgcTypeFieldT0ID)
		part, err := bind(a)
		if err != nil {
			return "", err
		}
		family, parts := "List", []string{part}
		switch tag {
		case assemblyGenericFamily["List"]:
			if _, exists := wire.MsgVar(t, wire.UgcTypeFieldT1ID); exists {
				return "", fmt.Errorf("unexpected second List argument %d", id)
			}
		case assemblyGenericFamily["Map"]:
			b, _ := wire.MsgVar(t, wire.UgcTypeFieldT1ID)
			value, err := bind(b)
			if err != nil {
				return "", err
			}
			family, parts = "Map", append(parts, value)
		default:
			return "", fmt.Errorf("unknown assembly generic family %d", tag)
		}
		name, err := bindName(id, family, parts)
		if err != nil {
			return "", err
		}
		text[id] = name
		delete(active, id)
		return name, nil
	}
	for id := range erased {
		if _, err := bind(id); err != nil {
			return err
		}
	}
	for id := range generics {
		if _, err := bind(id); err != nil {
			return err
		}
	}
	return nil
}
