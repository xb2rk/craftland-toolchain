package assembly

import (
	"strconv"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/sema"
)

const (
	declareEnum      = 1
	DeclareComponent = 2
	DeclareAlias     = 4
	DeclareTuple     = 64
	AssemblyAttr     = 4
	attrReadOnly     = 32
	// componentBase is the pinned mirror Component carrier ID (V1 emit/validate.go).
	componentBase = 164
)

// typeIDOf resolves a type name through the bound file's type table.
func typeIDOf(bf *sema.BoundFile, name string) uint64 {
	if ti, ok := bf.Types[name]; ok {
		return ti.ID
	}
	if id, ok := bf.Symbols["type\x00"+name]; ok {
		return id
	}
	return 0
}

func ugcTypeMsg(l *dialect.Lookup, declare uint64, bases []uint64, id uint64, name string) contract.WireMessage {
	m := schemaOf(l, "UgcType")
	setField(&m, l, "UgcType", "Declare", contract.IntVal(int64(declare)))
	setPackedInts(&m, l, "UgcType", "BaseTypeIDs", bases)
	setField(&m, l, "UgcType", "ID", contract.IntVal(int64(id)))
	setField(&m, l, "UgcType", "Name", contract.StrVal(name))
	return m
}

type asmOut struct {
	typeMap []contract.WireMessage
	props   []contract.WireMessage
	comps   []contract.WireMessage
	enums   []contract.WireMessage
	events  []contract.WireMessage
}

// enumCarrierKind infers the common literal carrier of an enum declaration
// (V1 carrier.EnumCarrierKind): explicit members must agree; implicit
// members follow the auto-increment int path.
func enumCarrierKind(v *ast.EnumDecl) (string, bool) {
	kind := ""
	for _, m := range v.Members {
		if m.Value == nil {
			continue
		}
		var next string
		switch m.Value.Kind {
		case ast.LitString:
			next = "string"
		case ast.LitFloat:
			next = "float"
		case ast.LitBool:
			next = "bool"
		case ast.LitColor:
			next = "Color"
		case ast.LitInt:
			next = "int"
		default:
			return "", false
		}
		if kind == "" {
			kind = next
		} else if kind != next {
			return "", false
		}
	}
	if kind == "" {
		kind = "int"
	}
	return kind, true
}

