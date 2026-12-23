package parity

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler2/internal/compwire"
)

// Assembly and graph comparison at name level.
//
// ID resolution is per-side: each side's assemblies define their
// own id -> name tables (UgcType/EnumType/CustomEvent/CustomAPI/
// TypeProp). Numeric IDs that appear in neither table (mirror-pinned
// spaces shared by both emitters) compare as "#<id>" on both sides.
// Deep operand comparison (FuncCaller params) arrives with the
// emit increments; V4.0 compares graph/assembly structure by name.

type idNames map[uint64]string

func compareAssemblies(rep *Report, common []string, stock, cand map[string][]byte, codec *compwire.Codec) {
	var stockFiles []string
	for _, name := range common {
		if strings.HasSuffix(name, ".fccb") {
			stockFiles = append(stockFiles, name)
		}
	}
	if len(stockFiles) == 0 {
		return
	}
	stockMsgs := map[string]*compwire.Message{}
	candMsgs := map[string]*compwire.Message{}
	for _, name := range stockFiles {
		stockMsgs[name] = codec.Decode(codec.UnwrapBlob(stock[name]), "Assembly")
		candMsgs[name] = codec.Decode(codec.UnwrapBlob(cand[name]), "Assembly")
	}
	stockNames := collectIDNames(stockMsgs)
	candNames := collectIDNames(candMsgs)
	for _, name := range stockFiles {
		sLines := assemblyModel(stockMsgs[name], stockNames)
		cLines := assemblyModel(candMsgs[name], candNames)
		if d := setDiff(sLines, cLines); len(d) > 0 {
			rep.addDiff("assembly %s differs: %v", name, truncateList(d, 6))
		}
	}
}

func truncateList(ss []string, n int) []string {
	if len(ss) > n {
		return append(append([]string(nil), ss[:n]...), "...")
	}
	return ss
}

func collectIDNames(msgs map[string]*compwire.Message) idNames {
	out := idNames{}
	for _, m := range msgs {
		if tree := m.Msg(compwire.AssemblyFieldCustomTypeMap); tree != nil {
			for _, ut := range tree.Msgs(compwire.TypeTreeFieldTypeMap) {
				if id, ok := ut.Var(compwire.UgcTypeFieldID); ok {
					out[id] = ut.Str(compwire.UgcTypeFieldName)
				}
				for _, tp := range tree.Msgs(compwire.TypeTreeFieldCmpProps) {
					if id, ok := tp.Var(compwire.TypePropFieldID); ok {
						out[id] = "prop:" + tp.Str(compwire.TypePropFieldName)
					}
				}
			}
		}
		for _, en := range m.Msgs(compwire.AssemblyFieldCustomEnumData) {
			if id, ok := en.Var(compwire.EnumTypeFieldTypeID); ok {
				out[id] = en.Str(compwire.EnumTypeFieldName)
			}
		}
		for _, ev := range m.Msgs(compwire.AssemblyFieldCustomEvent) {
			if id, ok := ev.Var(compwire.CustomEventFieldID); ok {
				out[id] = "event:" + ev.Str(compwire.CustomEventFieldName)
			}
		}
		for _, api := range m.Msgs(compwire.AssemblyFieldCustomAPI) {
			if id, ok := api.Var(compwire.CustomAPIFieldID); ok {
				out[id] = "api:" + api.Str(compwire.CustomAPIFieldName)
			}
		}
	}
	return out
}

func (n idNames) resolve(id uint64) string {
	if name, ok := n[id]; ok {
		return name
	}
	return "#" + strconv.FormatUint(id, 10)
}

func (n idNames) resolveList(ids []uint64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = n.resolve(id)
	}
	sort.Strings(parts)
	return "[" + strings.Join(parts, ",") + "]"
}

