package editorgen

import "strings"

// fcTypeResult mirrors stock TranslateECATypeToFCType's
// {fcType, needAlias} pair.
type fcTypeResult struct {
	fcType    string
	needAlias bool
}

// primitiveNames is stock's NG.o map (module 66578):
// ECA primitive/generic head names to FC spellings.
var primitiveNames = map[string]string{
	"entity": "entity", "Int": "int", "Int64": "int64", "Float": "float",
	"String": "string", "Bool": "bool", "Vector3": "Vector3", "Color": "Color",
	"ListT": "List", "List": "List<object>", "MapT": "Map",
	"Map": "Map<object, object>", "Object": "object", "any": "object",
	"null": "object",
}

// lookupType resolves a registered type name: the
// builtin description wins for names it defines (settings
// entries for builtin types merge into the same model in
// stock — ScriptName/bases stay the description's), then
// custom (settings) types, then synthesized generics.
func (g *generator) lookupType(name string) *DescType {
	if t := g.desc.lookup(name); t != nil {
		return t
	}
	if t, ok := g.customTypes[name]; ok {
		return t
	}
	return nil
}

// scriptName mirrors ugcLanguageModule.GetScriptName:
// label override wins, then the sanitized label argument,
// then kind-specific description fallbacks, sanitized.
func (g *generator) scriptName(id, kind, owner, label string) string {
	if v := g.labels.override(kind, owner, id); v != "" {
		return v
	}
	if label != "" {
		return sanitize(label)
	}
	name := id
	switch kind {
	case "component", "enum", "tuple":
		if t := g.lookupType(id); t != nil && t.ScriptName != "" {
			name = t.ScriptName
		}
	case "prop", "enumMember", "tupleMember":
		if t := g.lookupType(owner); t != nil {
			if it := t.itemByName(id); it != nil && it.ScriptName != "" {
				name = it.ScriptName
			}
		}
	case "event":
		if ev := g.desc.Events[id]; ev != nil && ev.ScriptName != "" {
			name = ev.ScriptName
		}
	case "alias":
		if al, ok := g.editorAliases[id]; ok && al.label != "" {
			name = al.label
		}
	}
	return sanitize(name)
}

// logicNode is a formal-logic view of a type: either a leaf
// type or an And/Or composition of operand nodes (stock
// class b / m duality in the wz model).
type logicNode struct {
	typ  *DescType    // leaf (when op == 0)
	op   byte         // '&' or '|' (0 = leaf)
	subs []*logicNode // operands (when op != 0)
}

func (n *logicNode) leafName() string {
	if n == nil || n.typ == nil {
		return ""
	}
	return n.typ.Name
}

// withBases mirrors wz.GetFormalLogicWithBases: aliases
// recurse into their target expression; a type with a base
// expression becomes And(type, parse(baseExpr)) simplified;
// baseless types stay leaves.
func (g *generator) withBases(t *DescType, depth int) *logicNode {
	if t == nil || depth > 16 {
		return nil
	}
	if t.Kind == "alias" {
		return g.parseLogic(t.BasesRaw, depth+1)
	}
	if strings.TrimSpace(t.BasesRaw) == "" {
		return &logicNode{typ: t}
	}
	base := g.parseLogic(t.BasesRaw, depth+1)
	if base == nil {
		return &logicNode{typ: t}
	}
	subs := []*logicNode{{typ: t}}
	subs = append(subs, flattenLogic(base, '&')...)
	return &logicNode{op: '&', subs: subs}
}

// flattenLogic splices same-op children into the parent.
func flattenLogic(n *logicNode, op byte) []*logicNode {
	if n == nil {
		return nil
	}
	if n.op != op {
		return []*logicNode{n}
	}
	var out []*logicNode
	for _, s := range n.subs {
		out = append(out, flattenLogic(s, op)...)
	}
	return out
}

