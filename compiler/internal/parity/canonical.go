package parity

import (
	"encoding/base64"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/wire"
)

// CanonicalMsg renders a decoded message tree canonically:
// schema-order fields, ID-space values renamed through b,
// unknown fields preserved raw. Two bundles agree on a file
// iff their canonical renderings are equal.
func CanonicalMsg(m *wire.Msg, b Bindings) string {
	var sb strings.Builder
	writeMsg(&sb, m, b)
	return sb.String()
}

// varDefKey extracts the canonical sort key of one
// Graph.Variables entry: (name, folded position ID).
// Non-message values key as empty, keeping stable order.
// varDefKey extracts the canonical sort key of one
// Graph.Variables entry: (name, folded position ID).
// Non-message values key as empty, keeping stable order.
func varDefKey(v wire.Value) (string, string) {
	mv, ok := v.(wire.MessageValue)
	if !ok || mv.Msg == nil {
		return "", ""
	}
	return mv.Msg.GetString(wire.VarDef_Name), canonicalPathString(wire.VarDef_ID, mv.Msg.GetString(wire.VarDef_ID))
}
func writeMsg(sb *strings.Builder, m *wire.Msg, b Bindings) {
	if m == nil {
		sb.WriteString("<nil>")
		return
	}
	sb.WriteString(m.Kind.String())
	sb.WriteString("{")
	for _, spec := range wire.Schemas[m.Kind] {
		vals := m.Values(spec.Field)
		if len(vals) == 0 {
			continue
		}
		if spec.Field == wire.Graph_Variables && len(vals) > 1 {
			// [stock-nondet] Stock emits Graph.Variables in Go-map
			// iteration order, nondeterministic run-to-run
			// (Phase 8 C2: two stock runs on one tree gave
			// rotated orders of the same declaration
			// sequence). Variables are a name-keyed set, so
			// canonical rendering sorts by (name, folded ID)
			// and both sides compare alike. Copy first:
			// never mutate the decoded message in place.
			vals = append([]wire.Value(nil), vals...)
			sort.SliceStable(vals, func(i, j int) bool {
				ni, idi := varDefKey(vals[i])
				nj, idj := varDefKey(vals[j])
				if ni != nj {
					return ni < nj
				}
				return idi < idj
			})
		}
		space, hasSpace := wire.IDSpaceOf(spec.Field)
		sb.WriteString(spec.Field.String())
		sb.WriteString("=")
		for i, v := range vals {
			if i > 0 {
				sb.WriteString(",")
			}
			writeValue(sb, v, spec, space, hasSpace, b)
		}
		sb.WriteString(";")
	}
	if len(m.U) > 0 {
		sb.WriteString("U=")
		for _, u := range m.U {
			fmt.Fprintf(sb, "%d/%d/%d/%q;", u.Num, u.Wire, u.Var, u.Data)
		}
	}
	sb.WriteString("}")
}
func writeValue(sb *strings.Builder, v wire.Value, spec wire.FieldSpec, space wire.IDSpace, hasSpace bool, b Bindings) {
	switch t := v.(type) {
	case wire.VarintValue:
		id := uint64(t)
		if hasSpace {
			sb.WriteString(b.name(space, id))
		} else {
			fmt.Fprintf(sb, "%d", id)
		}
	case wire.StringValue:
		fmt.Fprintf(sb, "%q", canonicalPathString(spec.Field, string(t)))
	case wire.BytesValue:
		sb.WriteString(base64.StdEncoding.EncodeToString(t))
	case wire.PackedValue:
		sb.WriteString("[")
		for i, id := range t {
			if i > 0 {
				sb.WriteString(",")
			}
			if hasSpace {
				sb.WriteString(b.name(space, id))
			} else {
				fmt.Fprintf(sb, "%d", id)
			}
		}
		sb.WriteString("]")
	case wire.MessageValue:
		writeMsg(sb, t.Msg, b)
	default:
		fmt.Fprintf(sb, "<%T>", v)
	}
}

