package generation

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/compwire"

	"craftland/compiler/internal/pathutil"
)

// manifest: ScriptManifest/blob/index helpers for merge-serve —
// manifestSD, graphID2Path, importedGIDs, closureBFS, setsEqualAny,
// findBlobKind, hasUnknownFields and the canonical assembly indexes
// (enumIndexByName, propNameIndex, propIndexByID, eventIndexByID).
// Ported from wrapper/serve.go (v1) per
// docs/audits/v2-wrapper-design.md sections 1.1/2.2; mechanically split
// out of merge.go with bodies v1-verbatim (behavior-preserving). The
// manifest rewrite phase of mergeFromIso stays inline in mergeiso.go:
// it shares that function's fail closure and locals, so extracting it
// as a separate function is deliberately deferred.

// Manifest is the typed top-level read layer for ScriptManifest.json:
// the GraphID2Path and ScriptDepend sections are typed, rows stay raw
// maps owned by the manifestphase merge algorithm (write-path migration
// is a later wave), and unknown top-level fields are preserved in Raw.
// ScriptDepend is nil when the section is absent, preserving the nil
// semantics of manifestSD; a present-but-empty section stays non-nil.
// Rows that are not JSON objects convert to a nil entry (key preserved);
// Raw retains the original value so validators can still fail closed.
type Manifest struct {
	GraphID2Path map[string]string
	ScriptDepend map[string]map[string]any
	Raw          map[string]any
}

// LoadManifestTyped reads a ScriptManifest.json via loadManifest and
// projects its top-level sections through graphID2Path and manifestSD.
func LoadManifestTyped(path string) (*Manifest, error) {
	raw, err := LoadManifest(path)
	if err != nil {
		return nil, err
	}
	m := &Manifest{GraphID2Path: GraphID2Path(raw), Raw: raw}
	if sd := ManifestSD(raw); sd != nil {
		m.ScriptDepend = make(map[string]map[string]any, len(sd))
		for gid, row := range sd {
			entry, _ := row.(map[string]any)
			m.ScriptDepend[gid] = entry
		}
	}
	return m, nil
}

// manifestSD returns the ScriptDepend section of a manifest map, or nil.
func ManifestSD(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m["ScriptDepend"].(map[string]any); ok {
		return v
	}
	return nil
}

// graphID2Path inverts the manifest GraphID2Path section to gid -> path.
func GraphID2Path(m map[string]any) map[string]string {
	out := map[string]string{}
	if raw, ok := m["GraphID2Path"].(map[string]any); ok {
		for k, v := range raw {
			if s, ok2 := v.(string); ok2 {
				out[k] = s
			}
		}
	}
	return out
}

// isSpaceByte reports whether b is FCG whitespace (space, tab, CR or LF).
// Local copy of the wrapper stage parser's predicate, used by the
// import-path resolution below.
func isSpaceByte(b byte) bool {
	return b == ' ' || b == 9 || b == 13 || b == 10
}