func (g *generator) parseLogic(expr string, depth int) *logicNode {
	if depth > 16 {
		return nil
	}
	op := topLevelOp(expr)
	if op == 0 {
		name := strings.TrimSpace(expr)
		if t := g.lookupType(name); t != nil {
			return g.withBases(t, depth+1)
		}
		return &logicNode{typ: &DescType{Name: name, Kind: "type"}}
	}
	parts := splitTopLevel(expr, op)
	var subs []*logicNode
	for _, p := range parts {
		if sub := g.parseLogic(p, depth+1); sub != nil {
			subs = append(subs, flattenLogic(sub, op)...)
		}
	}
	if len(subs) == 1 {
		return subs[0]
	}
	return &logicNode{op: op, subs: subs}
}

// hideBasesInAnds mirrors wz.hidebasesInAnds: drop And
// operands whose name appears in any operand's base list;
// a single survivor collapses to it.
func (g *generator) hideBasesInAnds(n *logicNode) *logicNode {
	if n == nil || n.op != '&' {
		return n
	}
	hidden := map[string]bool{}
	var collect func(x *logicNode)
	collect = func(x *logicNode) {
		if x == nil {
			return
		}
		if x.typ != nil {
			for _, b := range x.typ.Bases() {
				hidden[b] = true
			}
		}
		for _, s := range x.subs {
			collect(s)
		}
	}
	collect(n)
	var kept []*logicNode
	for _, s := range n.subs {
		if !hidden[s.leafName()] {
			kept = append(kept, s)
		}
	}
	if len(kept) == 1 {
		return kept[0]
	}
	return &logicNode{op: '&', subs: kept}
}

// formalNoBases mirrors wz.GetFormalLogicNoBases.
func (g *generator) formalNoBases(t *DescType) *logicNode {
	wb := g.withBases(t, 0)
	if wb == nil {
		return nil
	}
	if wb.op == '&' {
		return g.hideBasesInAnds(wb)
	}
	if wb.op == '|' {
		subs := make([]*logicNode, 0, len(wb.subs))
		for _, s := range wb.subs {
			if s.op == '&' {
				subs = append(subs, g.hideBasesInAnds(s))
			} else {
				subs = append(subs, s)
			}
		}
		return &logicNode{op: '|', subs: subs}
	}
	return wb
}

func (n *logicNode) basesContains(name string) bool {
	if n == nil || n.typ == nil {
		return false
	}
	for _, b := range n.typ.Bases() {
		if b == name {
			return true
		}
	}
	return false
}

// isComponentExtension reports whether t's base chain
// reaches the Component root type.
func (g *generator) isComponentExtension(t *DescType) bool {
	seen := map[string]bool{}
	var walk func(cur *DescType) bool
	walk = func(cur *DescType) bool {
		if cur == nil || seen[cur.Name] {
			return false
		}
		seen[cur.Name] = true
		for _, b := range cur.Bases() {
			if b == "Component" {
				return true
			}
			if walk(g.lookupType(b)) {
				return true
			}
		}
		return false
	}
	return walk(t)
}

// translateECAType mirrors TranslateECATypeToFCType for the
// slice-1 surface (see package doc for deferred branches).
func (g *generator) translateECAType(name string) fcTypeResult {
	if r, ok := g.translateMemo[name]; ok {
		return r
	}
	res := g.translateECATypeUncached(name)
	g.translateMemo[name] = res
	return res
}

