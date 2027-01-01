package editorgen

import (
	"strings"
)

// sanitizeECA is jG.SanitizeString (the generator's own
// sanitizer, used as graph-name fallback): characters
// outside [0-9a-zA-Z_] map through %63 of the digit-first
// alphabet, leading digit gets a single underscore.
func sanitizeECA(s string) string {
	if s == "" {
		return s
	}
	const chars = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_"
	var b strings.Builder
	b.Grow(len(s) + 1)
	for _, r := range s {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte(chars[int(r)%len(chars)])
		}
	}
	out := b.String()
	if out != "" && out[0] >= '0' && out[0] <= '9' {
		out = "_" + out
	}
	return out
}

// sanitize is stock's pb.o (module 63653 in common~ED),
// the sanitizer GetScriptName ends every path with: each
// character outside [0-9A-Za-z_] is replaced by the base-62
// spelling of its char code over the alphabet below, and
// when anything changed or the result starts with a digit
// the whole string is wrapped in double underscores.
// (Distinct from jG.SanitizeString, which GetScriptName
// does not use. JS iterates UTF-16 units; Go ranges runes
// — identical for the BMP labels settings carry.)
func sanitize(s string) string {
	const alphabet = "0ABCDEFGHIJKLMNOPQRSTUVWXYZ1234_6abcdefghijklmnopqrstuvwxyz6789"
	var b strings.Builder
	b.Grow(len(s) + 4)
	changed := false
	for _, r := range s {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' {
			b.WriteRune(r)
			continue
		}
		changed = true
		n := int(r)
		var enc []byte
		for n >= len(alphabet) {
			enc = append([]byte{alphabet[n%len(alphabet)]}, enc...)
			n /= len(alphabet)
		}
		enc = append([]byte{alphabet[n]}, enc...)
		b.Write(enc)
	}
	out := b.String()
	if changed || (out != "" && out[0] >= '0' && out[0] <= '9') {
		out = "__" + out + "__"
	}
	return out
}

// labels is the parsed EditorGenSymbolSetting.asset
// override table: section -> internal name -> entry.
// Entry shapes mirror GenSymbol in the asset:
//
//	Components: {label, props: {propInternal: {label}}}
//	Events:     {label, params: {...}}
//	Enums:      {label, members: {memberInternal: {label}}}
//	Tuples:     {label}
//	Graphs:     {label, vars: {...}, funcs: {...}}
//	Aliases:    {label}
type labels struct {
	sections map[string]map[string]*assetObj
}

func loadLabels(path string) (*labels, error) {
	doc, err := loadAssetFile(path)
	if err != nil {
		return nil, err
	}
	l := &labels{sections: map[string]map[string]*assetObj{}}
	gs := doc.obj("GenSymbol")
	if gs == nil {
		return l, nil
	}
	for _, sec := range []string{"Components", "Events", "Graphs", "Enums", "Tuples", "Aliases"} {
		m := map[string]*assetObj{}
		if sub := gs.obj(sec); sub != nil {
			for _, e := range sub.entries() {
				if ent, ok := e[1].(*assetObj); ok {
					m[e[0].(string)] = ent
				}
			}
		}
		l.sections[sec] = m
	}
	return l, nil
}

func (l *labels) section(name string) map[string]*assetObj {
	if l == nil {
		return nil
	}
	return l.sections[name]
}

// override returns the label override for (kind, owner, name)
// following getEditorGenLabel: top-level kinds look up their
// own section by internal name; member kinds look up the
// owner's sub-map (props/members/params/vars/funcs).
func (l *labels) override(kind, owner, name string) string {
	if l == nil {
		return ""
	}
	sectionFor := func(k string) map[string]*assetObj { return l.sections[k] }
	top := map[string]string{
		"component": "Components", "event": "Events", "graph": "Graphs",
		"enum": "Enums", "tuple": "Tuples", "alias": "Aliases",
	}
	if sec, ok := top[kind]; ok {
		if ent := sectionFor(sec)[name]; ent != nil {
			return ent.str("label")
		}
		return ""
	}
	memberSection := map[string]string{
		"prop": "Components", "enumMember": "Enums", "event": "Events",
	}
	secName, ok := memberSection[kind]
	if !ok {
		switch kind {
		case "tupleMember":
			secName = "Tuples"
		case "graphVar":
			secName = "Graphs"
		case "graphFunc":
			secName = "Graphs"
		default:
			return ""
		}
	}
	subKey := map[string]string{
		"prop": "props", "enumMember": "members", "tupleMember": "members",
		"event": "params", "graphVar": "vars", "graphFunc": "funcs",
	}[kind]
	ent := sectionFor(secName)[owner]
	if ent == nil {
		return ""
	}
	if sub := ent.obj(subKey); sub != nil {
		if m, ok := sub.get(name); ok {
			if mo, ok := m.(*assetObj); ok {
				return mo.str("label")
			}
		}
	}
	return ""
}
