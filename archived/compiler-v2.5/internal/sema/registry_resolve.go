package sema

import (
	"sort"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/toolchain"
)

// Lookup returns the symbol with the given identity.
func (ix *Index) Lookup(id SymbolID) (*Symbol, bool) {
	s, ok := ix.symbols[id]
	return s, ok
}

// File returns registry file info by registry-local ID.
func (ix *Index) File(id contract.FileID) (*FileInfo, bool) {
	fi, ok := ix.byID[id]
	return fi, ok
}

// Files returns all indexed files in build order.
func (ix *Index) Files() []*FileInfo { return ix.files }

// ParsedByOrig returns the parsed AST for an original project file ID.
func (ix *Index) ParsedByOrig(id contract.FileID) (*ast.File, bool) {
	for _, f := range ix.files {
		if f.OrigID == id && f.Tier == TierProject {
			if f.Parsed == nil {
				return nil, false
			}
			return f.Parsed, true
		}
	}
	for _, f := range ix.files {
		if f.OrigID == id {
			if f.Parsed == nil {
				return nil, false
			}
			return f.Parsed, true
		}
	}
	return nil, false
}

// ProjectFileID returns the registry-local ID for a project file
// by its snapshot path.
func (ix *Index) ProjectFileID(p string) (contract.FileID, bool) {
	if fi, ok := ix.byPath[p]; ok {
		return fi.ID, true
	}
	return 0, false
}

// Digest is a deterministic digest of the index contents.
func (ix *Index) Digest() contract.Digest {
	var parts [][]byte
	for _, id := range ix.sortedIDs() {
		s := ix.symbols[id]
		parts = append(parts, []byte(id.String()))
		if s.HasWireID {
			parts = append(parts, idBytes(s.WireID))
		}
	}
	return contract.SumParts(parts...)
}

// Resolution is the outcome of a name resolution.
type Resolution struct {
	Symbol     *Symbol
	Candidates []SymbolID
	Ambiguous  bool
	Found      bool
}

func isTypeKind(k Kind) bool {
	switch k {
	// Graph names are types in FC (entity<GraphName>, typeof(Graph)).
	case KindType, KindEnum, KindAlias, KindTuple, KindComponent, KindGraph:
		return true
	}
	return false
}

// importByAlias returns the import of fileID whose effective
// qualifier (explicit alias, else imported name) matches alias.
func (ix *Index) importByAlias(fileID contract.FileID, alias string) (*ImportRef, bool) {
	info, ok := ix.File(fileID)
	if !ok || info == nil {
		return nil, false
	}
	for i := range info.Imports {
		imp := &info.Imports[i]
		effective := imp.Alias
		if effective == "" {
			effective = imp.ImportedName
		}
		if effective == alias {
			return imp, true
		}
	}
	return nil, false
}

// graphOfAlias resolves a name used as a graph (entity<Alias>,
// recv<Alias>.Member) to the unique graph symbol declared in the
// module the name imports. Import aliases name modules, not the
// graph inside them (`import "./Client_UIGuide.fcg" as GuideUI`;
// uses write `entity<GuideUI>`).
func (ix *Index) graphOfAlias(fileID contract.FileID, name string) (*Symbol, bool) {
	imp, ok := ix.importByAlias(fileID, name)
	if !ok || imp == nil {
		return nil, false
	}
	var found *Symbol
	for _, s := range ix.byModule[modKey{tier: imp.Tier, module: imp.Module}] {
		if s.ID.Kind == KindGraph {
			if found != nil && found.ID != s.ID {
				return nil, false // ambiguous: module declares 2+ graphs
			}
			found = s
		}
	}
	if found == nil {
		return nil, false
	}
	return found, true
}

// graphNamed returns the unique graph symbol with this name across
// all modules (fallback for entity<Graph> receivers when alias and
// visible resolution miss, e.g. chained call results).
func (ix *Index) graphNamed(name string) (*Symbol, bool) {
	var found *Symbol
	for _, s := range ix.byName[name] {
		if s.ID.Kind != KindGraph {
			continue
		}
		if found != nil && found.ID != s.ID {
			return nil, false
		}
		found = s
	}
	return found, found != nil
}

// ResolveType resolves a type-family name as seen from fileID.
// Unqualified: own module, then imported modules (ambiguous when
// two imports declare it), then the mirror prelude. Qualified:
// only the imported module named by the qualifier alias.
func (ix *Index) ResolveType(fileID contract.FileID, qualifier, name string) Resolution {
	return ix.resolve(fileID, qualifier, name, isTypeKind, true)
}

// ResolveCallable resolves a func/event name as seen from fileID
// with the same visibility rules as ResolveType.
func (ix *Index) ResolveCallable(fileID contract.FileID, qualifier, name string) Resolution {
	return ix.resolve(fileID, qualifier, name, func(k Kind) bool {
		return k == KindFunc || k == KindEvent
	}, true)
}