// importedGIDs returns prev-manifest graph IDs that a (possibly new) source
// file imports, resolving import paths relative to the importing file.
func ImportedGIDs(cwd, rel string, path2gid map[string]string) []string {
	data, err := os.ReadFile(filepath.Join(cwd, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	return SourceImportGIDs(StripComments(string(data)), rel, path2gid)
}

func SourceImportGIDs(clean, rel string, path2gid map[string]string) []string {
	dir := ""
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		dir = rel[:i]
	}
	var out []string
	for _, line := range strings.Split(clean, "\n") {
		t := strings.TrimLeft(line, string([]byte{32, 9, 13}))
		if !strings.HasPrefix(t, "import") {
			continue
		}
		rest := t[len("import"):]
		if rest != "" && !isSpaceByte(rest[0]) && rest[0] != 34 {
			continue
		}
		q1 := strings.IndexByte(rest, 34)
		if q1 < 0 {
			continue
		}
		rel2 := rest[q1+1:]
		q2 := strings.IndexByte(rel2, 34)
		if q2 < 0 {
			continue
		}
		imp := rel2[:q2]
		cand := imp
		if dir != "" {
			cand = dir + "/" + imp
		}
		var parts []string
		for _, seg := range strings.Split(cand, "/") {
			if seg == "." || seg == "" {
				continue
			}
			if seg == ".." {
				if len(parts) > 0 {
					parts = parts[:len(parts)-1]
				}
				continue
			}
			parts = append(parts, seg)
		}
		norm := strings.Join(parts, "/")
		if gid, ok := path2gid["./"+norm]; ok {
			out = append(out, gid)
		} else if gid, ok := path2gid[norm]; ok {
			out = append(out, gid)
		} else if gid, ok := path2gid["./"+AssetsDirName+"/"+norm]; ok {
			out = append(out, gid)
		}
	}
	return out
}

// closureBFS returns the transitive closure of starts over the
// manifest's ScriptDepend[gid].Scripts edges (graph IDs this graph
// depends on). Unknown IDs (no ScriptDepend entry) are included as
// leaves. Despite the name the walk is stack-based DFS; only the
// resulting set is used, so traversal order does not matter.
func ClosureBFS(manifest map[string]any, starts []string) map[string]bool {
	sd := ManifestSD(manifest)
	seen := map[string]bool{}
	stack := append([]string{}, starts...)
	for len(stack) > 0 {
		g := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[g] {
			continue
		}
		seen[g] = true
		entry, _ := sd[g].(map[string]any)
		if entry == nil {
			continue
		}
		if scripts, ok := entry["Scripts"].([]any); ok {
			for _, s := range scripts {
				if ss, ok2 := s.(string); ok2 && !seen[ss] {
					stack = append(stack, ss)
				}
			}
		}
	}
	return seen
}

// Reordered script dependencies are equivalent, but a duplicated ID
// must not mask removal of a different dependency.
func SetsEqualAny(a, b any) bool {
	la, _ := a.([]any)
	lb, _ := b.([]any)
	if len(la) != len(lb) {
		return false
	}
	set := map[string]int{}
	for _, x := range la {
		if s, ok := x.(string); ok {
			set[s]++
		}
	}
	for _, x := range lb {
		s, ok := x.(string)
		if !ok || set[s] == 0 {
			return false
		}
		set[s]--
	}
	return true
}

// findBlobKind locates a compiled blob by its decoded source path.
// assembly=true matches .fccb files, false matches graph blobs.
func FindBlobKind(dir, rel string, assembly bool) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ExtFCCB) != assembly {
			continue
		}
		ds := BlobSourcePath(name)
		if ds == "./"+rel || ds == rel {
			return filepath.Join(dir, name)
		}
	}
	return ""
}

// The blob name contains a compiler prefix before the base64 source path.
func BlobSourcePath(name string) string {
	s := strings.TrimSuffix(name, ExtFCCB)
	for len(s)%4 != 0 {
		s += "="
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return ""
	}
	source := string(b)
	if i := strings.Index(source, "./"); i >= 0 {
		return source[i:]
	}
	return source
}

// hasUnknownFields reports whether any decoded message in the tree carries schema-less fields.
func HasUnknownFields(m *compwire.Msg) bool {
	if m == nil {
		return false
	}
	if len(m.U) > 0 {
		return true
	}
	for _, vals := range m.V {
		for _, v := range vals {
			if sub, ok := v.(*compwire.Msg); ok && HasUnknownFields(sub) {
				return true
			}
		}
	}
	return false
}

// ---------- canonical assembly comparison (by names, ID-free) ----------

// enumIndexByName indexes one generation's enums by name. Duplicate
// enum names make the index unusable (ok=false): name-based pairing
// across generations would be ambiguous, so callers fall back.
func EnumIndexByName(gm GenMaps) (map[string]EnumInfo, bool) {
	out := map[string]EnumInfo{}
	for _, info := range gm.EnumByTID {
		if _, exists := out[info.Name]; exists {
			return nil, false
		}
		out[info.Name] = info
	}
	return out, true
}

