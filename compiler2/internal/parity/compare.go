// Package parity compares a candidate bundle (compiler2 emitter
// output) against a stock compiler output directory at the
// canonical level: names, owners and structure — never raw bytes,
// because stock numeric IDs are nondeterministic across runs while
// ours are deterministic. Two bundles are equal when every
// canonical model below matches.
//
// The comparison is deliberately shallow in V4.0 (file sets,
// manifest path structure, assembly declarations by name, graph
// names/functions/variables). Operand-level numeric comparison
// deepens with each emit increment (V4.2+), where ID spaces are
// resolved to names through each side's own assembly tables.
package parity

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"craftland/compiler2/internal/compwire"
)

// Request is one comparison.
type Request struct {
	StockDir  string
	Candidate map[string][]byte
	Codec     *compwire.Codec
}

// Report is the comparison outcome. Diffs are human-readable,
// capped by the compare itself to keep output bounded.
type Report struct {
	Missing []string
	Extra   []string
	Diffs   []string
}

// Equal reports canonical equality.
func (r Report) Equal() bool {
	return len(r.Missing) == 0 && len(r.Extra) == 0 && len(r.Diffs) == 0
}

// Summary renders a one-line verdict.
func (r Report) Summary() string {
	if r.Equal() {
		return "parity: equal"
	}
	return fmt.Sprintf("parity: missing=%v extra=%v diffs=%d (first: %s)",
		r.Missing, r.Extra, len(r.Diffs), firstOr(r.Diffs, ""))
}

func firstOr(ss []string, fallback string) string {
	if len(ss) == 0 {
		return fallback
	}
	return ss[0]
}

const maxDiffs = 200

func (r *Report) addDiff(format string, args ...any) {
	if len(r.Diffs) >= maxDiffs {
		return
	}
	r.Diffs = append(r.Diffs, fmt.Sprintf(format, args...))
}

// Compare runs the canonical comparison.
func Compare(req Request) (Report, error) {
	if req.Codec == nil {
		return Report{}, fmt.Errorf("parity: codec is required")
	}
	stock, err := readDir(req.StockDir)
	if err != nil {
		return Report{}, err
	}
	cand := req.Candidate
	if cand == nil {
		cand = map[string][]byte{}
	}
	var rep Report
	for name := range stock {
		if _, ok := cand[name]; !ok {
			rep.Missing = append(rep.Missing, name)
		}
	}
	for name := range cand {
		if _, ok := stock[name]; !ok {
			rep.Extra = append(rep.Extra, name)
		}
	}
	sort.Strings(rep.Missing)
	sort.Strings(rep.Extra)

	common := []string{}
	for name := range stock {
		if _, ok := cand[name]; ok {
			common = append(common, name)
		}
	}
	sort.Strings(common)

	compareManifest(&rep, stock, cand)
	compareAssemblies(&rep, common, stock, cand, req.Codec)
	compareGraphs(&rep, common, stock, cand, req.Codec)
	return rep, nil
}

func readDir(dir string) (map[string][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("parity: read stock dir: %w", err)
	}
	out := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out[e.Name()] = data
	}
	return out, nil
}

// --- manifest ---

type manifestDoc struct {
	ScriptDepend        map[string]manifestRow     `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type manifestRow struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   []uint64            `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        []uint64            `json:"EnumItems"`
	EventItems       []uint64            `json:"EventItems"`
}

func parseManifest(data []byte) (manifestDoc, error) {
	var m manifestDoc
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	return m, nil
}

func compareManifest(rep *Report, stock, cand map[string][]byte) {
	sd, sok := stock["ScriptManifest.json"]
	cd, cok := cand["ScriptManifest.json"]
	if !sok || !cok {
		return // missing/extra already reported by file-set compare
	}
	sm, err := parseManifest(sd)
	if err != nil {
		rep.addDiff("stock manifest unparseable: %v", err)
		return
	}
	cm, err := parseManifest(cd)
	if err != nil {
		rep.addDiff("candidate manifest unparseable: %v", err)
		return
	}
	// Graph inventory by display path (IDs differ across emitters).
	if d := setDiff(sortedValues(sm.GraphID2Path), sortedValues(cm.GraphID2Path)); len(d) > 0 {
		rep.addDiff("manifest GraphID2Path differs: %v", d)
	}
	if d := setDiff(sortedCopy(sm.ModuleDepend), sortedCopy(cm.ModuleDepend)); len(d) > 0 {
		rep.addDiff("manifest ModuleDepend differs: %v", d)
	}
	// ScriptDepend keyed by graph path, Scripts translated to paths.
	sRows := translateRows(sm)
	cRows := translateRows(cm)
	for path, srow := range sRows {
		crow, ok := cRows[path]
		if !ok {
			rep.addDiff("manifest ScriptDepend missing graph %s", path)
			continue
		}
		if d := setDiff(srow.Scripts, crow.Scripts); len(d) > 0 {
			rep.addDiff("manifest Scripts for %s differs: %v", path, d)
		}
		if d := numSetDiff(srow.ComponentItems, crow.ComponentItems); len(d) > 0 {
			rep.addDiff("manifest ComponentItems for %s differs: %v", path, d)
		}
	}
	for path := range cRows {
		if _, ok := sRows[path]; !ok {
			rep.addDiff("manifest ScriptDepend extra graph %s", path)
		}
	}
}

func translateRows(m manifestDoc) map[string]manifestRow {
	out := make(map[string]manifestRow, len(m.ScriptDepend))
	for gid, row := range m.ScriptDepend {
		path := m.GraphID2Path[gid]
		if path == "" {
			path = "#" + gid
		}
		scripts := make([]string, len(row.Scripts))
		for i, sid := range row.Scripts {
			if p, ok := m.GraphID2Path[sid]; ok {
				scripts[i] = p
			} else {
				scripts[i] = "#" + sid
			}
		}
		sort.Strings(scripts)
		row.Scripts = scripts
		out[path] = row
	}
	return out
}

func sortedValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

// setDiff returns the symmetric difference of two sorted string sets.
func setDiff(a, b []string) []string {
	setA := make(map[string]bool, len(a))
	for _, s := range a {
		setA[s] = true
	}
	setB := make(map[string]bool, len(b))
	for _, s := range b {
		setB[s] = true
	}
	var out []string
	for s := range setA {
		if !setB[s] {
			out = append(out, "-"+s)
		}
	}
	for s := range setB {
		if !setA[s] {
			out = append(out, "+"+s)
		}
	}
	sort.Strings(out)
	return out
}

func numSetDiff(a, b []uint64) []uint64 {
	setA := map[uint64]bool{}
	for _, v := range a {
		setA[v] = true
	}
	setB := map[uint64]bool{}
	for _, v := range b {
		setB[v] = true
	}
	var out []uint64
	for v := range setA {
		if !setB[v] {
			out = append(out, v)
		}
	}
	for v := range setB {
		if !setA[v] {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