func (ix *Index) resolve(fileID contract.FileID, qualifier, name string, kindOK func(Kind) bool, unqualifiedFallback bool) Resolution {
	info, ok := ix.File(fileID)
	if !ok || info == nil {
		return Resolution{}
	}
	collect := func(tier Tier, module string) []*Symbol {
		var out []*Symbol
		for _, sym := range ix.byModuleName[modNameKey{tier: tier, module: module, name: name}] {
			if kindOK(sym.ID.Kind) {
				out = append(out, sym)
			}
		}
		return out // already in SymbolID order (buildIndexes insertion order)
	}
	if qualifier != "" {
		for _, imp := range info.Imports {
			// Effective qualifier: explicit alias, else the imported
			// name itself (`import EditorGenLib from "..."`).
			effective := imp.Alias
			if effective == "" {
				effective = imp.ImportedName
			}
			if effective == qualifier {
				cands := collect(imp.Tier, imp.Module)
				if len(cands) == 0 {
					return Resolution{}
				}
				if len(cands) > 1 {
					return Resolution{Candidates: idsOf(cands), Ambiguous: true}
				}
				return Resolution{Symbol: cands[0], Found: true}
			}
		}
		return Resolution{}
	}
	// Own module wins outright.
	if cands := collect(info.Tier, info.Module); len(cands) > 0 {
		if len(cands) > 1 {
			return Resolution{Candidates: idsOf(cands), Ambiguous: true}
		}
		return Resolution{Symbol: cands[0], Found: true}
	}
	// Imported modules by tier precedence (V1 External searches
	// origins in order Project -> Editor -> Builtin and stops at
	// the first origin with a unique visible declaration). Within
	// one tier, two distinct modules declaring the name is
	// ambiguous - except partial components, which are fragments
	// of one nominal type across libraries.
	for _, tier := range []Tier{TierProject, TierEditor, TierLib} {
		var found []*Symbol
		foundModules := map[string]bool{}
		seenSym := map[SymbolID]bool{}
		for _, imp := range info.Imports {
			if imp.Tier != tier {
				continue
			}
			for _, sym := range collect(imp.Tier, imp.Module) {
				// The same module imported twice (lib-form plus
				// part-form) must not double-count its symbols.
				if seenSym[sym.ID] {
					continue
				}
				seenSym[sym.ID] = true
				// Owner-qualified members (graph funcs/fields of
				// other files) are never bare-visible across
				// modules; they are reached through their
				// graph/module qualifier.
				if sym.ID.Owner != "" {
					continue
				}
				found = append(found, sym)
				foundModules[imp.Module] = true
			}
		}
		if len(found) == 0 {
			continue
		}
		if len(foundModules) > 1 {
			allComponents := true
			for _, sym := range found {
				if sym.ID.Kind != KindComponent {
					allComponents = false
					break
				}
			}
			if allComponents {
				sort.Slice(found, func(i, j int) bool { return found[i].ID.String() < found[j].ID.String() })
				return Resolution{Symbol: found[0], Found: true}
			}
			return Resolution{Candidates: idsOf(found), Ambiguous: true}
		}
		if len(found) == 1 {
			return Resolution{Symbol: found[0], Found: true}
		}
		return Resolution{Candidates: idsOf(found), Ambiguous: true}
	}
	if unqualifiedFallback {
		// EditorGen ambient tier: editor symbols are visible
		// unqualified across editor modules (V1 ambient editor
		// scope; generated editor headers form one namespace).
		var ecands []*Symbol
		for _, sym := range ix.byName[name] {
			if sym.ID.Tier == TierEditor && kindOK(sym.ID.Kind) {
				ecands = append(ecands, sym)
			}
		}
		if len(ecands) == 1 {
			return Resolution{Symbol: ecands[0], Found: true}
		}
		if len(ecands) > 1 {
			sort.Slice(ecands, func(i, j int) bool { return ecands[i].ID.String() < ecands[j].ID.String() })
			// Same-name editor symbols across generated files are
			// one ambient namespace; prefer the first deterministically
			// rather than reporting ambiguity on stock-valid code.
			return Resolution{Symbol: ecands[0], Found: true}
		}
		// Mirror prelude (builtin types/apis available unqualified).
		var mcands []*Symbol
		for _, sym := range ix.byName[name] {
			if sym.ID.Tier == TierMirror && kindOK(sym.ID.Kind) {
				mcands = append(mcands, sym)
			}
		}
		if len(mcands) == 1 {
			return Resolution{Symbol: mcands[0], Found: true}
		}
		if len(mcands) > 1 {
			sort.Slice(mcands, func(i, j int) bool { return mcands[i].ID.String() < mcands[j].ID.String() })
			// Canonical mirror entry is the TypesByName winner
			// when available; callables without signatures are
			// accepted unchecked by the checker, so picking the
			// canonical/first candidate avoids false ambiguity
			// on stock-valid code (e.g. bare ToString()).
			if ix.mirror != nil {
				if wantID, ok := ix.mirror.TypesByName[name]; ok {
					for _, sym := range mcands {
						if sym.HasWireID && sym.WireID == wantID {
							return Resolution{Symbol: sym, Found: true}
						}
					}
				}
			}
			return Resolution{Symbol: mcands[0], Found: true}
		}
		// Project graph ambient fallback: graph names are types
		// (entity<Graph>, typeof(Graph)) visible project-wide in
		// stock code (e.g. HasScript(e, PlantEntity)).
		if kindOK(KindGraph) {
			var gcands []*Symbol
			for _, sym := range ix.byName[name] {
				if sym.ID.Tier == TierProject && sym.ID.Kind == KindGraph {
					gcands = append(gcands, sym)
				}
			}
			if len(gcands) > 0 {
				sort.Slice(gcands, func(i, j int) bool { return gcands[i].ID.String() < gcands[j].ID.String() })
				return Resolution{Symbol: gcands[0], Found: true}
			}
		}
	}
	return Resolution{}
}

func idsOf(syms []*Symbol) []SymbolID {
	out := make([]SymbolID, len(syms))
	for i, s := range syms {
		out[i] = s.ID
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedKeys64(m map[string]int64) []string { return sortedKeys(m) }

func sortedIDFiles(m map[string]map[string]int64) []string { return sortedKeys(m) }

func sortedCompFiles(m map[string]map[string]toolchain.MirrorComponent) []string {
	return sortedKeys(m)
}

func sortedCompKeys(m map[string]toolchain.MirrorComponent) []string { return sortedKeys(m) }

func idBytes(v int64) []byte { return contract.IDBytes(v) }
