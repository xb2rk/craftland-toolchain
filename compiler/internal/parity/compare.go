package parity

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"craftland/compiler/internal/assembly"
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

// DiffKind classifies one canonical difference (Phase 10
// tour T11 level C: typed diffs replace the former parallel
// []string fields; the accessor methods below reproduce
// those exact strings for existing consumers).
type DiffKind string

const (
	DiffAssembly         DiffKind = "assembly"
	DiffGraph            DiffKind = "graph"
	DiffManifest         DiffKind = "manifest"
	DiffMissingStock     DiffKind = "missing-stock"
	DiffMissingCandidate DiffKind = "missing-candidate"
)

// Diff is one canonical difference: File is the inventory key
// (or missing side's file name), Detail is the human-readable
// remainder (empty for missing-side entries).
type Diff struct {
	Kind   DiffKind
	File   string
	Detail string
}

// Report is the canonical parity verdict across file
// inventory, assemblies, graphs and manifest rows.
type Report struct {
	StockFiles     int
	CandidateFiles int
	Diffs          []Diff
	// Conflicts lists witness/bind disagreements that kept a
	// name unbound on either side (D7): canonical equality is
	// only an isomorphism verdict when bindings are consistent
	// bijections, so Equal requires symmetric conflicts.
	// Entries are prefixed with the side ("stock:" /
	// "candidate:").
	Conflicts []string
}

// diffStrings renders one kind's diffs in the former
// []string shape ("file: detail", or the bare file name for
// missing-side entries), sorted for determinism.
func (r Report) diffStrings(kind DiffKind) []string {
	var out []string
	for _, d := range r.Diffs {
		if d.Kind != kind {
			continue
		}
		if d.Detail == "" {
			out = append(out, d.File)
		} else {
			out = append(out, d.File+": "+d.Detail)
		}
	}
	sort.Strings(out)
	return out
}

// MissingStock lists candidate files with no stock counterpart.
func (r Report) MissingStock() []string { return r.diffStrings(DiffMissingStock) }

// MissingCandidate lists stock files with no candidate counterpart.
func (r Report) MissingCandidate() []string { return r.diffStrings(DiffMissingCandidate) }

// AssemblyDiffs lists canonical assembly differences.
func (r Report) AssemblyDiffs() []string { return r.diffStrings(DiffAssembly) }

// GraphDiffs lists canonical graph differences.
func (r Report) GraphDiffs() []string { return r.diffStrings(DiffGraph) }

// ManifestDiffs lists canonical manifest differences.
func (r Report) ManifestDiffs() []string { return r.diffStrings(DiffManifest) }

func (r Report) TotalDiff() int {
	return len(r.Diffs)
}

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
		{"missingStock", r.MissingStock()}, {"missingCandidate", r.MissingCandidate()},
		{"assemblies", r.AssemblyDiffs()}, {"graphs", r.GraphDiffs()}, {"manifest", r.ManifestDiffs()},
		{"conflicts", r.Conflicts},
	} {
		items := kv[1].([]string)
		if len(items) > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d %v", kv[0], len(items), items))
		}
	}
	return fmt.Sprintf("diff (stock=%d candidate=%d files): %s", r.StockFiles, r.CandidateFiles, strings.Join(parts, "; "))
}

const manifestName = "ScriptManifest.json"

// inventoryKey pairs files across sides: graphs by manifest
// display path, assemblies by OriginalScriptPath, the rest
// by name. Blob names themselves embed absolute paths (stock
// temp dirs) and must never be compared directly.
func inventoryKey(name string, db decodedBundle) string {
	if name == manifestName {
		return name
	}
	if strings.HasSuffix(name, ".fccb") {
		if m := db.assemblies[name]; m != nil {
			if p := m.GetString(wire.Assembly_OriginalScriptPath); p != "" {
				return "asm:" + normalizePath(p)
			}
		}
		// Library assemblies absent from the graph inventory
		// keep their file name (stable across sides when the
		// editor prefix matches; reported, not hidden).
		return "asmfile:" + name
	}
	if db.manifest != nil {
		if p, ok := db.manifest.GraphID2Path[name]; ok {
			return "graph:" + normalizePath(p)
		}
	}
	return "file:" + name
}

// loadManifest decodes ScriptManifest.json into the assembly
// schema type (single manifest owner, Phase 10 tour T10/T11).
func loadManifest(files map[string][]byte) *assembly.ScriptManifest {
	data, ok := files[manifestName]
	if !ok {
		return nil
	}
	var man assembly.ScriptManifest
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
	stockDB, candDB := decodeBundle(stock), decodeBundle(candidate)
	stockMan, candMan := stockDB.manifest, candDB.manifest
	stockB, stockConf := bindingsOf(stockDB, ed, oracle...)
	candB, candConf := bindingsOf(candDB, ed, oracle...)
	for _, c := range stockConf {
		rep.Conflicts = append(rep.Conflicts, "stock: "+c)
	}
	for _, c := range candConf {
		rep.Conflicts = append(rep.Conflicts, "candidate: "+c)
	}

	stockInv := map[string]string{}
	for _, name := range stockDB.names {
		stockInv[inventoryKey(name, stockDB)] = name
	}
	candInv := map[string]string{}
	for _, name := range candDB.names {
		candInv[inventoryKey(name, candDB)] = name
	}
	for key, name := range stockInv {
		if _, ok := candInv[key]; !ok {
			rep.Diffs = append(rep.Diffs, Diff{Kind: DiffMissingCandidate, File: name})
		}
	}
	for key, name := range candInv {
		if _, ok := stockInv[key]; !ok {
			rep.Diffs = append(rep.Diffs, Diff{Kind: DiffMissingStock, File: name})
		}
	}

	for key, sName := range stockInv {
		cName, ok := candInv[key]
		if !ok || key == manifestName {
			continue
		}
		isAsm := strings.HasSuffix(sName, ".fccb")
		kind := DiffGraph
		var sm, cm *wire.Msg
		if isAsm {
			kind = DiffAssembly
			sm, cm = stockDB.assemblies[sName], candDB.assemblies[cName]
		} else if !strings.HasPrefix(key, "graph:") {
			continue
		} else {
			sm, cm = stockDB.graphs[sName], candDB.graphs[cName]
		}
		if sm == nil || cm == nil {
			rep.Diffs = append(rep.Diffs, Diff{Kind: kind, File: key, Detail: fmt.Sprintf("undecodable blob (stock=%v candidate=%v)", sm != nil, cm != nil)})
			continue
		}
		sText, cText := CanonicalMsg(sm, stockB), CanonicalMsg(cm, candB)
		if sText != cText {
			rep.Diffs = append(rep.Diffs, Diff{Kind: kind, File: key, Detail: firstDiff(sText, cText)})
		}
	}
	for _, md := range compareManifests(stockMan, candMan, stockB, candB) {
		k, detail, _ := strings.Cut(md, ": ")
		rep.Diffs = append(rep.Diffs, Diff{Kind: DiffManifest, File: k, Detail: detail})
	}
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