func (g *generator) translateECATypeUncached(name string) fcTypeResult {
	if name == "SceneID" {
		return fcTypeResult{fcType: "string"}
	}
	t := g.lookupType(name)
	if t == nil {
		return fcTypeResult{fcType: "object"}
	}
	if g.fccCustomTypes[t.Name] {
		return fcTypeResult{fcType: "object"}
	}
	if t.Kind == "alias" {
		if al, ok := g.editorAliases[t.Name]; ok {
			g.useModule(al.moduleLib)
			return fcTypeResult{fcType: g.scriptName(t.Name, "alias", "", al.label)}
		}
	}
	if tup, ok := g.editorTuples[t.Name]; ok {
		g.useModule(tup.moduleLib)
		return fcTypeResult{fcType: g.scriptName(t.Name, "tuple", "", tup.label)}
	}
	l := g.formalNoBases(t)
	if l == nil {
		return fcTypeResult{fcType: "object"}
	}
	if l.basesContains("Tuple") {
		return fcTypeResult{fcType: "List<object>"}
	}
	// Generic instantiation (ListT/MapT, explicit or synthesized).
	genBase, elems := l.typGeneric()
	if genBase != "" {
		base := primitiveNames[genBase]
		if base == "" {
			base = genBase
		}
		if len(elems) == 0 {
			if genBase == "MapT" {
				elems = []string{"object", "object"}
			} else {
				elems = []string{"object"}
			}
		}
		parts := make([]string, len(elems))
		for i, e := range elems {
			parts[i] = g.translateECAType(e).fcType
		}
		return fcTypeResult{fcType: base + "<" + strings.Join(parts, ", ") + ">"}
	}
	if l.op != 0 && t.Custom {
		parts := make([]string, 0, len(l.subs))
		seen := map[string]bool{}
		for _, s := range l.subs {
			p := g.translateECAType(s.leafName()).fcType
			if !seen[p] {
				seen[p] = true
				parts = append(parts, p)
			}
		}
		sep := " | "
		if l.op == '&' {
			sep = " & "
		}
		return fcTypeResult{fcType: strings.Join(parts, sep), needAlias: true}
	}
	// Leaf naming (also the builtin formal-logic fallback:
	// stock names from the original type when the collapsed
	// logic view has no single leaf).
	leaf := l.typ
	if leaf == nil {
		leaf = t
	}
	if mapped, ok := primitiveNames[leaf.ScriptName]; ok && leaf.ScriptName != "" {
		return fcTypeResult{fcType: mapped}
	}
	if mapped, ok := primitiveNames[t.Name]; ok {
		return fcTypeResult{fcType: mapped}
	}
	if g.isComponentExtension(t) {
		name := g.scriptName(t.Name, "component", "", "")
		if name == "" {
			name = t.ScriptName
		}
		return fcTypeResult{fcType: "entity<" + name + ">"}
	}
	if t.IsEnumKind() {
		return fcTypeResult{fcType: g.scriptName(t.Name, "enum", "", "")}
	}
	if t.ScriptName != "" {
		return fcTypeResult{fcType: t.ScriptName}
	}
	return fcTypeResult{fcType: t.Name}
}

// typGeneric extracts generic instantiation info from a
// leaf logic node (explicit description entries carry the
// ListT_/MapT_ name pattern; synthesized entries carry it
// directly).
func (n *logicNode) typGeneric() (string, []string) {
	if n == nil || n.typ == nil || n.op != 0 {
		return "", nil
	}
	t := n.typ
	if t.GenericBase != "" {
		return t.GenericBase, t.Elements
	}
	if strings.HasPrefix(t.Name, "ListT_") {
		return "ListT", []string{strings.TrimPrefix(t.Name, "ListT_")}
	}
	if strings.HasPrefix(t.Name, "MapT_") {
		rest := strings.TrimPrefix(t.Name, "MapT_")
		for i := 0; i < len(rest); i++ {
			if rest[i] == '_' {
				return "MapT", []string{rest[:i], rest[i+1:]}
			}
		}
	}
	return "", nil
}

// translateAlias mirrors TranslateECATypeToFCAlias: when the
// translation needs an alias (formal-logic compositions),
// register EDITOR_GEN_<expr> in the ordered alias map and
// return its name.
func (g *generator) translateAlias(name string) string {
	r := g.translateECAType(name)
	if !r.needAlias {
		return r.fcType
	}
	var b strings.Builder
	b.WriteString("EDITOR_GEN_")
	for _, c := range name {
		switch c {
		case '&':
			b.WriteString("AND")
		case '|':
			b.WriteString("OR")
		case '(':
			b.WriteString("L_PAREN")
		case ')':
			b.WriteString("R_PAREN")
		default:
			b.WriteRune(c)
		}
	}
	aliasName := b.String()
	g.aliasMap.set(aliasName, r.fcType)
	return aliasName
}
