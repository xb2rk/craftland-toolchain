package parity

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// UnknownFields reports every decoded message field the wire
// schemas do not claim, per bundle file (Phase 8R Inc10
// schema gate): stock outputs are the schema truth, so a
// non-empty result means wire/schema.go is missing a field
// stock emits — schema drift to fix in wire, not a semantic
// diff to log. Files are classified by manifest inventory
// (graphs) and the .fccb suffix (assemblies); anything else
// (the manifest itself) is skipped.
func UnknownFields(files map[string][]byte) []string {
	man := loadManifest(files)
	var gaps []string
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var walk func(file string, m *wire.Msg)
	walk = func(file string, m *wire.Msg) {
		if m == nil {
			return
		}
		for _, u := range m.U {
			gaps = append(gaps, fmt.Sprintf("%s: %s unknown field %d wire %d (%d bytes)", file, m.Kind, u.Num, u.Wire, len(u.Data)))
		}
		for _, vals := range m.V {
			for _, v := range vals {
				if mv, ok := v.(wire.MessageValue); ok {
					walk(file, mv.Msg)
				}
			}
		}
	}
	for _, name := range names {
		if name == manifestName {
			continue
		}
		kind := wire.MsgGraph
		if strings.HasSuffix(name, ".fccb") {
			kind = wire.MsgAssembly
		} else if man == nil || man.GraphID2Path[name] == "" {
			continue
		}
		m := wire.DecodeBlob(files[name], kind)
		if m == nil {
			gaps = append(gaps, fmt.Sprintf("%s: undecodable %s blob", name, kind))
			continue
		}
		walk(name, m)
	}
	sort.Strings(gaps)
	return gaps
}

// Report is the canonical parity verdict across file
// inventory, assemblies, graphs and manifest rows.
type Report struct {
	StockFiles       int
	CandidateFiles   int
	MissingStock     []string
	MissingCandidate []string
	AssemblyDiffs    []string
	GraphDiffs       []string
	ManifestDiffs    []string
	// Conflicts lists witness/bind disagreements that kept a
	// name unbound on either side (D7): canonical equality is
	// only an isomorphism verdict when bindings are consistent
	// bijections, so Equal requires zero conflicts. Entries are
	// prefixed with the side ("stock:" / "candidate:").
	Conflicts []string
}

func (r Report) TotalDiff() int {
	return len(r.MissingStock) + len(r.MissingCandidate) + len(r.AssemblyDiffs) + len(r.GraphDiffs) + len(r.ManifestDiffs)
}

// Equal is the isomorphism verdict (D7): canonical renderings
// match AND both sides' binding conflicts agree (symmetric
// conflicts leave both sides equally unbound, so the raw
// renderings still compare meaningfully; a one-sided conflict
// means the sides bound evidence differently and no
// isomorphism is claimed). Raw diff counts alone never pass.
// Equal is the isomorphism verdict (D7): canonical renderings
// match AND both sides' binding conflicts agree (symmetric
// conflicts leave both sides equally unbound, so the raw
// renderings still compare meaningfully; a one-sided conflict
// means the sides bound evidence differently and no
// isomorphism is claimed). Raw diff counts alone never pass.
func (r Report) Equal() bool {
	if r.TotalDiff() != 0 {
		return false
	}
	var stock, cand []string
	for _, c := range r.Conflicts {
		switch {
		case strings.HasPrefix(c, "stock: "):
			stock = append(stock, strings.TrimPrefix(c, "stock: "))
		case strings.HasPrefix(c, "candidate: "):
			cand = append(cand, strings.TrimPrefix(c, "candidate: "))
		default:
			return false
		}
	}
	sort.Strings(stock)
	sort.Strings(cand)
	if len(stock) != len(cand) {
		return false
	}
	for i := range stock {
		if stock[i] != cand[i] {
			return false
		}
	}
	return true
}
func (r Report) Summary() string {
	if r.Equal() {
		return fmt.Sprintf("equal (stock=%d candidate=%d files)", r.StockFiles, r.CandidateFiles)
	}
	var parts []string
	for _, kv := range [][2]any{
		{"missingStock", r.MissingStock}, {"missingCandidate", r.MissingCandidate},
		{"assemblies", r.AssemblyDiffs}, {"graphs", r.GraphDiffs}, {"manifest", r.ManifestDiffs},
		{"conflicts", r.Conflicts},
	} {
		items := kv[1].([]string)
		if len(items) > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d %v", kv[0], len(items), items))
		}
	}
	return fmt.Sprintf("diff (stock=%d candidate=%d files): %s", r.StockFiles, r.CandidateFiles, strings.Join(parts, "; "))
}

type manifestRow struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   []uint64            `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        []uint64            `json:"EnumItems"`
	EventItems       []uint64            `json:"EventItems"`
}
type manifestDoc struct {
	ScriptDepend        map[string]manifestRow     `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

const manifestName = "ScriptManifest.json"

