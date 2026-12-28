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

// --- Typed EditorGenSymbol.json projection for fingerprinting ---
//
// The document shape is fixed by the editor generator: a namespace
// entry plus file spaces, each holding named sections (Components,
// Graphs, Enums, Events, Tuples, ...) of entries with Name/ID and
// member arrays. Decoding into typed structs (instead of generic
// maps) keeps the fingerprint logic free of unchecked assertions;
// ID/Value stay raw because editor IDs are not uniformly numeric
// (registration strings, negative local IDs). Malformed members
// degrade exactly as before: non-array collections are skipped and
// non-object elements fall into the raw branch.

// editorFingerprintEntry is one symbol entry (or member) in the
// editor symbol document.
type editorFingerprintEntry struct {
	NameRaw json.RawMessage `json:"Name"`
	ID      json.RawMessage `json:"ID"`
	Value   json.RawMessage `json:"Value"`
	Props   json.RawMessage `json:"Props"`
	Funcs   json.RawMessage `json:"Funcs"`
	Vars    json.RawMessage `json:"Vars"`
	Items   json.RawMessage `json:"Items"`
	Params  json.RawMessage `json:"Params"`
	Members json.RawMessage `json:"Members"`
	APIs    json.RawMessage `json:"APIs"`
}

func (e *editorFingerprintEntry) name() string {
	var s string
	if err := json.Unmarshal(e.NameRaw, &s); err == nil {
		return s
	}
	return ""
}

func (e *editorFingerprintEntry) idString() string {
	return rawJSONValueString(e.ID)
}

// collection decodes one member array; absent or non-array fields
// yield nil (skipped), matching the previous generic-map behavior.
func (e *editorFingerprintEntry) collection(field string) []json.RawMessage {
	var raw json.RawMessage
	switch field {
	case "Props":
		raw = e.Props
	case "Funcs":
		raw = e.Funcs
	case "Vars":
		raw = e.Vars
	case "Items":
		raw = e.Items
	case "Params":
		raw = e.Params
	case "Members":
		raw = e.Members
	case "APIs":
		raw = e.APIs
	}
	if len(raw) == 0 {
		return nil
	}
	var out []json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

type editorFingerprintSpace struct {
	Path   string                     `json:"Path"`
	Symbol map[string]json.RawMessage `json:"Symbol"`
}

type editorFingerprintDoc struct {
	NameSpace  *editorFingerprintEntry  `json:"NameSpace"`
	FileSpaces []editorFingerprintSpace `json:"FileSpaces"`
}

// decodeFingerprintEntry decodes one raw element as an entry;
// non-object elements report false and take the raw branch.
func decodeFingerprintEntry(raw json.RawMessage) (editorFingerprintEntry, bool) {
	var e editorFingerprintEntry
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return e, false
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return e, false
	}
	return e, true
}

// rawJSONValueString renders a raw JSON value compactly, or
// "<missing>" when the field was absent.
func rawJSONValueString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "<missing>"
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

func symSortKey(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%#v", v)
	}
	return string(b)
}

