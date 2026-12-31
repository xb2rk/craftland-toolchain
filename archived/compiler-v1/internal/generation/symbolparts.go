package generation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// EditorGenSymbol.json fingerprint parts: a stable projection plus a
// volatile generation token. The split replaces runtime stock probing.

const (
	SymbolStableUnparseable     = "stable:unparseable"
	SymbolGenerationUnparseable = "generation:unparseable"
)

// symbolMemberCollections are the entry-level member arrays whose
// (collection, Name, ID) triples enter the stable projection for
// non-ERes entries.
var symbolMemberCollections = []string{"Props", "Funcs", "Vars", "Items", "Params", "Members", "APIs"}

func symbolValueString(v interface{}, present bool) string {
	if !present {
		return "<missing>"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	return string(b)
}

func symbolEntryName(m map[string]interface{}) string {
	if s, ok := m["Name"].(string); ok {
		return s
	}
	return ""
}

func symbolEntryIDString(m map[string]interface{}) string {
	v, present := m["ID"]
	return symbolValueString(v, present)
}

func symbolSortKey(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	return string(b)
}

func sortSymbolParts(parts []interface{}) {
	sort.SliceStable(parts, func(i, j int) bool {
		return symbolSortKey(parts[i]) < symbolSortKey(parts[j])
	})
}

// isEResName matches the volatile resource enums: the static ERes*
// enums and the graph-map EResKey* enums.
func isEResName(name string) bool { return strings.HasPrefix(name, "ERes") }

// isVolatileSymbolName matches every entry whose ID the editor
// rerandomizes per regeneration: ERes*, EResKey* and the Res graph.
func isVolatileSymbolName(name string) bool {
	return strings.HasPrefix(name, "ERes") || name == "Res"
}

// SymbolFingerprintParts splits EditorGenSymbol.json content into a stable
// projection and a volatile generation token. ERes entries never
// contribute IDs to the stable half; their values are sorted. The suffix
// normalized before parsing keeps a registration-session change from
// changing either identity. Parse failure returns distinct unparseable
// markers that SymbolPartsParseable rejects.
func SymbolFingerprintParts(data []byte) (string, string) {
	norm := NormalizeSymbolBytes(data)
	var root map[string]interface{}
	if json.Unmarshal(norm, &root) != nil {
		return SymbolStableUnparseable, SymbolGenerationUnparseable
	}
	nsName := ""
	nsID := "<missing>"
	if ns, ok := root["NameSpace"].(map[string]interface{}); ok {
		nsName = symbolEntryName(ns)
		nsID = symbolEntryIDString(ns)
	}
	type fileSpace struct {
		path string
		sym  map[string]interface{}
	}
	var spaces []fileSpace
	if arr, ok := root["FileSpaces"].([]interface{}); ok {
		for _, e := range arr {
			fs, ok := e.(map[string]interface{})
			if !ok {
				continue
			}
			path, _ := fs["Path"].(string)
			sym, _ := fs["Symbol"].(map[string]interface{})
			spaces = append(spaces, fileSpace{path: path, sym: sym})
		}
	}
	sort.SliceStable(spaces, func(i, j int) bool {
		if spaces[i].path != spaces[j].path {
			return spaces[i].path < spaces[j].path
		}
		return symbolSortKey(spaces[i].sym) < symbolSortKey(spaces[j].sym)
	})
	stableSpaces := []interface{}{}
	tokenPairs := []interface{}{}
	for _, sp := range spaces {
		secNames := make([]string, 0, len(sp.sym))
		for secName, secVal := range sp.sym {
			if _, ok := secVal.([]interface{}); ok {
				secNames = append(secNames, secName)
			}
		}
		sort.Strings(secNames)
		secProj := map[string]interface{}{}
		for _, secName := range secNames {
			arr := sp.sym[secName].([]interface{})
			entries := []interface{}{}
			for _, e := range arr {
				em, ok := e.(map[string]interface{})
				if !ok {
					entries = append(entries, []interface{}{"raw", symbolValueString(e, true)})
					continue
				}
				name := symbolEntryName(em)
				if isVolatileSymbolName(name) {
					tokenPairs = append(tokenPairs, []interface{}{name, symbolEntryIDString(em)})
				}
				if isEResName(name) {
					items := []interface{}{}
					if iarr, ok2 := em["Items"].([]interface{}); ok2 {
						for _, it := range iarr {
							if im, ok3 := it.(map[string]interface{}); ok3 {
								vv, present := im["Value"]
								items = append(items, []interface{}{symbolEntryName(im), symbolValueString(vv, present)})
							} else {
								items = append(items, []interface{}{"", symbolValueString(it, true)})
							}
						}
					}
					sortSymbolParts(items)
					entries = append(entries, []interface{}{"eres", name, items})
					continue
				}
				members := []interface{}{}
				for _, coll := range symbolMemberCollections {
					marr, ok2 := em[coll].([]interface{})
					if !ok2 {
						continue
					}
					for _, m := range marr {
						if mm, ok3 := m.(map[string]interface{}); ok3 {
							members = append(members, []interface{}{coll, symbolEntryName(mm), symbolEntryIDString(mm)})
						} else {
							members = append(members, []interface{}{coll, "", symbolValueString(m, true)})
						}
					}
				}
				sortSymbolParts(members)
				entries = append(entries, []interface{}{"entry", name, symbolEntryIDString(em), members})
			}
			sortSymbolParts(entries)
			secProj[secName] = entries
		}
		stableSpaces = append(stableSpaces, map[string]interface{}{"Path": sp.path, "Symbol": secProj})
	}
	stableProj := map[string]interface{}{
		"NameSpace":  []interface{}{nsName, nsID},
		"FileSpaces": stableSpaces,
	}
	cb, err := json.Marshal(stableProj)
	if err != nil {
		return SymbolStableUnparseable, SymbolGenerationUnparseable
	}
	sh := sha256.Sum256(cb)
	stableHash := "stable:" + hex.EncodeToString(sh[:])
	sortSymbolParts(tokenPairs)
	tb, err := json.Marshal(tokenPairs)
	if err != nil {
		return SymbolStableUnparseable, SymbolGenerationUnparseable
	}
	th := sha256.Sum256(tb)
	return stableHash, "generation:" + hex.EncodeToString(th[:])
}

// SymbolPartsParseable reports whether both parts came from a parseable
// symbol (neither empty nor an unparseable fallback). Two identical
// unparseable symbols must never pass as equal.
func SymbolPartsParseable(stableHash, generationToken string) bool {
	return stableHash != "" && generationToken != "" &&
		stableHash != SymbolStableUnparseable && generationToken != SymbolGenerationUnparseable
}

// NormalizeSymbolBytes rewrites every registration ID suffix to a
// constant so EditorGenSymbol.json compares equal across editor sessions.
func NormalizeSymbolBytes(data []byte) []byte {
	out := make([]byte, 0, len(data))
	i := 0
	for i < len(data) {
		if bytes.HasPrefix(data[i:], []byte(RegistrationIDPrefix)) {
			out = append(out, RegistrationIDPrefix...)
			out = append(out, 'X')
			i += len(RegistrationIDPrefix)
			for i < len(data) {
				c := data[i]
				if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
					i++
				} else {
					break
				}
			}
			continue
		}
		out = append(out, data[i])
		i++
	}
	return out
}
