package assembly

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/sema"
)

// genericArgs splits "List<T>"/"Map<K,V>" spellings for default encoding.
func genericArgs(tt string) (string, []string) {
	i := strings.Index(tt, "<")
	if i < 0 || !strings.HasSuffix(tt, ">") {
		return tt, nil
	}
	inner := tt[i+1 : len(tt)-1]
	var parts []string
	depth, start := 0, 0
	for j := 0; j <= len(inner); j++ {
		if j < len(inner) {
			switch inner[j] {
			case '<':
				depth++
			case '>':
				depth--
			case ',':
				if depth == 0 {
					parts = append(parts, strings.TrimSpace(inner[start:j]))
					start = j + 1
				}
			}
		}
		if j == len(inner) && start < len(inner) {
			parts = append(parts, strings.TrimSpace(inner[start:]))
		}
	}
	return tt[:i], parts
}

func isNilLiteral(e ast.Expr) bool {
	lit, ok := e.(*ast.LitExpr)
	return ok && lit.Text == "nil"
}

// defaultValueMsg encodes a field default initializer (V1 emit/assembly.go
// defaultValueMsg): entity-typed fields carry no default, Type defaults are
// bound by sema and omitted here, scalar literals encode by carrier,
// composite literals encode as list/map/tuple values, and anything else
// reports ok=false so the caller can fail closed.
func defaultValueMsg(l *dialect.Lookup, init ast.Expr, typeName string) (contract.WireMessage, bool) {
	if init == nil {
		return contract.WireMessage{}, false
	}
	tt := strings.TrimSpace(typeName)
	if strings.HasPrefix(tt, "entity<") || tt == "Type" {
		return contract.WireMessage{}, false
	}
	if comp, ok := init.(*ast.CompositeExpr); ok {
		return compositeDefault(l, comp, tt)
	}
	if vec, ok := init.(*ast.VectorLitExpr); ok {
		m := schemaOf(l, "VarValue")
		for _, it := range vec.Items {
			iv, ok := defaultValueMsg(l, it, "float")
			if !ok {
				return contract.WireMessage{}, false
			}
			m.Fields = append(m.Fields, contract.Field{No: fieldNoOf(l, "VarValue", "ListValue"), Value: contract.MsgVal(iv)})
		}
		return m, true
	}
	lit, ok := init.(*ast.LitExpr)
	if !ok {
		return contract.WireMessage{}, false
	}
	if lit.Text == "nil" {
		return contract.WireMessage{}, false
	}
	m := schemaOf(l, "VarValue")
	switch tt {
	case "bool":
		setField(&m, l, "VarValue", "BoolValue", contract.IntVal(boolInt(lit.Text == "true")))
	case "string":
		setField(&m, l, "VarValue", "StringValue", contract.StrVal(sema.UnquoteFCString(lit.Text)))
	case "float", "Number":
		f, ok := sema.ParseFloatLiteral(lit.Text)
		if !ok {
			return contract.WireMessage{}, false
		}
		setField(&m, l, "VarValue", "FloatValue", contract.FloatVal(f))
	default:
		n, ok := sema.ParseIntLiteral(lit.Text)
		if !ok {
			return contract.WireMessage{}, false
		}
		setField(&m, l, "VarValue", "IntValue", contract.IntVal(n))
	}
	return m, true
}

// compositeDefault encodes list/map/tuple composite defaults (V1
// BindTupleDefault + LowerOperand shapes): lists are ListValue items with
// IsList, maps are IsMap + MapValue{keys, values}, named tuples are
// positional ListValue entries.
func compositeDefault(l *dialect.Lookup, comp *ast.CompositeExpr, typeName string) (contract.WireMessage, bool) {
	family, args := genericArgs(typeName)
	if len(comp.MapEntries) > 0 || family == "Map" {
		keyType, valType := "object", "object"
		if len(args) == 2 {
			keyType, valType = args[0], args[1]
		}
		mv := contract.WireMessage{Schema: schemaIDOf(l, "MapValue")}
		var keys, vals []contract.FieldValue
		for _, me := range comp.MapEntries {
			kv, ok1 := defaultValueMsg(l, me.Key, keyType)
			vv, ok2 := defaultValueMsg(l, me.Value, valType)
			if !ok1 || !ok2 {
				return contract.WireMessage{}, false
			}
			keys = append(keys, contract.MsgVal(kv))
			vals = append(vals, contract.MsgVal(vv))
		}
		if no := fieldNoOf(l, "MapValue", "Keys"); no != 0 {
			for _, k := range keys {
				mv.Fields = append(mv.Fields, contract.Field{No: no, Value: k})
			}
		}
		if no := fieldNoOf(l, "MapValue", "Values"); no != 0 {
			for _, v := range vals {
				mv.Fields = append(mv.Fields, contract.Field{No: no, Value: v})
			}
		}
		m := schemaOf(l, "VarValue")
		setField(&m, l, "VarValue", "IsMap", contract.IntVal(1))
		setField(&m, l, "VarValue", "MapValue", contract.MsgVal(mv))
		return m, true
	}
	elemType := "object"
	if family == "List" && len(args) == 1 {
		elemType = args[0]
	}
	m := schemaOf(l, "VarValue")
	for _, it := range comp.Items {
		iv, ok := defaultValueMsg(l, it, elemType)
		if !ok {
			return contract.WireMessage{}, false
		}
		m.Fields = append(m.Fields, contract.Field{No: fieldNoOf(l, "VarValue", "ListValue"), Value: contract.MsgVal(iv)})
	}
	for _, en := range comp.Entries {
		iv, ok := defaultValueMsg(l, en.Value, elemType)
		if !ok {
			return contract.WireMessage{}, false
		}
		m.Fields = append(m.Fields, contract.Field{No: fieldNoOf(l, "VarValue", "ListValue"), Value: contract.MsgVal(iv)})
	}
	setField(&m, l, "VarValue", "IsList", contract.IntVal(1))
	return m, true
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