func parseColorLiteral(text string) (int64, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(text), "#")
	s = strings.ReplaceAll(s, "_", "")
	n, err := strconv.ParseInt(s, 16, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// emitEnum encodes one enum declaration (V1 emit/assembly.go enum case):
// EnumType items auto-increment from the previous explicit integer value;
// literal-carried carriers (string/float/bool/Color) require explicit
// values of that carrier on every member.
func emitEnum(l *dialect.Lookup, bf *sema.BoundFile, v *ast.EnumDecl, c *diag.Collector, out *asmOut) {
	tid := typeIDOf(bf, v.Name)
	carrierName, valid := enumCarrierKind(v)
	var itemTypeID uint64
	if ti, ok := bf.Types[carrierName]; ok && ti.ID != 0 {
		itemTypeID = ti.ID
	} else if cs, ok := l.CarrierByName(carrierName); ok {
		itemTypeID = uint64(cs.ID)
	}
	em := schemaOf(l, "EnumType")
	setField(&em, l, "EnumType", "TypeID", contract.IntVal(int64(tid)))
	setField(&em, l, "EnumType", "ItemTypeID", contract.IntVal(int64(itemTypeID)))
	setField(&em, l, "EnumType", "Name", contract.StrVal(v.Name))
	cur := int64(0)
	for _, m := range v.Members {
		item := schemaOf(l, "EnumItem")
		val := schemaOf(l, "VarValue")
		if m.Value == nil {
			if carrierName != "int" {
				valid = false
				continue
			}
			setField(&val, l, "VarValue", "IntValue", contract.IntVal(cur))
		} else {
			switch carrierName {
			case "string":
				setField(&val, l, "VarValue", "StringValue", contract.StrVal(sema.UnquoteFCString(m.Value.Text)))
			case "float":
				f, ok := sema.ParseFloatLiteral(m.Value.Text)
				if !ok {
					valid = false
					continue
				}
				setField(&val, l, "VarValue", "FloatValue", contract.FloatVal(f))
			case "bool":
				setField(&val, l, "VarValue", "BoolValue", contract.IntVal(boolInt(m.Value.Text == "true")))
			case "Color":
				n, ok := parseColorLiteral(m.Value.Text)
				if !ok {
					valid = false
					continue
				}
				setField(&val, l, "VarValue", "IntValue", contract.IntVal(n))
			default:
				n, ok := sema.ParseIntLiteral(m.Value.Text)
				if !ok {
					valid = false
					continue
				}
				cur = n
				setField(&val, l, "VarValue", "IntValue", contract.IntVal(cur))
			}
		}
		cur++
		setField(&item, l, "EnumItem", "Name", contract.StrVal(m.Name))
		setField(&item, l, "EnumItem", "Value", contract.MsgVal(val))
		em.Fields = append(em.Fields, contract.Field{No: fieldNoOf(l, "EnumType", "ItemData"), Value: contract.MsgVal(item)})
	}
	if !valid {
		_ = c.AddRule(contract.RuleEnumElementTypeMismatch, contract.Span{}, v.Name, carrierName, "mixed")
		return
	}
	out.enums = append(out.enums, em)
	out.typeMap = append(out.typeMap, ugcTypeMsg(l, declareEnum, []uint64{itemTypeID}, tid, v.Name))
}

// emitAliasRec encodes one alias node recursively (V1 emit/aliases.go):
// leaf -> AcceptTypeIDs, union -> AcceptTypeIDs, intersection -> BaseTypeIDs.
func emitAlias(l *dialect.Lookup, bf *sema.BoundFile, v *ast.AliasDecl, out *asmOut) {
	var rec func(t ast.TypeRef, id uint64, name string)
	rec = func(t ast.TypeRef, id uint64, name string) {
		m := schemaOf(l, "UgcType")
		setField(&m, l, "UgcType", "Declare", contract.IntVal(DeclareAlias))
		setField(&m, l, "UgcType", "ID", contract.IntVal(int64(id)))
		if name != "" {
			setField(&m, l, "UgcType", "Name", contract.StrVal(name))
		}
		if len(t.Alternatives) == 0 {
			setPackedInts(&m, l, "UgcType", "AcceptTypeIDs", []uint64{typeIDOf(bf, t.Name)})
		} else {
			field := "AcceptTypeIDs"
			if t.AliasOp == ast.AliasIntersection {
				field = "BaseTypeIDs"
			}
			var refs []uint64
			for _, alt := range t.Alternatives {
				if len(alt.Alternatives) == 0 {
					refs = append(refs, typeIDOf(bf, alt.Name))
				} else {
					childID := typeIDOf(bf, alt.Name)
					rec(alt, childID, "")
					refs = append(refs, childID)
				}
			}
			setPackedInts(&m, l, "UgcType", field, refs)
		}
		out.typeMap = append(out.typeMap, m)
	}
	rec(v.Target, typeIDOf(bf, v.Name), v.Name)
}

func propMsg(l *dialect.Lookup, bf *sema.BoundFile, owner string, fld ast.FieldDecl, attrs uint64, c *diag.Collector) contract.WireMessage {
	pid := bf.Symbols["prop\x00"+owner+"."+fld.Name]
	tp := schemaOf(l, "TypeProp")
	setField(&tp, l, "TypeProp", "ID", contract.IntVal(int64(pid)))
	typeName := typeNameOfField(fld.Type)
	if tid := typeIDOf(bf, typeName); tid != 0 {
		setField(&tp, l, "TypeProp", "Type", contract.IntVal(int64(tid)))
	}
	if fld.Init != nil && !isNilLiteral(fld.Init) {
		if dv, ok := defaultValueMsg(l, fld.Init, typeName); ok {
			setField(&tp, l, "TypeProp", "DefaultValue", contract.MsgVal(dv))
		} else if !isOmittedDefault(typeName) {
			_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseEmit, Message: "assembly: unencodable default for " + owner + "." + fld.Name})
		}
	}
	setField(&tp, l, "TypeProp", "Attributes", contract.IntVal(int64(attrs)))
	setField(&tp, l, "TypeProp", "Name", contract.StrVal(fld.Name))
	return tp
}