func sortSymParts[T any](parts []T) {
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

// --- Stable projection part types (marshal to the historical
// array shapes so fingerprints stay byte-identical). ---

type symTokenPair struct{ Name, ID string }

func (p symTokenPair) MarshalJSON() ([]byte, error) {
	return json.Marshal([]string{p.Name, p.ID})
}

type symNameValue struct{ Name, Value string }

func (p symNameValue) MarshalJSON() ([]byte, error) {
	return json.Marshal([]string{p.Name, p.Value})
}

type symMemberTriple struct{ Collection, Name, ID string }

func (p symMemberTriple) MarshalJSON() ([]byte, error) {
	return json.Marshal([]string{p.Collection, p.Name, p.ID})
}

type symEntryPart struct {
	kind    string // "raw" | "eres" | "entry"
	raw     string
	name    string
	id      string
	items   []symNameValue
	members []symMemberTriple
}

func (p symEntryPart) MarshalJSON() ([]byte, error) {
	switch p.kind {
	case "raw":
		return json.Marshal([]string{"raw", p.raw})
	case "eres":
		items := p.items
		if items == nil {
			items = []symNameValue{}
		}
		return json.Marshal([]any{"eres", p.name, items})
	default:
		members := p.members
		if members == nil {
			members = []symMemberTriple{}
		}
		return json.Marshal([]any{"entry", p.name, p.id, members})
	}
}

type symSpaceProj struct {
	Path   string                    `json:"Path"`
	Symbol map[string][]symEntryPart `json:"Symbol"`
}

// Field order matches the historical map marshal (encoding/json
// sorts map keys: FileSpaces < NameSpace) so hashes stay identical.
type symStableProj struct {
	FileSpaces []symSpaceProj `json:"FileSpaces"`
	NameSpace  [2]string      `json:"NameSpace"`
}

// EditorFingerprintParts splits EditorGenSymbol.json into a stable
// projection hash and a volatile generation token (V1
// SymbolFingerprintParts semantics): ERes* entries contribute only
// sorted member name/value pairs to the stable half, volatile entry
// IDs go to the token half, everything else contributes
// (name, ID, member triples) to the stable half.
func EditorFingerprintParts(data []byte) (stable, generation string, err error) {
	norm := NormalizeSymbolBytes(data)
	var doc editorFingerprintDoc
	if jerr := json.Unmarshal(norm, &doc); jerr != nil {
		return "", "", fmt.Errorf("toolchain: parse editor symbol: %w", jerr)
	}
	nsName := ""
	nsID := "<missing>"
	if doc.NameSpace != nil {
		nsName = doc.NameSpace.name()
		nsID = doc.NameSpace.idString()
	}
	spaces := doc.FileSpaces
	sort.SliceStable(spaces, func(i, j int) bool {
		if spaces[i].Path != spaces[j].Path {
			return spaces[i].Path < spaces[j].Path
		}
		return symSortKey(spaces[i].Symbol) < symSortKey(spaces[j].Symbol)
	})
	stableSpaces := []symSpaceProj{}
	tokenPairs := []symTokenPair{}
	for _, sp := range spaces {
		secNames := make([]string, 0, len(sp.Symbol))
		sections := make(map[string][]json.RawMessage, len(sp.Symbol))
		for secName, secRaw := range sp.Symbol {
			var arr []json.RawMessage
			if jerr := json.Unmarshal(secRaw, &arr); jerr != nil {
				continue
			}
			secNames = append(secNames, secName)
			sections[secName] = arr
		}
		sort.Strings(secNames)
		secProj := map[string][]symEntryPart{}
		for _, secName := range secNames {
			entries := []symEntryPart{}
			for _, raw := range sections[secName] {
				em, ok := decodeFingerprintEntry(raw)
				if !ok {
					entries = append(entries, symEntryPart{kind: "raw", raw: rawJSONValueString(raw)})
					continue
				}
				name := em.name()
				if isVolatileSymbolName(name) {
					tokenPairs = append(tokenPairs, symTokenPair{Name: name, ID: em.idString()})
				}
				if isEResName(name) {
					items := []symNameValue{}
					for _, it := range em.collection("Items") {
						if im, ok2 := decodeFingerprintEntry(it); ok2 {
							items = append(items, symNameValue{Name: im.name(), Value: rawJSONValueString(im.Value)})
						} else {
							items = append(items, symNameValue{Name: "", Value: rawJSONValueString(it)})
						}
					}
					sortSymParts(items)
					entries = append(entries, symEntryPart{kind: "eres", name: name, items: items})
					continue
				}
				members := []symMemberTriple{}
				for _, coll := range editorMemberCollections {
					for _, m := range em.collection(coll) {
						if mm, ok2 := decodeFingerprintEntry(m); ok2 {
							members = append(members, symMemberTriple{Collection: coll, Name: mm.name(), ID: mm.idString()})
						} else {
							members = append(members, symMemberTriple{Collection: coll, Name: "", ID: rawJSONValueString(m)})
						}
					}
				}
				sortSymParts(members)
				entries = append(entries, symEntryPart{kind: "entry", name: name, id: em.idString(), members: members})
			}
			sortSymParts(entries)
			secProj[secName] = entries
		}
		stableSpaces = append(stableSpaces, symSpaceProj{Path: sp.Path, Symbol: secProj})
	}
	stableProj := symStableProj{
		NameSpace:  [2]string{nsName, nsID},
		FileSpaces: stableSpaces,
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