func assemblyModel(m *compwire.Message, names idNames) []string {
	var lines []string
	if m == nil {
		return lines
	}
	if tree := m.Msg(compwire.AssemblyFieldCustomTypeMap); tree != nil {
		for _, ut := range tree.Msgs(compwire.TypeTreeFieldTypeMap) {
			declare, _ := ut.Var(compwire.UgcTypeFieldDeclare)
			genID, _ := ut.Var(compwire.UgcTypeFieldGenericsID)
			t0, _ := ut.Var(compwire.UgcTypeFieldT0ID)
			t1, _ := ut.Var(compwire.UgcTypeFieldT1ID)
			lines = append(lines, fmt.Sprintf("type %s declare=%d gen=%d(%s,%s) bases=%s accept=%s",
				ut.Str(compwire.UgcTypeFieldName), declare, genID,
				names.resolve(t0), names.resolve(t1),
				names.resolveList(ut.Packed(compwire.UgcTypeFieldBaseTypeIDs)),
				names.resolveList(ut.Packed(compwire.UgcTypeFieldAcceptIDs))))
		}
		for _, tp := range tree.Msgs(compwire.TypeTreeFieldCmpProps) {
			typeID, _ := tp.Var(compwire.TypePropFieldType)
			attrs, _ := tp.Var(compwire.TypePropFieldAttributes)
			line := fmt.Sprintf("prop %s type=%s attrs=%d",
				tp.Str(compwire.TypePropFieldName), names.resolve(typeID), attrs)
			if dv := tp.Msg(compwire.TypePropFieldDefaultValue); dv != nil {
				line += " def=" + renderVarValue(dv, names)
			}
			lines = append(lines, line)
		}
		for _, tc := range tree.Msgs(compwire.TypeTreeFieldComponents) {
			id, _ := tc.Var(compwire.TypeCompFieldID)
			lines = append(lines, fmt.Sprintf("comp %s props=%s add=%s excl=%s",
				names.resolve(id),
				names.resolveList(tc.Packed(compwire.TypeCompFieldProps)),
				names.resolveList(tc.Packed(compwire.TypeCompFieldAddables)),
				names.resolveList(tc.Packed(compwire.TypeCompFieldMutuallyExclusive))))
		}
	}
	for _, en := range m.Msgs(compwire.AssemblyFieldCustomEnumData) {
		var itemNames []string
		for _, it := range en.Msgs(compwire.EnumTypeFieldItemData) {
			line := it.Str(compwire.EnumItemFieldName)
			if v := it.Msg(compwire.EnumItemFieldValue); v != nil {
				line += "=" + renderVarValue(v, names)
			}
			itemNames = append(itemNames, line)
		}
		sort.Strings(itemNames)
		itemTypeID, _ := en.Var(compwire.EnumTypeFieldItemTypeID)
		lines = append(lines, fmt.Sprintf("enum %s itemtype=%s items=[%s]",
			en.Str(compwire.EnumTypeFieldName), names.resolve(itemTypeID), strings.Join(itemNames, ",")))
	}
	for _, ev := range m.Msgs(compwire.AssemblyFieldCustomEvent) {
		lines = append(lines, fmt.Sprintf("event %s args=%s",
			ev.Str(compwire.CustomEventFieldName),
			names.resolveList(ev.Packed(compwire.CustomEventFieldArgsType))))
	}
	for _, api := range m.Msgs(compwire.AssemblyFieldCustomAPI) {
		retID, _ := api.Var(compwire.CustomAPIFieldReturnType)
		var argParts []string
		for _, prm := range api.Msgs(compwire.CustomAPIFieldArgs) {
			tid, _ := prm.Var(compwire.CustomParamFieldType)
			argParts = append(argParts, fmt.Sprintf("%s:%s", prm.Str(compwire.CustomParamFieldName), names.resolve(tid)))
		}
		lines = append(lines, fmt.Sprintf("api %s ret=%s args=[%s]",
			api.Str(compwire.CustomAPIFieldName), names.resolve(retID), strings.Join(argParts, ",")))
	}
	sort.Strings(lines)
	return lines
}

func compareGraphs(rep *Report, common []string, stock, cand map[string][]byte, codec *compwire.Codec) {
	for _, name := range common {
		if name == "ScriptManifest.json" || strings.HasSuffix(name, ".fccb") {
			continue
		}
		sm := codec.Decode(codec.UnwrapBlob(stock[name]), "Graph")
		cm := codec.Decode(codec.UnwrapBlob(cand[name]), "Graph")
		sl := graphModel(sm)
		cl := graphModel(cm)
		if d := setDiff(sl, cl); len(d) > 0 {
			rep.addDiff("graph %s (%s) differs: %v", name, sm.Str(compwire.GraphFieldName), truncateList(d, 6))
		}
	}
}

