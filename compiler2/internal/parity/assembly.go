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

type ugcEntry struct {
	id      uint64
	declare uint64
	family  uint64
	t0, t1  uint64
	bases   []uint64
	accept  []uint64
	name    string
}

func collectIDNames(msgs map[string]*compwire.Message) idNames {
	out := idNames{}
	var entries []ugcEntry
	collectEntry := func(ut *compwire.Message) {
		id, _ := ut.Var(compwire.UgcTypeFieldID)
		declare, _ := ut.Var(compwire.UgcTypeFieldDeclare)
		fam, _ := ut.Var(compwire.UgcTypeFieldGenericsID)
		t0, _ := ut.Var(compwire.UgcTypeFieldT0ID)
		t1, _ := ut.Var(compwire.UgcTypeFieldT1ID)
		entries = append(entries, ugcEntry{
			id: id, declare: declare, family: fam, t0: t0, t1: t1,
			bases:  ut.Packed(compwire.UgcTypeFieldBaseTypeIDs),
			accept: ut.Packed(compwire.UgcTypeFieldAcceptIDs),
			name:   ut.Str(compwire.UgcTypeFieldName),
		})
	}
	for _, m := range msgs {
		if tree := m.Msg(compwire.AssemblyFieldCustomTypeMap); tree != nil {
			for _, ut := range tree.Msgs(compwire.TypeTreeFieldTypeMap) {
				collectEntry(ut)
				if id, ok := ut.Var(compwire.UgcTypeFieldID); ok && ut.Str(compwire.UgcTypeFieldName) != "" {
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
	// Unnamed entries (generic instantiations, alias subtrees)
	// carry no name of their own: name them structurally so
	// per-side allocator IDs compare by meaning, not by number.
	byID := map[uint64]ugcEntry{}
	for _, en := range entries {
		byID[en.id] = en
	}
	var nameOf func(id uint64, active map[uint64]bool) string
	nameOf = func(id uint64, active map[uint64]bool) string {
		if id == 0 {
			return "#0"
		}
		if n, ok := out[id]; ok {
			return n
		}
		en, known := byID[id]
		if !known || active[id] {
			return "#" + strconv.FormatUint(id, 10)
		}
		active[id] = true
		defer delete(active, id)
		ordered := func(ids []uint64) string {
			parts := make([]string, len(ids))
			for i, ref := range ids {
				parts[i] = nameOf(ref, active)
			}
			return "[" + strings.Join(parts, ",") + "]"
		}
		var name string
		switch {
		case en.declare == 16 && en.t0 == 0 && en.t1 == 0:
			name = fmt.Sprintf("family%d", en.family)
		case en.declare == 16:
			name = fmt.Sprintf("gen%d(%s,%s)", en.family, nameOf(en.t0, active), nameOf(en.t1, active))
		default:
			name = fmt.Sprintf("u%d(b=%s,a=%s)", en.declare, ordered(en.bases), ordered(en.accept))
		}
		out[id] = name
		return name
	}
	for _, en := range entries {
		nameOf(en.id, map[uint64]bool{})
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
	stockNames := collectIDNames(decodeAssemblies(stock, codec))
	candNames := collectIDNames(decodeAssemblies(cand, codec))
	for _, name := range common {
		if name == "ScriptManifest.json" || strings.HasSuffix(name, ".fccb") {
			continue
		}
		sm := codec.Decode(codec.UnwrapBlob(stock[name]), "Graph")
		cm := codec.Decode(codec.UnwrapBlob(cand[name]), "Graph")
		sl := graphModel(sm, stockNames)
		cl := graphModel(cm, candNames)
		if d := setDiff(sl, cl); len(d) > 0 {
			rep.addDiff("graph %s (%s) differs: %v", name, sm.Str(compwire.GraphFieldName), truncateList(d, 6))
		}
	}
}

func decodeAssemblies(files map[string][]byte, codec *compwire.Codec) map[string]*compwire.Message {
	out := map[string]*compwire.Message{}
	for name, data := range files {
		if strings.HasSuffix(name, ".fccb") {
			out[name] = codec.Decode(codec.UnwrapBlob(data), "Assembly")
		}
	}
	return out
}

func graphModel(g *compwire.Message, names idNames) []string {
	if g == nil {
		return nil
	}
	declare, _ := g.Var(compwire.GraphFieldDeclare)
	lines := []string{
		fmt.Sprintf("graph %s id=%s declare=%d", g.Str(compwire.GraphFieldName), g.Str(compwire.GraphFieldID), declare),
	}
	for _, v := range g.Msgs(compwire.GraphFieldVariables) {
		typeID, _ := v.Var(compwire.VarDefFieldTypeID)
		line := fmt.Sprintf("var %s type=%s", v.Str(compwire.VarDefFieldName), names.resolve(typeID))
		if dv := v.Msg(compwire.VarDefFieldValue); dv != nil {
			line += " def=" + renderVarValue(dv, names)
		}
		lines = append(lines, line)
	}
	for _, r := range g.Msgs(compwire.GraphFieldRules) {
		ev, _ := r.Var(compwire.RuleFieldEventType)
		line := fmt.Sprintf("rule event=%s", names.resolve(ev))
		if cd := r.Msg(compwire.RuleFieldCallerData); cd != nil {
			line += " " + callerModel(cd, names)
		}
		lines = append(lines, line)
	}
	for _, fn := range g.Msgs(compwire.GraphFieldFunctions) {
		lines = append(lines, "func "+callerModel(fn, names))
	}
	sort.Strings(lines)
	return lines
}

// callerModel renders a FuncCaller tree canonically: identity by
// position string and name, numeric Type verbatim (opcodes and
// mirror API IDs are pinned identically on both sides), every
// type-bearing field resolved through the side's name table.
func callerModel(fc *compwire.Message, names idNames) string {
	if fc == nil {
		return "nil"
	}
	typ, _ := fc.Var(compwire.FuncCallerFieldType)
	ret := "-"
	if v, ok := fc.Var(compwire.FuncCallerFieldReturnType); ok {
		ret = names.resolve(v)
	}
	// Runtime-entity callers carry an emitter-interned type ID from
	// no shared space (stock's allocation scheme is its own);
	// compare them by presence only.
	if fc.Str(compwire.FuncCallerFieldName) == "Invoke ThisEntity" ||
		fc.Str(compwire.FuncCallerFieldName) == "Invoke GetGlobalEntity" {
		ret = "runtime"
	}
	pt := "-"
	if hasField(fc, compwire.FuncCallerFieldParamTypes) {
		pt = names.resolveList(fc.Packed(compwire.FuncCallerFieldParamTypes))
	}
	upv := "0"
	if v, ok := fc.Var(compwire.FuncCallerFieldUseUpvalue); ok {
		upv = strconv.FormatUint(v, 10)
	}
	var params []string
	for _, p := range fc.Msgs(compwire.FuncCallerFieldParams) {
		params = append(params, renderVarValue(p, names))
	}
	var defs []string
	for _, d := range fc.Msgs(compwire.FuncCallerFieldDefParamInfos) {
		tid, _ := d.Var(compwire.FuncDefParamFieldType)
		oid, _ := d.Var(compwire.FuncDefParamFieldOutType)
		du, _ := d.Var(compwire.FuncDefParamFieldIsUpvalue)
		defs = append(defs, fmt.Sprintf("def(upv=%d,type=%s,out=%s)", du, names.resolve(tid), names.resolve(oid)))
	}
	var subs []string
	for _, s := range fc.Msgs(compwire.FuncCallerFieldSubCallerData) {
		subs = append(subs, callerModel(s, names))
	}
	return fmt.Sprintf("call(id=%s|%s|type=%d|ret=%s|pt=%s|upv=%s|params=[%s]|defs=[%s]|subs=[%s])",
		fc.Str(compwire.FuncCallerFieldID), fc.Str(compwire.FuncCallerFieldName), typ, ret, pt, upv,
		strings.Join(params, ";"), strings.Join(defs, ";"), strings.Join(subs, ";"))
}

func hasField(m *compwire.Message, num int) bool {
	for _, f := range m.Fields {
		if f.Num == num {
			return true
		}
	}
	return false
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
		return "funcv(" + callerModel(fv, names) + ")"
	}
	return "empty"
}
