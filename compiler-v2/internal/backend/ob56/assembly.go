package ob56

import (
	"fmt"
	"hash/fnv"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// Minimal .fccb assembly emission for mini fixture (alias + component).
// Provenance: structure observed from stock mini .fccb captures and v1 emit/assembly.go.
// DEBT-M4B-010: numeric IDs are deterministic v2 IDs (not editor-runtime IDs).
// DEBT-M4B-011: only alias + simple component supported (mini subset).

const componentBaseType uint64 = 164

type AssemblyResult struct {
	Name  string
	Bytes []byte
}

// IDAlloc provides type/prop IDs.
// ModeHash (default): deterministic FNV hash (DEBT-M4B-010).
// ModeStockSeq: sequential counter (confirmed REA/Ghidra stock mechanism).
//   GenCustomUID (fcg_parser/src FCBaseCompiler.go:72, fccompile_external.exe
//   sha256 3349e38d...): DAT_00f384c8 = DAT_00f384c8 + 1; return DAT_00f384c8.
//   LoadSymbolFile clamps UIDSeed to floor then stores as counter start.
//   Observed mini (UIDSeed=100017): MyInt=100484 Widget=100531 Value=100532 Label=100533.
type IDMode uint8

const (
	IDModeHash IDMode = iota
	IDModeStockSeq
)

type IDAlloc struct {
	Mode    IDMode
	Counter uint64            // pre-allocation counter; seq returns ++Counter
	Fixed   map[string]uint64 // optional evidence-backed overrides: "kind\x00name" -> id
	cache   map[string]uint64 // kind<0>name -> id
}

func (a *IDAlloc) FixedID(kind, name string) (uint64, bool) {
	if a == nil || a.Fixed == nil { return 0, false }
	id, ok := a.Fixed[kind+"\x00"+name]
	return id, ok
}

func (a *IDAlloc) ID(kind, name string) uint64 {
	if a == nil {
		return hashID(kind, name)
	}
	if a.cache == nil {
		a.cache = map[string]uint64{}
	}
	k := kind + "\x00" + name
	if id, ok := a.cache[k]; ok {
		return id
	}
	if a.Fixed != nil {
		if id, ok := a.Fixed[k]; ok {
			a.cache[k] = id
			return id
		}
	}
	var id uint64
	if a.Mode == IDModeStockSeq {
		a.Counter++
		id = a.Counter
	} else {
		id = hashID(kind, name)
	}
	a.cache[k] = id
	return id
}

func allocID(a *IDAlloc, kind, name string) uint64 {
	if a == nil {
		return hashID(kind, name)
	}
	return a.ID(kind, name)
}

func EmitAssembly(file *ir.File, sourceName string, schema compwire.Schema) (*AssemblyResult, diag.Diagnostics) {
	return EmitAssemblyWithAlloc(file, sourceName, schema, nil)
}

func EmitAssemblyWithAlloc(file *ir.File, sourceName string, schema compwire.Schema, alloc *IDAlloc) (*AssemblyResult, diag.Diagnostics) {
	if schema == nil {
		schema = compwire.StockOB56Schema()
	}
	var typeMap []*compwire.Msg
	var cmpProps []*compwire.Msg
	var compList []*compwire.Msg
	hasDecl := false
	for _, d := range file.Decls {
		switch n := d.(type) {
		case *ir.AliasDecl:
			hasDecl = true
			tm := emitAlias(n, alloc)
			typeMap = append(typeMap, tm...)
		case *ir.ComponentDecl:
			hasDecl = true
			tm, props, comp := emitComponent(n, alloc)
			typeMap = append(typeMap, tm)
			cmpProps = append(cmpProps, props...)
			compList = append(compList, comp)
		}
	}
	if !hasDecl {
		return nil, nil
	}

	tt := compwire.NewMsg("TypeTree")
	for _, m := range typeMap {
		tt.Fields[1] = append(tt.Fields[1], compwire.M(m)) // TypeMap
	}
	for _, m := range cmpProps {
		tt.Fields[2] = append(tt.Fields[2], compwire.M(m)) // CmpProps
	}
	for _, m := range compList {
		tt.Fields[3] = append(tt.Fields[3], compwire.M(m)) // Components
	}

	asm := compwire.NewMsg("Assembly")
	asm.Fields[1] = append(asm.Fields[1], compwire.M(tt))
	// sourceName like "Alias.fcc" or "Alias"
	base := sourceName
	if filepathExt(base) == ".fcc" || filepathExt(base) == ".fcg" {
		base = trimExt(base)
	}
	path := "./Assets/" + base + ".fcc"
	asm.SetStr(5, path)

	inner, err := compwire.Encode(asm, schema)
	if err != nil {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: err.Error()}}
	}
	id := StockGraphIDFromPath(path)
	return &AssemblyResult{Name: id + ".fccb", Bytes: compwire.WrapBlob(inner)}, nil
}