func graphModel(g *compwire.Message) []string {
	if g == nil {
		return nil
	}
	lines := []string{
		"graph " + g.Str(compwire.GraphFieldName),
		fmt.Sprintf("rules=%d", len(g.Msgs(compwire.GraphFieldRules))),
	}
	for _, v := range g.Msgs(compwire.GraphFieldVariables) {
		lines = append(lines, "var "+v.Str(compwire.VarDefFieldName))
	}
	for _, fn := range g.Msgs(compwire.GraphFieldFunctions) {
		lines = append(lines, "func "+fn.Str(compwire.FuncCallerFieldName))
	}
	sort.Strings(lines)
	return lines
}

// renderVarValue renders a constant VarValue canonically for
// comparison: scalar carriers by value, lists/maps structurally,
// numeric IDs through the side's own name table. Two emitters agree
// on a default exactly when these renderings agree.
func renderVarValue(v *compwire.Message, names idNames) string {
	if v == nil {
		return "absent"
	}
	if isList, _ := v.Var(compwire.VarValueFieldIsList); isList != 0 {
		parts := make([]string, 0)
		for _, el := range v.Msgs(compwire.VarValueFieldListValue) {
			parts = append(parts, renderVarValue(el, names))
		}
		return "list[" + strings.Join(parts, ",") + "]"
	}
	if isMap, _ := v.Var(compwire.VarValueFieldIsMap); isMap != 0 {
		mv := v.Msg(compwire.VarValueFieldMapValue)
		if mv == nil {
			return "map[?]"
		}
		keys := mv.Msgs(compwire.MapValueFieldKeys)
		vals := mv.Msgs(compwire.MapValueFieldValues)
		parts := make([]string, 0, len(keys))
		for i, k := range keys {
			val := "?"
			if i < len(vals) {
				val = renderVarValue(vals[i], names)
			}
			parts = append(parts, renderVarValue(k, names)+"="+val)
		}
		return "map[" + strings.Join(parts, ",") + "]"
	}
	if bf := v.Msg(compwire.VarValueFieldBigFloatValue); bf != nil {
		mant, _ := bf.Var(compwire.BigFloatFieldMantissa)
		exp, _ := bf.Var(compwire.BigFloatFieldExponent)
		return fmt.Sprintf("bf(%d,%d)", mant, exp)
	}
	if fv, ok := v.Var(compwire.VarValueFieldIntValue); ok {
		return "i" + strconv.FormatInt(int64(fv), 10)
	}
	if _, is64 := v.Var(compwire.VarValueFieldIsInt64); is64 {
		id, _ := v.Var(compwire.VarValueFieldInt64Value)
		return "i64(" + names.resolve(id) + ")"
	}
	if b, ok := v.Var(compwire.VarValueFieldBoolValue); ok {
		return "b" + strconv.FormatUint(b, 10)
	}
	if fb := v.Bytes(compwire.VarValueFieldFloatValue); fb != nil {
		return fmt.Sprintf("f%x", fb)
	}
	if s := v.Str(compwire.VarValueFieldStringValue); s != "" {
		return "s" + strconv.Quote(s)
	}
	if b := v.Bytes(compwire.VarValueFieldVector3Value); b != nil {
		return fmt.Sprintf("v3(%x)", b)
	}
	if b := v.Bytes(compwire.VarValueFieldQuaternion); b != nil {
		return fmt.Sprintf("q(%x)", b)
	}
	if b := v.Bytes(compwire.VarValueFieldVector2Value); b != nil {
		return fmt.Sprintf("v2(%x)", b)
	}
	if s := v.Str(compwire.VarValueFieldEntityRefValue); s != "" {
		return "e" + s
	}
	if s := v.Str(compwire.VarValueFieldLocString); s != "" {
		return "l" + s
	}
	if fv := v.Msg(compwire.VarValueFieldFuncValue); fv != nil {
		return "func(" + fv.Str(compwire.FuncCallerFieldName) + ")"
	}
	return "empty"
}
