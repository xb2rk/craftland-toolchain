package compiler

import (
	"encoding/json"
	"fmt"

	wire "craftland/compiler/internal/compwire"
)

const (
	assemblyTupleDeclare   = 64
	assemblyGenericDeclare = 16
)

// GenericsID is the family tag carried by UgcType, distinct from the
// erased parameter carrier used by graph callers.
var assemblyGenericFamily = map[string]uint64{"List": 1, "Map": 216}

func allObjectTypes(parts []uint64) bool {
	for _, id := range parts {
		if id != 0 {
			return false
		}
	}
	return len(parts) > 0
}

func (c *emitCtx) emitTupleDeclaration(decl Decl) (*wire.Msg, []*wire.Msg, *wire.Msg) {
	id := c.alloc.Types[decl.Name]
	typ := msg(map[int][]any{
		1:                     v64(assemblyTupleDeclare),
		wire.UgcTypeFieldID:   v64(id),
		wire.UgcTypeFieldName: s1(decl.Name),
	})
	var fields []*wire.Msg
	var positions []uint64
	binder := graphCtx{alloc: c.alloc, bs: c.bs, idx: c.idx, unresolved: c.unresolved,
		file: c.file, display: displayPath(c.file)}
	for _, member := range decl.Members {
		if member.Kind != "tuple-field" {
			continue
		}
		pid := c.alloc.Props[decl.Name+"."+member.Name]
		positions = append(positions, pid)
		p := msg(map[int][]any{
			wire.TypePropFieldID:   v64(pid),
			wire.TypePropFieldName: s1(member.Name),
			4:                      v64(4),
		})
		if fieldType := c.assemblyPropertyType(member.TypeText); fieldType != 0 {
			p.V[wire.TypePropFieldType] = v64(fieldType)
		}
		if member.initNode != nil {
			expected := typeAt(member.typeNode, decl.file)
			if value, ok := binder.bindTupleDefault(&decl, member.initNode, expected); !ok {
				c.unres("tuple default " + decl.Name + "." + member.Name)
			} else if v := binder.lowerOperand(value); v != nil && !value.isNil {
				p.V[3] = sub(v)
			}
		}
		fields = append(fields, p)
	}
	return typ, fields, msg(map[int][]any{
		wire.TypeCompFieldID:    v64(id),
		wire.TypeCompFieldProps: {positions},
	})
}

func (c *emitCtx) assemblyPropertyType(text string) uint64 {
	id := c.typeIDOf(text)
	if c.assemblyTypes == nil {
		return id
	}
	c.emitAssemblyGeneric(id)
	return id
}

func (c *emitCtx) emitAssemblyGeneric(id uint64) {
	if c.assemblyTypes[id] != nil {
		return
	}
	for _, family := range assemblyGenericFamily {
		if id == family {
			c.assemblyTypes[id] = assemblyGeneric(id, family, nil)
			return
		}
	}
	for _, typ := range c.alloc.derived {
		family := assemblyGenericFamily[typ.Kind]
		if typ.ID != id || family == 0 || len(typ.Parts) == 0 {
			continue
		}
		c.assemblyTypes[id] = assemblyGeneric(id, family, typ.Parts)
		for _, part := range typ.Parts {
			c.emitAssemblyGeneric(part)
		}
		return
	}
}

func assemblyGeneric(id, family uint64, parts []uint64) *wire.Msg {
	fields := map[int][]any{
		1:                           v64(assemblyGenericDeclare),
		wire.UgcTypeFieldID:         v64(id),
		wire.UgcTypeFieldGenericsID: v64(family),
	}
	for i, field := range []int{wire.UgcTypeFieldT0ID, wire.UgcTypeFieldT1ID} {
		if i < len(parts) && parts[i] != 0 {
			fields[field] = v64(parts[i])
		}
	}
	return msg(fields)
}

func bindAssemblyGenerics(assemblies map[string]*wire.Msg, ids bindings, bs *builtinSymbol) error {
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
	if len(generics) == 0 {
		return nil
	}
	text := map[uint64]string{}
	for _, names := range []map[string]uint64{bs.TypesByName, bs.EnumsByName} {
		for name, id := range names {
			if text[id] == "" || name < text[id] {
				text[id] = name
			}
		}
	}
	for id, name := range ids[typeSpace] {
		text[id] = name
	}
	erased := map[uint64]string{
		0: "object", assemblyGenericFamily["List"]: "List<object>", assemblyGenericFamily["Map"]: "Map<object,object>",
	}
	active := map[uint64]bool{}
	var bind func(uint64) (string, error)
	bind = func(id uint64) (string, error) {
		t := generics[id]
		if name := erased[id]; name != "" {
			if t != nil {
				tag, _ := wire.MsgVar(t, wire.UgcTypeFieldGenericsID)
				a, _ := wire.MsgVar(t, wire.UgcTypeFieldT0ID)
				b, _ := wire.MsgVar(t, wire.UgcTypeFieldT1ID)
				if tag != id || a != 0 || b != 0 {
					return "", fmt.Errorf("invalid erased generic declaration %d", id)
				}
			}
			return name, nil
		}
		if t == nil || ids[typeSpace][id] != "" {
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
		sig, _ := json.Marshal(parts)
		if err := ids.bind(typeSpace, id, "struct:"+family+string(sig)); err != nil {
			return "", err
		}
		text[id] = family + "<" + parts[0]
		if len(parts) == 2 {
			text[id] += "," + parts[1]
		}
		text[id] += ">"
		delete(active, id)
		return text[id], nil
	}
	for id := range generics {
		if _, err := bind(id); err != nil {
			return err
		}
	}
	return nil
}