func filepathExt(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[i:]
		}
	}
	return ""
}

func trimExt(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[:i]
		}
	}
	return name
}

func emitAlias(n *ir.AliasDecl, alloc *IDAlloc) []*compwire.Msg {
	// Stock shape (Alias.fcc): UgcType{Declare:4, AcceptTypeIDs:[target], ID, Name}
	target := uint64(TypeInt)
	if n.Target != nil {
		target = mapTypeName(n.Target.Name)
	}
	id := allocID(alloc, "alias", n.Name)
	m := compwire.NewMsg("UgcType")
	m.SetVar(1, 4)
	m.SetPacked(3, []uint64{target}) // AcceptTypeIDs
	m.SetVar(4, id)
	m.SetStr(5, n.Name)
	return []*compwire.Msg{m}
}

func emitComponent(n *ir.ComponentDecl, alloc *IDAlloc) (*compwire.Msg, []*compwire.Msg, *compwire.Msg) {
	cid := allocID(alloc, "component", n.Name)
	// UgcType
	ut := compwire.NewMsg("UgcType")
	ut.SetVar(1, 2)
	ut.SetPacked(2, []uint64{componentBaseType})
	ut.SetVar(4, cid)
	ut.SetStr(5, n.Name)

	var props []*compwire.Msg
	var propIDs []uint64
	for _, f := range n.Fields {
		pid := allocID(alloc, "prop", n.Name+"."+f.Name)
		propIDs = append(propIDs, pid)
		p := compwire.NewMsg("TypeProp")
		p.SetVar(1, pid)
		p.SetVar(2, mapTypeNameField(f.Type))
		// default value
		if f.Init != nil {
			p.SetMsg(3, buildVarValue(*lowerConstExpr(f.Init), mapTypeNameField(f.Type)))
		} else {
			p.SetMsg(3, defaultValue(mapTypeNameField(f.Type)))
		}
		p.SetVar(4, 4) // attributes observed
		p.SetStr(5, f.Name)
		props = append(props, p)
	}

	comp := compwire.NewMsg("TypeComp")
	comp.SetVar(1, cid)
	comp.SetPacked(2, propIDs)

	return ut, props, comp
}

func lowerConstExpr(e ir.Expr) *ir.Value {
	// minimal: only literals for component defaults
	switch n := e.(type) {
	case *ir.IntLit:
		var v int64
		fmt.Sscanf(n.Value, "%d", &v)
		vv := ir.Value{Kind: ir.ValueInt, Int: v}
		return &vv
	case *ir.StringLit:
		vv := ir.Value{Kind: ir.ValueString, String: n.Value}
		return &vv
	case *ir.BoolLit:
		vv := ir.Value{Kind: ir.ValueBool, Bool: n.Value}
		return &vv
	default:
		vv := ir.Value{}
		return &vv
	}
}

func defaultValue(typeID uint64) *compwire.Msg {
	m := compwire.NewMsg("VarValue")
	switch typeID {
	case TypeInt:
		m.SetVar(5, 0)
	case 5: // string
		m.SetStr(7, "")
	default:
		m.SetVar(5, 0)
	}
	return m
}

func mapTypeName(name string) uint64 {
	switch name {
	case "int":
		return TypeInt
	case "bool":
		return 4
	case "string":
		return 5
	default:
		// alias/component reference - deterministic ID
		return hashID("type", name)
	}
}

func mapTypeNameField(t *ir.TypeName) uint64 {
	if t == nil { return 0 }
	return mapTypeName(t.Name)
}

// StableTypeID returns deterministic hash type ID (legacy/default).
func StableTypeID(kind, name string) uint64 { return hashID(kind, name) }

func hashID(kind, name string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write([]byte(name))
	v := h.Sum64()
	if v == 0 { v = 1 }
	return v
}