func isOmittedDefault(typeName string) bool {
	return typeName == "Type" || len(typeName) >= 7 && typeName[:7] == "entity<"
}

func typeNameOfField(t ast.TypeRef) string {
	if t.Func != nil {
		return "func"
	}
	if len(t.Args) > 0 {
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = typeNameOfField(a)
		}
		name := t.Name
		for _, p := range parts {
			name += "<" + p + ">"
			break
		}
		// Full spelling for generic families (List<T>/Map<K,V>/entity<T>).
		s := t.Name + "<"
		for i, p := range parts {
			if i > 0 {
				s += ","
			}
			s += p
		}
		return s + ">"
	}
	return t.Name
}

func hasDecorator(decs []ast.Decorator, name string) bool {
	for _, d := range decs {
		if d.Name == name {
			return true
		}
	}
	return false
}

func emitTuple(l *dialect.Lookup, bf *sema.BoundFile, v *ast.TupleDecl, c *diag.Collector, out *asmOut) {
	id := typeIDOf(bf, v.Name)
	typ := schemaOf(l, "UgcType")
	setField(&typ, l, "UgcType", "Declare", contract.IntVal(DeclareTuple))
	setField(&typ, l, "UgcType", "ID", contract.IntVal(int64(id)))
	setField(&typ, l, "UgcType", "Name", contract.StrVal(v.Name))
	out.typeMap = append(out.typeMap, typ)
	var positions []uint64
	for _, fld := range v.Fields {
		positions = append(positions, bf.Symbols["prop\x00"+v.Name+"."+fld.Name])
		out.props = append(out.props, propMsg(l, bf, v.Name, fld, AssemblyAttr, c))
	}
	comp := schemaOf(l, "TypeComp")
	setField(&comp, l, "TypeComp", "ID", contract.IntVal(int64(id)))
	setPackedInts(&comp, l, "TypeComp", "Props", positions)
	out.comps = append(out.comps, comp)
}

func emitComponent(l *dialect.Lookup, bf *sema.BoundFile, v *ast.ComponentDecl, c *diag.Collector, out *asmOut) {
	cid := typeIDOf(bf, v.Name)
	bases := []uint64{componentBase}
	for _, dec := range v.Decorators {
		if dec.Name == "combine" {
			for _, arg := range dec.Args {
				if bid := typeIDOf(bf, arg.Name); bid != 0 && bid != cid {
					bases = append(bases, bid)
				}
			}
		}
	}
	out.typeMap = append(out.typeMap, ugcTypeMsg(l, DeclareComponent, bases, cid, v.Name))
	var propIDs []uint64
	for _, fld := range v.Fields {
		propIDs = append(propIDs, bf.Symbols["prop\x00"+v.Name+"."+fld.Name])
		attrs := uint64(AssemblyAttr)
		if hasDecorator(fld.Decorators, "readonly") {
			attrs |= attrReadOnly
		}
		out.props = append(out.props, propMsg(l, bf, v.Name, fld, attrs, c))
	}
	comp := schemaOf(l, "TypeComp")
	setField(&comp, l, "TypeComp", "ID", contract.IntVal(int64(cid)))
	setPackedInts(&comp, l, "TypeComp", "Props", propIDs)
	out.comps = append(out.comps, comp)
}

func emitEvent(l *dialect.Lookup, bf *sema.BoundFile, v *ast.EventDecl, out *asmOut) {
	ev := schemaOf(l, "CustomEvent")
	eid := bf.Symbols["event\x00"+v.Name]
	if eid == 0 {
		eid = bf.Symbols["event\x00"+v.QualifiedOwner+"\x00"+v.Name]
	}
	setField(&ev, l, "CustomEvent", "ID", contract.IntVal(int64(eid)))
	setField(&ev, l, "CustomEvent", "Name", contract.StrVal(v.Name))
	if len(v.Params) > 0 {
		var types []uint64
		var names []contract.FieldValue
		for _, p := range v.Params {
			types = append(types, typeIDOf(bf, p.Type.Name))
			names = append(names, contract.StrVal(p.Name))
		}
		setPackedInts(&ev, l, "CustomEvent", "ArgsType", types)
		setField(&ev, l, "CustomEvent", "ArgsName", contract.ListVal(names))
	}
	out.events = append(out.events, ev)
}