// propNameIndex maps component property IDs to Comp.Prop names for one
// compiled generation, resolved per assembly file (comp names from that
// file's TypeMap, prop names from its CmpProps, joined via TypeComp).
// Used for the paired-walk pair gates and the field-17 space check.
func PropNameIndex(compiledDir string) map[uint64]string {
	out := map[uint64]string{}
	entries, err := os.ReadDir(compiledDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ExtFCCB) {
			continue
		}
		asm := compwire.DecodeMsg(compwire.UnwrapBlob(pathutil.ReadFileBytes(filepath.Join(compiledDir, e.Name()))), "Assembly")
		tt := compwire.MsgFirst(asm, assemblyFieldCustomTypeMap)
		if tt == nil {
			continue
		}
		props := map[uint64]string{}
		for _, pr := range compwire.MsgList(tt, typeTreeFieldCmpProps) {
			if id, ok := compwire.MsgVar(pr, typePropFieldID); ok {
				if nm := compwire.MsgStr(pr, typePropFieldName); nm != "" {
					props[id] = nm
				}
			}
		}
		compName := map[uint64]string{}
		tuple := map[uint64]bool{}
		for _, t := range compwire.MsgList(tt, typeTreeFieldTypeMap) {
			if id, ok := compwire.MsgVar(t, ugcTypeFieldID); ok {
				if tag, _ := compwire.MsgVar(t, 1); tag == compwire.UgcTypeDeclareTuple {
					tuple[id] = true
				}
				if nm := compwire.MsgStr(t, ugcTypeFieldName); nm != "" {
					compName[id] = nm
				}
			}
		}
		for _, c := range compwire.MsgList(tt, typeTreeFieldComponents) {
			cid, ok := compwire.MsgVar(c, typeCompFieldID)
			if !ok || tuple[cid] {
				continue
			}
			cn, exists := compName[cid]
			if !exists {
				cn = fmt.Sprintf("#%d", cid)
			}
			for _, pid := range msgPacked(c, typeCompFieldProps) {
				if pn, ok2 := props[pid]; ok2 {
					out[pid] = cn + "." + pn
				}
			}
		}
	}
	return out
}

// eventIndexByID maps custom event definition IDs to names for one
// compiled generation (from contract assemblies).
func EventIndexByID(compiledDir string) map[uint64]string {
	out := map[uint64]string{}
	entries, err := os.ReadDir(compiledDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ExtFCCB) {
			continue
		}
		asm := compwire.DecodeMsg(compwire.UnwrapBlob(pathutil.ReadFileBytes(filepath.Join(compiledDir, e.Name()))), "Assembly")
		for _, ev := range compwire.MsgList(asm, assemblyFieldCustomEventData) {
			if id, ok := compwire.MsgVar(ev, customEventFieldID); ok {
				out[id] = compwire.MsgStr(ev, customEventFieldName)
			}
		}
	}
	return out
}

// LoadManifest reads and JSON-decodes a ScriptManifest.json into a
// generic map (v1 serve.go helper, used by the HIT manifest gates).
func LoadManifest(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// Resource graph keys can be absent from the compiler TypeMap. Only
// empty EResKey declarations with a unique positive ID and name qualify.
func ResourceKeyIDs(dir string) map[uint64]string {
	var doc struct {
		FileSpaces []struct {
			Path   string
			Symbol struct {
				Enums []struct {
					Name  string
					ID    int64
					Items []json.RawMessage
				}
			}
		}
	}
	if json.Unmarshal(pathutil.ReadFileBytes(filepath.Join(dir, EditorGenSymbolName)), &doc) != nil {
		return nil
	}
	ids := map[uint64]string{}
	names := map[string]int{}
	counts := map[uint64]int{}
	for _, fs := range doc.FileSpaces {
		for _, e := range fs.Symbol.Enums {
			if e.ID <= 0 {
				continue
			}
			id := uint64(e.ID)
			counts[id]++
			names[e.Name]++
			if fs.Path == "EditorGenLib.fcc" && strings.HasPrefix(e.Name, "EResKey") && len(e.Name) > len("EResKey") && e.Items != nil && len(e.Items) == 0 {
				ids[id] = e.Name
			}
		}
	}
	for id, name := range ids {
		if counts[id] != 1 || names[name] != 1 {
			delete(ids, id)
		}
	}
	return ids
}
