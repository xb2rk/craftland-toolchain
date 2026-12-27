package parity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/wire"
)

// Bundle is one side's output tree: file name -> envelope-wrapped
// blob bytes (ScriptManifest.json is plain JSON). File names are
// ID-derived and differ between stock and candidate; alignment is by
// logical path through each side's own manifest.
type Bundle map[string][]byte

// FileDiff is one logical file whose canonical forms differ (or that
// exists on only one side). Detail carries a bounded context snippet
// around the first difference for harness failure messages.
type FileDiff struct {
	File   string
	Detail string
}

// manifestMirror mirrors emit.Manifest's JSON contract without
// importing emit (DAG: parity must not depend on production emit).
type manifestMirror struct {
	ScriptDepend map[string]struct {
		Scripts          []string                   `json:"Scripts"`
		ComponentItems   json.RawMessage            `json:"ComponentItems"`
		PartialPropItems map[string]json.RawMessage `json:"PartialPropItems"`
		EnumItems        json.RawMessage            `json:"EnumItems"`
		EventItems       json.RawMessage            `json:"EventItems"`
	} `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string]json.RawMessage `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type logicalFile struct {
	schema    string
	inner     []byte
	decodeErr error
}

type bundleSide struct {
	files       map[string]logicalFile
	manifest    *manifestMirror
	manifestErr string
	canon       *canonicalizer
}

func logicalFiles(b Bundle, lookup *dialect.Lookup) (*bundleSide, error) {
	side := &bundleSide{
		files: map[string]logicalFile{},
		canon: &canonicalizer{lookup: lookup, rel: newRelabeler(lookup)},
	}
	if data, ok := b["ScriptManifest.json"]; ok {
		var m manifestMirror
		if err := json.Unmarshal(data, &m); err != nil {
			side.manifestErr = err.Error()
		} else {
			side.manifest = &m
		}
	}
	envelopeNo := lookup.ABI().GraphEnvelopeNo
	suffix := lookup.ABI().FCCBSuffix
	for name, data := range b {
		if name == "ScriptManifest.json" {
			continue
		}
		base := name
		if i := strings.LastIndex(base, "/"); i >= 0 {
			base = base[i+1:]
		}
		inner, err := wire.UnwrapBlob(data, envelopeNo)
		lf := logicalFile{inner: inner, decodeErr: err}
		key := ""
		// Assembly files are recognized by content (OriginalScriptPath
		// naming a header), not only by the candidate's .fccb suffix:
		// stock writes assemblies under ID-derived names too.
		isAssembly := suffix != "" && strings.HasSuffix(base, suffix)
		if !isAssembly && err == nil {
			if p := assemblyPath(inner); strings.HasSuffix(p, ".fcc") || strings.HasSuffix(p, ".fcgt") {
				isAssembly = true
			}
		}
		if isAssembly {
			lf.schema = "Assembly"
			if p := assemblyPath(inner); p != "" && err == nil {
				key = "asm:" + normPath(p)
			} else {
				key = "asm:file:" + base
			}
		} else {
			lf.schema = "Graph"
			if side.manifest != nil {
				if p, ok := side.manifest.GraphID2Path[base]; ok {
					key = normPath(p)
				}
			}
			if key == "" {
				key = "file:" + base
			}
		}
		for existing := key; ; {
			if _, taken := side.files[existing]; !taken {
				key = existing
				break
			}
			existing += "#" + base
		}
		side.files[key] = lf
	}
	return side, nil
}

func assemblyPath(inner []byte) string {
	fields, err := wire.Decode(inner)
	if err != nil {
		return ""
	}
	for _, f := range fields {
		if f.No == 5 && f.Wire == wire.WireLen {
			return string(f.Bytes)
		}
	}
	return ""
}

// CompareBundles canonicalizes both bundles and reports every
// logical file whose canonical forms differ, sorted by logical path.
// A nil error with zero diffs means canonical parity.
func CompareBundles(stock, cand Bundle, lookup *dialect.Lookup) ([]FileDiff, error) {
	if lookup == nil {
		return nil, fmt.Errorf("parity: nil dialect lookup")
	}
	sSide, err := logicalFiles(stock, lookup)
	if err != nil {
		return nil, err
	}
	cSide, err := logicalFiles(cand, lookup)
	if err != nil {
		return nil, err
	}
	keySet := map[string]bool{}
	for k := range sSide.files {
		keySet[k] = true
	}
	for k := range cSide.files {
		keySet[k] = true
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	// Assemblies first: their UgcType/CustomEvent declarations carry
	// names that register name-hints before graph traversals consume
	// the same IDs in packed lists.
	sort.Slice(keys, func(i, j int) bool {
		ai, aj := strings.HasPrefix(keys[i], "asm:"), strings.HasPrefix(keys[j], "asm:")
		if ai != aj {
			return ai
		}
		return keys[i] < keys[j]
	})

	var diffs []FileDiff
	for _, key := range keys {
		sf, sok := sSide.files[key]
		cf, cok := cSide.files[key]
		if !sok {
			diffs = append(diffs, FileDiff{File: key, Detail: "missing from stock bundle"})
			continue
		}
		if !cok {
			diffs = append(diffs, FileDiff{File: key, Detail: "missing from candidate bundle"})
			continue
		}
		sRender := renderSide(sSide, sf)
		cRender := renderSide(cSide, cf)
		if sRender != cRender {
			diffs = append(diffs, FileDiff{File: key, Detail: diffSnippet(sRender, cRender)})
		}
	}
	sMan := sSide.manifestRender()
	cMan := cSide.manifestRender()
	if sMan != cMan {
		diffs = append(diffs, FileDiff{File: "ScriptManifest.json", Detail: diffSnippet(sMan, cMan)})
	}
	sort.Slice(diffs, func(i, j int) bool { return diffs[i].File < diffs[j].File })
	return diffs, nil
}

func renderSide(side *bundleSide, lf logicalFile) string {
	if lf.decodeErr != nil {
		return "decode-error: " + lf.decodeErr.Error()
	}
	rendered, err := side.canon.message(lf.inner, lf.schema, 0)
	if err != nil {
		return "canonical-error: " + err.Error()
	}
	return rendered
}

func (s *bundleSide) manifestRender() string {
	if s.manifestErr != "" {
		return "manifest-unparsable: " + s.manifestErr
	}
	if s.manifest == nil {
		return "<absent>"
	}
	return normalizeManifest(s.manifest, s.canon.rel)
}

func normalizeManifest(m *manifestMirror, rel *relabeler) string {
	var b strings.Builder
	graphPath := func(id string) string {
		if p, ok := m.GraphID2Path[id]; ok {
			return normPath(p)
		}
		// ScriptDepend targets include headers, which are not keys
		// of GraphID2Path; decode the embedded path from the ID.
		if n := normGraphID(id); n != id {
			return strings.TrimPrefix(n, "gid:")
		}
		return "raw:" + id
	}
	var paths []string
	for _, p := range m.GraphID2Path {
		paths = append(paths, normPath(p))
	}
	sort.Strings(paths)
	fmt.Fprintf(&b, "paths=[%s];", strings.Join(paths, ","))

	modules := append([]string(nil), m.ModuleDepend...)
	sort.Strings(modules)
	fmt.Fprintf(&b, "modules=[%s];", strings.Join(modules, ","))

	sdKeys := make([]string, 0, len(m.ScriptDepend))
	for id := range m.ScriptDepend {
		sdKeys = append(sdKeys, id)
	}
	sort.Slice(sdKeys, func(i, j int) bool { return graphPath(sdKeys[i]) < graphPath(sdKeys[j]) })
	b.WriteString("sd=[")
	for i, id := range sdKeys {
		if i > 0 {
			b.WriteString("|")
		}
		row := m.ScriptDepend[id]
		scripts := make([]string, len(row.Scripts))
		for j, s := range row.Scripts {
			scripts[j] = graphPath(s)
		}
		partialKeys := make([]string, 0, len(row.PartialPropItems))
		for k := range row.PartialPropItems {
			partialKeys = append(partialKeys, k)
		}
		sort.Strings(partialKeys)
		var partial []string
		for _, k := range partialKeys {
			key := k
			if n, err := strconv.ParseUint(k, 10, 64); err == nil {
				key = rel.id(dialect.IDSpaceProp, n)
			}
			partial = append(partial, key+"="+relabelItems(row.PartialPropItems[k], dialect.IDSpaceProp, rel))
		}
		fmt.Fprintf(&b, "%s=(%s;%s;%s;%s;%s)", graphPath(id), strings.Join(scripts, ","),
			relabelItems(row.ComponentItems, dialect.IDSpaceType, rel),
			relabelItems(row.EnumItems, dialect.IDSpaceType, rel),
			relabelItems(row.EventItems, dialect.IDSpaceEvent, rel),
			strings.Join(partial, ","))
	}
	b.WriteString("];")

	feKeys := make([]string, 0, len(m.ForceExportScripts))
	for id := range m.ForceExportScripts {
		feKeys = append(feKeys, id)
	}
	sort.Slice(feKeys, func(i, j int) bool { return graphPath(feKeys[i]) < graphPath(feKeys[j]) })
	b.WriteString("fe=[")
	for i, id := range feKeys {
		if i > 0 {
			b.WriteString("|")
		}
		fmt.Fprintf(&b, "%s=%s", graphPath(id), compactJSON(m.ForceExportScripts[id]))
	}
	b.WriteString("];")

	eeKeys := make([]string, 0, len(m.ElementEnumValueIDs))
	for k := range m.ElementEnumValueIDs {
		eeKeys = append(eeKeys, k)
	}
	sort.Slice(eeKeys, func(i, j int) bool {
		ni, ei := strconv.ParseUint(eeKeys[i], 10, 64)
		nj, ej := strconv.ParseUint(eeKeys[j], 10, 64)
		if ei == nil && ej == nil {
			return ni < nj
		}
		return eeKeys[i] < eeKeys[j]
	})
	b.WriteString("ee=[")
	for i, k := range eeKeys {
		if i > 0 {
			b.WriteString("|")
		}
		key := k
		if n, err := strconv.ParseUint(k, 10, 64); err == nil {
			key = rel.id(dialect.IDSpaceType, n)
		}
		fmt.Fprintf(&b, "%s=%s", key, compactJSON(m.ElementEnumValueIDs[k]))
	}
	b.WriteString("]")
	return b.String()
}

func relabelItems(raw json.RawMessage, space dialect.IDSpace, rel *relabeler) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "null"
	}
	var ids []uint64
	if err := json.Unmarshal(raw, &ids); err != nil {
		return compactJSON(raw)
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = rel.id(space, id)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func compactJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	return buf.String()
}

func diffSnippet(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	lo := i - 40
	if lo < 0 {
		lo = 0
	}
	hiA, hiB := i+100, i+100
	if hiA > len(a) {
		hiA = len(a)
	}
	if hiB > len(b) {
		hiB = len(b)
	}
	return fmt.Sprintf("first diff at %d: stock=%q cand=%q", i, a[lo:hiA], b[lo:hiB])
}