// inventoryKey pairs files across sides: graphs by manifest
// display path, assemblies by OriginalScriptPath, the rest
// by name. Blob names themselves embed absolute paths (stock
// temp dirs) and must never be compared directly.
// inventoryKey pairs files across sides: graphs by manifest
// display path, assemblies by OriginalScriptPath, the rest
// by name. Blob names themselves embed absolute paths (stock
// temp dirs) and must never be compared directly.
func inventoryKey(name string, files map[string][]byte, man *manifestDoc) string {
	if name == manifestName {
		return name
	}
	if strings.HasSuffix(name, ".fccb") {
		if m := wire.DecodeBlob(files[name], wire.MsgAssembly); m != nil {
			if p := m.GetString(wire.Assembly_OriginalScriptPath); p != "" {
				return "asm:" + normalizePath(p)
			}
		}
		// Library assemblies absent from the graph inventory
		// keep their file name (stable across sides when the
		// editor prefix matches; reported, not hidden).
		return "asmfile:" + name
	}
	if man != nil {
		if p, ok := man.GraphID2Path[name]; ok {
			return "graph:" + normalizePath(p)
		}
	}
	return "file:" + name
}
func loadManifest(files map[string][]byte) *manifestDoc {
	data, ok := files[manifestName]
	if !ok {
		return nil
	}
	var man manifestDoc
	if err := json.Unmarshal(data, &man); err != nil {
		return nil
	}
	return &man
}

// Compare canonically compares a stock bundle against a
// candidate bundle. ed, when non-nil, extends both binding
// tables with editor registrations. oracle, when given,
// drives class-based derived return witness binding on both
// sides (Phase 8 D2); without it, derived return IDs fall
// back to ordinal naming.
// Compare canonically compares a stock bundle against a
// candidate bundle. ed, when non-nil, extends both binding
// tables with editor registrations. oracle, when given,
// drives class-based derived return witness binding on both
// sides (Phase 8 D2); without it, derived return IDs fall
// back to ordinal naming.
func Compare(stock, candidate map[string][]byte, ed *toolchain.EditorSnapshot, oracle ...ReturnClassOracle) Report {
	rep := Report{StockFiles: len(stock), CandidateFiles: len(candidate)}
	stockMan, candMan := loadManifest(stock), loadManifest(candidate)
	stockB, stockConf := BindingsOf(stock, ed, oracle...)
	candB, candConf := BindingsOf(candidate, ed, oracle...)
	for _, c := range stockConf {
		rep.Conflicts = append(rep.Conflicts, "stock: "+c)
	}
	for _, c := range candConf {
		rep.Conflicts = append(rep.Conflicts, "candidate: "+c)
	}

	stockInv := map[string]string{}
	for name := range stock {
		stockInv[inventoryKey(name, stock, stockMan)] = name
	}
	candInv := map[string]string{}
	for name := range candidate {
		candInv[inventoryKey(name, candidate, candMan)] = name
	}
	for key, name := range stockInv {
		if _, ok := candInv[key]; !ok {
			rep.MissingCandidate = append(rep.MissingCandidate, name)
		}
	}
	for key, name := range candInv {
		if _, ok := stockInv[key]; !ok {
			rep.MissingStock = append(rep.MissingStock, name)
		}
	}
	sort.Strings(rep.MissingStock)
	sort.Strings(rep.MissingCandidate)

	for key, sName := range stockInv {
		cName, ok := candInv[key]
		if !ok || key == manifestName {
			continue
		}
		isAsm := strings.HasSuffix(sName, ".fccb")
		kind := wire.MsgGraph
		diffs := &rep.GraphDiffs
		if isAsm {
			kind = wire.MsgAssembly
			diffs = &rep.AssemblyDiffs
		} else if key == manifestName || !strings.HasPrefix(key, "graph:") {
			continue
		}
		sm := wire.DecodeBlob(stock[sName], kind)
		cm := wire.DecodeBlob(candidate[cName], kind)
		if sm == nil || cm == nil {
			*diffs = append(*diffs, fmt.Sprintf("%s: undecodable blob (stock=%v candidate=%v)", key, sm != nil, cm != nil))
			continue
		}
		sText, cText := CanonicalMsg(sm, stockB), CanonicalMsg(cm, candB)
		if sText != cText {
			*diffs = append(*diffs, fmt.Sprintf("%s: %s", key, firstDiff(sText, cText)))
		}
	}
	sort.Strings(rep.AssemblyDiffs)
	sort.Strings(rep.GraphDiffs)

	rep.ManifestDiffs = compareManifests(stockMan, candMan, stockB, candB)
	return rep
}
func firstDiff(a, b string) string {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	win := func(s string) string {
		lo := max(0, i-40)
		hi := min(len(s), i+40)
		return s[lo:hi]
	}
	return fmt.Sprintf("stock %q vs candidate %q (at %d)", win(a), win(b), i)
}

// Fold classes in this comparator (D7 audit): [A2 spelling]
// the path/position folding in canonicalPathString below;
// [stock-nondet] Graph.Variables order in writeMsg;
// [binding] witness renaming in BindingsOf — the isomorphism
// itself, not a fold. No fold compensates for unstamped IDs
// anymore: D3/D4 stamps removed that need.
//
// canonicalPathString folds the path-bearing string fields
// onto their normalizePath keys: OriginalScriptPath carries
// the path verbatim, Graph.ID carries it base64 encoded
// (stock absolute vs candidate display spelling), and
// FuncCaller.ID / VarDef.ID carry position strings whose
// path prefix folds the same way. VarValue.StringValue
// carries declPos position strings in caller params and
// folds identically when it looks like a path position.
// Non-path IDs (fuzz/hermetic spellings) render unchanged.
