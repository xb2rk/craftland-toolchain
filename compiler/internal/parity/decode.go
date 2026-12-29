package parity

import (
	"sort"
	"strings"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/wire"
)

// decodedBundle is one side's blobs decoded exactly once
// (Phase 10 tour T11, level C): assemblies and inventory
// graphs are decoded up front and shared by the binder, the
// witness passes and the comparator, instead of every pass
// re-decoding the same files. Undecodable blobs are absent
// from the maps (callers treat absence exactly as they treated
// a nil decode). Iteration helpers return sorted names so
// binding order is deterministic and identical to the
// previous per-pass sorted walks.
type decodedBundle struct {
	names      []string // every file name, sorted
	assemblies map[string]*wire.Msg
	graphs     map[string]*wire.Msg
	manifest   *assembly.ScriptManifest
}

func decodeBundle(files map[string][]byte) decodedBundle {
	db := decodedBundle{
		assemblies: map[string]*wire.Msg{},
		graphs:     map[string]*wire.Msg{},
		manifest:   loadManifest(files),
	}
	for name := range files {
		db.names = append(db.names, name)
	}
	sort.Strings(db.names)
	for _, name := range db.names {
		if strings.HasSuffix(name, ".fccb") {
			if m := wire.DecodeBlob(files[name], wire.MsgAssembly); m != nil {
				db.assemblies[name] = m
			}
			continue
		}
		if db.manifest != nil && db.manifest.GraphID2Path[name] != "" {
			if m := wire.DecodeBlob(files[name], wire.MsgGraph); m != nil {
				db.graphs[name] = m
			}
		}
	}
	return db
}

// sortedAssemblyNames lists .fccb names in sorted order.
func (db decodedBundle) sortedAssemblyNames() []string {
	var out []string
	for _, name := range db.names {
		if strings.HasSuffix(name, ".fccb") {
			out = append(out, name)
		}
	}
	return out
}

// sortedGraphNames lists inventory graph blob names in sorted
// order (the subset the witness passes walk).
func (db decodedBundle) sortedGraphNames() []string {
	if db.manifest == nil {
		return nil
	}
	var out []string
	for _, name := range db.names {
		if db.manifest.GraphID2Path[name] != "" {
			out = append(out, name)
		}
	}
	return out
}