// Path-fold rules (order matters, first match wins): the
// equivalence definition for path-bearing string fields lives
// in this one ordered table. Each row names its
// wire fields and carries its reason inline; a string no rule
// folds renders unchanged (fuzz/hermetic spellings).
//
// Fold classes in this comparator (D7 audit): [A2 spelling]
// the path/position folding below; [stock-nondet]
// Graph.Variables order in writeMsg; [binding] witness
// renaming in BindingsOf — the isomorphism itself, not a
// fold. No fold compensates for unstamped IDs anymore:
// D3/D4 stamps removed that need.
type pathFoldRule struct {
	id     string
	why    string
	fields []wire.Field
	fold   func(s string) (string, bool)
}

var pathFoldRules = []pathFoldRule{
	{
		id:     "canon.path.position",
		why:    "OriginalScriptPath carries the path verbatim; FuncCaller.ID/VarDef.ID carry position strings; VarValue.StringValue carries declPos positions. Stock absolute vs candidate display spelling fold to the normalizePath key (Assets/ segment onward, line:col suffix kept).",
		fields: []wire.Field{wire.Assembly_OriginalScriptPath, wire.FuncCaller_ID, wire.VarDef_ID, wire.VarValue_StringValue},
		fold: func(s string) (string, bool) {
			if strings.Contains(s, "Assets/") || strings.Contains(s, `Assets\`) {
				return normalizePath(s), true
			}
			return "", false
		},
	},
	{
		id:     "canon.path.blob-varvalue",
		why:    "VarValue.StringValue also carries base64 blob IDs of the absolute path (stock temp workdir vs candidate display root); decode-fold like Graph.ID (8R C4).",
		fields: []wire.Field{wire.VarValue_StringValue},
		fold: func(s string) (string, bool) {
			d, ok := foldBase64Path(s)
			if !ok {
				return "", false
			}
			return normalizePath(d), true
		},
	},
	{
		id:     "canon.path.blob-graph-id",
		why:    "Graph.ID is base64(prefix||displayPath); fold into the path: namespace so graph IDs never collide with plain path keys.",
		fields: []wire.Field{wire.Graph_ID},
		fold: func(s string) (string, bool) {
			d, ok := foldBase64Path(s)
			if !ok {
				return "", false
			}
			return "path:" + normalizePath(d), true
		},
	},
	{
		id:     "canon.path.registration-id",
		why:    "EDITOR_GEN_RESOURCE_REGISTERATION_ID suffixes are rerandomized per editor session (toolchain.NormalizeSymbolBytes semantics); fold the suffix run to the bare prefix so cross-session bundles compare.",
		fields: []wire.Field{wire.VarValue_StringValue, wire.Assembly_OriginalScriptPath, wire.Graph_ID, wire.FuncCaller_ID, wire.VarDef_ID},
		fold:   foldRegistrationID,
	},
}

// registrationIDPrefix marks editor registration IDs whose
// alphanumeric suffix the editor rerandomizes per session.
const registrationIDPrefix = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"

// foldRegistrationID drops the rerandomized suffix run after
// every registration-ID prefix in s.
func foldRegistrationID(s string) (string, bool) {
	if !strings.Contains(s, registrationIDPrefix) {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], registrationIDPrefix) {
			b.WriteString(registrationIDPrefix)
			i += len(registrationIDPrefix)
			for i < len(s) {
				c := s[i]
				if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
					i++
				} else {
					break
				}
			}
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), true
}

// foldBase64Path decodes a base64 blob ID and reports its
// decoded spelling when it carries an Assets/ segment.
func foldBase64Path(s string) (string, bool) {
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", false
	}
	d := string(raw)
	if strings.Contains(d, "Assets/") || strings.Contains(d, `Assets\`) {
		return d, true
	}
	return "", false
}

func canonicalPathString(f wire.Field, s string) string {
	for _, r := range pathFoldRules {
		if !slices.Contains(r.fields, f) {
			continue
		}
		if out, ok := r.fold(s); ok {
			return out
		}
	}
	return s
}

// normalizePath folds stock's absolute -i spellings
// ("C:/.../Assets/Graph.fcg") and the candidate's display
// spellings ("./Assets/Graph.fcg") onto one key: the segment
// from the last "Assets/" onward, else the trimmed path.
func normalizePath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/Assets/"); i >= 0 {
		return p[i+1:]
	}
	p = strings.TrimPrefix(p, "./")
	return p
}

// canonicalManifest renders a manifest keyed by display path
// with every ID renamed through the side's bindings.
func canonicalManifest(man *assembly.ScriptManifest, b Bindings) map[string]string {
	out := map[string]string{}
	if man == nil {
		return out
	}
	pathOf := func(id string) string {
		if p, ok := man.GraphID2Path[id]; ok {
			return normalizePath(p)
		}
		// ScriptDepend entries absent from the inventory
		// still carry blob IDs (base64 paths): fold stock's
		// absolute spelling onto the same key candidate-side.
		if d, ok := foldBase64Path(id); ok {
			return normalizePath(d)
		}
		return id
	}
	names := func(ids []uint64, space wire.IDSpace) []string {
		s := []string{}
		for _, id := range ids {
			s = append(s, b.name(space, id))
		}
		sort.Strings(s)
		return s
	}
	for gid, p := range man.GraphID2Path {
		p = normalizePath(p)
		row := man.ScriptDepend[gid]
		scripts := []string{}
		for _, s := range row.Scripts {
			scripts = append(scripts, pathOf(s))
		}
		sort.Strings(scripts)
		// Fold class [manifest.scripts-dedup]: stock repeats
		// every dependency x3 verbatim, candidate dedupes
		// (recorded intentional delta) — the dependency SET
		// is the semantics, duplicates carry no information.
		scripts = slices.Compact(scripts)
		var sb strings.Builder
		fmt.Fprintf(&sb, "scripts=%v comp=%v enum=%v event=%v partial={", scripts,
			names(row.ComponentItems, wire.IDSpaceType), names(row.EnumItems, wire.IDSpaceType), names(row.EventItems, wire.IDSpaceEvent))
		for _, ownerKey := range contract.SortedKeys(row.PartialPropItems) {
			ownerID, _ := strconv.ParseUint(ownerKey, 10, 64)
			fmt.Fprintf(&sb, "%s=%v;", b.name(wire.IDSpaceType, ownerID), names(row.PartialPropItems[ownerKey], wire.IDSpaceProp))
		}
		sb.WriteString("}")
		out[p] = sb.String()
	}
	// Graph rows for ScriptDepend keys absent from the
	// inventory (assembly-only rows) key by their file stem.
	for gid, row := range man.ScriptDepend {
		if _, ok := man.GraphID2Path[gid]; ok {
			continue
		}
		out["row:"+gid] = fmt.Sprintf("comp=%v enum=%v event=%v", names(row.ComponentItems, wire.IDSpaceType), names(row.EnumItems, wire.IDSpaceType), names(row.EventItems, wire.IDSpaceEvent))
	}
	fe := []string{}
	for gid, list := range man.ForceExportScripts {
		mapped := []string{}
		for _, item := range list {
			mapped = append(mapped, pathOf(item))
		}
		sort.Strings(mapped)
		fe = append(fe, pathOf(gid)+"="+strings.Join(mapped, ","))
	}
	sort.Strings(fe)
	out["$forceExport"] = strings.Join(fe, ";")
	md := append([]string(nil), man.ModuleDepend...)
	sort.Strings(md)
	out["$moduleDepend"] = strings.Join(md, ",")
	ee := []string{}
	for k, v := range man.ElementEnumValueIDs {
		key := k
		if id, err := strconv.ParseUint(k, 10, 64); err == nil {
			key = b.name(wire.IDSpaceType, id)
		}
		ee = append(ee, key+"="+string(v))
	}
	sort.Strings(ee)
	out["$elementEnum"] = strings.Join(ee, ";")
	return out
}
func compareManifests(stock, cand *assembly.ScriptManifest, stockB, candB Bindings) []string {
	sMap, cMap := canonicalManifest(stock, stockB), canonicalManifest(cand, candB)
	keys := map[string]bool{}
	for k := range sMap {
		keys[k] = true
	}
	for k := range cMap {
		keys[k] = true
	}
	diffs := []string{}
	for k := range keys {
		if sMap[k] != cMap[k] {
			diffs = append(diffs, fmt.Sprintf("%s: stock %q vs candidate %q", k, sMap[k], cMap[k]))
		}
	}
	sort.Strings(diffs)
	return diffs
}
