package toolchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/source"
)

// registrationIDPrefix marks editor registration IDs that the editor
// rerandomizes per session; NormalizeSymbolBytes rewrites every such
// suffix to a constant so fingerprints compare across sessions
// (V1 generation.NormalizeSymbolBytes semantics).
const registrationIDPrefix = "EDITOR_GEN_RESOURCE_REGISTERATION_ID"

// editorMemberCollections are entry-level member arrays whose
// (collection, Name, ID) triples enter the stable projection for
// non-ERes entries (V1 symbolMemberCollections).
var editorMemberCollections = []string{"Props", "Funcs", "Vars", "Items", "Params", "Members", "APIs"}

// NormalizeSymbolBytes rewrites every registration ID suffix to a
// constant so EditorGenSymbol.json compares equal across sessions.
func NormalizeSymbolBytes(data []byte) []byte {
	out := make([]byte, 0, len(data))
	i := 0
	for i < len(data) {
		if bytes.HasPrefix(data[i:], []byte(registrationIDPrefix)) {
			out = append(out, registrationIDPrefix...)
			out = append(out, 'X')
			i += len(registrationIDPrefix)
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

func symValueString(v interface{}, present bool) string {
	if !present {
		return "<missing>"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	return string(b)
}

func symEntryName(m map[string]interface{}) string {
	if s, ok := m["Name"].(string); ok {
		return s
	}
	return ""
}

func symEntryIDString(m map[string]interface{}) string {
	v, present := m["ID"]
	return symValueString(v, present)
}

func symSortKey(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	return string(b)
}

func sortSymParts(parts []interface{}) {
	sort.SliceStable(parts, func(i, j int) bool {
		return symSortKey(parts[i]) < symSortKey(parts[j])
	})
}

func isEResName(name string) bool { return len(name) >= 4 && name[:4] == "ERes" }

// isVolatileSymbolName marks generation-volatile editor symbols.
// The exact "Res" graph name is a faithful port of V1
// generation/symbolparts.go isVolatileName: ERes* entries and the
// Res graph are re-randomized per regeneration.
func isVolatileSymbolName(name string) bool {
	return isEResName(name) || name == "Res"
}

// EditorFingerprintParts splits EditorGenSymbol.json into a stable
// projection hash and a volatile generation token (V1
// SymbolFingerprintParts semantics): ERes* entries contribute only
// sorted member name/value pairs to the stable half, volatile entry
// IDs go to the token half, everything else contributes
// (name, ID, member triples) to the stable half.
func EditorFingerprintParts(data []byte) (stable, generation string, err error) {
	norm := NormalizeSymbolBytes(data)
	var root map[string]interface{}
	if jerr := json.Unmarshal(norm, &root); jerr != nil {
		return "", "", fmt.Errorf("toolchain: parse editor symbol: %w", jerr)
	}
	nsName := ""
	nsID := "<missing>"
	if ns, ok := root["NameSpace"].(map[string]interface{}); ok {
		nsName = symEntryName(ns)
		nsID = symEntryIDString(ns)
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
			p, _ := fs["Path"].(string)
			sym, _ := fs["Symbol"].(map[string]interface{})
			spaces = append(spaces, fileSpace{path: p, sym: sym})
		}
	}
	sort.SliceStable(spaces, func(i, j int) bool {
		if spaces[i].path != spaces[j].path {
			return spaces[i].path < spaces[j].path
		}
		return symSortKey(spaces[i].sym) < symSortKey(spaces[j].sym)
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
					entries = append(entries, []interface{}{"raw", symValueString(e, true)})
					continue
				}
				name := symEntryName(em)
				if isVolatileSymbolName(name) {
					tokenPairs = append(tokenPairs, []interface{}{name, symEntryIDString(em)})
				}
				if isEResName(name) {
					items := []interface{}{}
					if iarr, ok2 := em["Items"].([]interface{}); ok2 {
						for _, it := range iarr {
							if im, ok3 := it.(map[string]interface{}); ok3 {
								vv, present := im["Value"]
								items = append(items, []interface{}{symEntryName(im), symValueString(vv, present)})
							} else {
								items = append(items, []interface{}{"", symValueString(it, true)})
							}
						}
					}
					sortSymParts(items)
					entries = append(entries, []interface{}{"eres", name, items})
					continue
				}
				members := []interface{}{}
				for _, coll := range editorMemberCollections {
					marr, ok2 := em[coll].([]interface{})
					if !ok2 {
						continue
					}
					for _, m := range marr {
						if mm, ok3 := m.(map[string]interface{}); ok3 {
							members = append(members, []interface{}{coll, symEntryName(mm), symEntryIDString(mm)})
						} else {
							members = append(members, []interface{}{coll, "", symValueString(m, true)})
						}
					}
				}
				sortSymParts(members)
				entries = append(entries, []interface{}{"entry", name, symEntryIDString(em), members})
			}
			sortSymParts(entries)
			secProj[secName] = entries
		}
		stableSpaces = append(stableSpaces, map[string]interface{}{"Path": sp.path, "Symbol": secProj})
	}
	stableProj := map[string]interface{}{
		"NameSpace":  []interface{}{nsName, nsID},
		"FileSpaces": stableSpaces,
	}
	cb, jerr := json.Marshal(stableProj)
	if jerr != nil {
		return "", "", fmt.Errorf("toolchain: editor stable projection: %w", jerr)
	}
	sh := sha256.Sum256(cb)
	stable = "stable:" + hex.EncodeToString(sh[:])
	sortSymParts(tokenPairs)
	tb, jerr := json.Marshal(tokenPairs)
	if jerr != nil {
		return "", "", fmt.Errorf("toolchain: editor generation token: %w", jerr)
	}
	th := sha256.Sum256(tb)
	generation = "generation:" + hex.EncodeToString(th[:])
	return stable, generation, nil
}

// LoadEditorFingerprint reads EditorGenSymbol.json at p exactly once
// and returns its stable/generation fingerprint parts plus the raw
// content digest.
func LoadEditorFingerprint(fsys fs.FS, p string) (stable, generation string, digest contract.Digest, err error) {
	data, err := fs.ReadFile(fsys, source.NormalizePath(p))
	if err != nil {
		return "", "", contract.Digest{}, fmt.Errorf("toolchain: read editor symbol %s: %w", p, err)
	}
	digest = contract.SumSHA256(data)
	stable, generation, err = EditorFingerprintParts(data)
	if err != nil {
		return "", "", contract.Digest{}, err
	}
	return stable, generation, digest, nil
}
