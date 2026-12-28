package sema

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (ix *Index) registerMirror() {
	m := ix.mirror
	// Types (components) per file, with wire IDs. First-file-wins
	// for TypesByName was already applied in the mirror tables;
	// per-file component entries carry the exact file's ID.
	for _, file := range contract.SortedKeys(m.ComponentsByFile) {
		comps := m.ComponentsByFile[file]
		for _, name := range contract.SortedKeys(comps) {
			c := comps[name]
			ix.symbols[SymbolID{Tier: TierMirror, Module: file, Kind: KindType, Name: name}] = &Symbol{
				ID:     SymbolID{Tier: TierMirror, Module: file, Kind: KindType, Name: name},
				WireID: c.ID, HasWireID: true,
			}
		}
	}
	for _, file := range contract.SortedKeys(m.EnumsByFile) {
		for _, name := range contract.SortedKeys(m.EnumsByFile[file]) {
			id := SymbolID{Tier: TierMirror, Module: file, Kind: KindEnum, Name: name}
			ix.symbols[id] = &Symbol{ID: id, WireID: m.EnumsByFile[file][name], HasWireID: true}
		}
	}
	for _, file := range contract.SortedKeys(m.APIsByFile) {
		for _, name := range contract.SortedKeys(m.APIsByFile[file]) {
			id := SymbolID{Tier: TierMirror, Module: file, Kind: KindFunc, Name: name}
			ix.symbols[id] = &Symbol{ID: id, WireID: m.APIsByFile[file][name], HasWireID: true}
		}
	}
	for _, file := range contract.SortedKeys(m.EventsByFile) {
		for _, name := range contract.SortedKeys(m.EventsByFile[file]) {
			id := SymbolID{Tier: TierMirror, Module: file, Kind: KindEvent, Name: name}
			ix.symbols[id] = &Symbol{ID: id, WireID: m.EventsByFile[file][name], HasWireID: true}
		}
	}
}

// joinWireIDs attaches mirror wire IDs to already-registered
// lib/editor symbols by (module basename, name), kind-aware.
func (ix *Index) joinWireIDs() {
	if ix.mirror == nil {
		return
	}
	for _, sym := range ix.symbols {
		if sym.HasWireID || (sym.ID.Tier != TierLib && sym.ID.Tier != TierEditor) {
			continue
		}
		ix.joinWireID(sym)
	}
}

func (ix *Index) joinWireIDsFor(info *FileInfo) {
	if ix.mirror == nil {
		return
	}
	for _, sym := range ix.byFile[info.ID] {
		if !sym.HasWireID {
			ix.joinWireID(sym)
		}
	}
}

func (ix *Index) joinWireID(sym *Symbol) {
	m := ix.mirror
	base := sym.ID.Module
	var id int64
	var ok bool
	switch sym.ID.Kind {
	case KindType, KindTuple, KindComponent:
		if comps, exists := m.ComponentsByFile[base]; exists {
			if c, exists := comps[sym.ID.Name]; exists {
				id, ok = c.ID, true
			}
		}
		if !ok {
			id, ok = m.TypesByName[sym.ID.Name]
		}
	case KindEnum:
		if byFile, exists := m.EnumsByFile[base]; exists {
			id, ok = byFile[sym.ID.Name]
		}
	case KindFunc:
		if byFile, exists := m.APIsByFile[base]; exists {
			id, ok = byFile[sym.ID.Name]
		}
	case KindEvent:
		if byFile, exists := m.EventsByFile[base]; exists {
			id, ok = byFile[sym.ID.Name]
		}
	}
	if ok {
		sym.WireID = id
		sym.HasWireID = true
	}
}

func (ix *Index) registerHeaderFile(info *FileInfo, diags *[]contract.Diagnostic) {
	f := info.Parsed
	if f == nil {
		return
	}
	for _, d := range f.HeaderDecls {
		switch decl := d.(type) {
		case *ast.DefineTypeDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindType, Name: decl.Name.Name},
				FileID: info.ID, Span: decl.Span_, TypeRef: &decl.Name, Domain: decl.Domain, NotNull: hasNotNull(decl.Decorators)}
			ix.register(sym, diags)
		case *ast.DefineFuncPointDecl:
			sig := decl.Sig
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindType, Name: decl.Name.Name},
				FileID: info.ID, Span: decl.Span_, TypeRef: &decl.Name, Sig: &sig, Async: decl.Async}
			ix.register(sym, diags)
		case *ast.AliasDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindAlias, Name: decl.Name},
				FileID: info.ID, Span: decl.Span_, Alias: decl.Type}
			ix.register(sym, diags)
		case *ast.EnumDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindEnum, Name: decl.Name.Type.Name},
				FileID: info.ID, Span: decl.Span_, EnumMembers: decl.Members, ElementType: elementTypeOf(decl.Decorators)}
			ix.register(sym, diags)
		case *ast.TupleDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindTuple, Name: decl.Name.Type.Name},
				FileID: info.ID, Span: decl.Span_, Fields: decl.Fields}
			ix.register(sym, diags)
		case *ast.ComponentDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindComponent, Name: decl.Name.Type.Name},
				FileID: info.ID, Span: decl.Span_, Fields: decl.Fields, NotNull: hasNotNull(decl.Decorators), Bases: componentBasesOf(decl.Decorators),
				HeaderFields: map[string][]ast.FieldDecl{info.Module: decl.Fields}}
			ix.register(sym, diags)
		case *ast.FuncHeaderDecl:
			sig := decl.Sig
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindFunc, Name: decl.Name},
				FileID: info.ID, Span: decl.Span_, NameSpan: decl.NameSpan, Sig: &sig, Async: decl.Async}
			ix.register(sym, diags)
		case *ast.EventHeaderDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindEvent, Name: decl.Name},
				FileID: info.ID, Span: decl.Span_, Params: decl.Params}
			ix.register(sym, diags)
		case *ast.DeclareGraphDecl:
			gsym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindGraph, Name: decl.Name},
				FileID: info.ID, Span: decl.Span_}
			ix.register(gsym, diags)
			for _, m := range decl.Body {
				switch member := m.(type) {
				case *ast.DeclarePropDecl:
					dt := member.Type
					sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindField, Owner: decl.Name, Name: member.Name},
						FileID: info.ID, Span: member.Span_, NameSpan: member.NameSpan, Domain: &dt}
					ix.register(sym, diags)
				case *ast.DeclareFuncDecl:
					sig := member.Sig
					sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindFunc, Owner: decl.Name, Name: member.Name},
						FileID: info.ID, Span: member.Span_, NameSpan: member.NameSpan, Sig: &sig, Async: member.Async}
					ix.register(sym, diags)
				}
			}
		}
	}
}

func (ix *Index) registerProjectFile(info *FileInfo, diags *[]contract.Diagnostic) {
	f := info.Parsed
	if f == nil {
		return
	}
	// Project header files register like lib headers.
	if f.Kind == ast.HeaderFileKind {
		ix.registerHeaderFile(info, diags)
		return
	}
	if f.Graph == nil {
		return
	}
	g := f.Graph
	gsym := &Symbol{ID: SymbolID{Tier: TierProject, Module: info.Module, Kind: KindGraph, Name: g.Name},
		FileID: info.ID, Span: g.Span_}
	ix.register(gsym, diags)
	for _, elem := range g.Body {
		switch member := elem.(type) {
		case *ast.FieldDecl:
			sym := &Symbol{ID: SymbolID{Tier: TierProject, Module: info.Module, Kind: KindField, Owner: g.Name, Name: member.Name},
				FileID: info.ID, Span: member.Span_, NameSpan: member.NameSpan, Domain: member.Type, Init: member.Init}
			ix.register(sym, diags)
		case *ast.FuncDecl:
			sig := member.Sig
			sym := &Symbol{ID: SymbolID{Tier: TierProject, Module: info.Module, Kind: KindFunc, Owner: g.Name, Name: member.Name},
				FileID: info.ID, Span: member.Span_, NameSpan: member.NameSpan, Sig: &sig, Async: member.Async}
			ix.register(sym, diags)
		case *ast.EventListenerDecl:
			name := strings.Join(member.Segments, ".")
			sym := &Symbol{ID: SymbolID{Tier: TierProject, Module: info.Module, Kind: KindEvent, Owner: g.Name, Name: name},
				FileID: info.ID, Span: member.Span_, Params: member.Params}
			ix.register(sym, diags)
		}
	}
}

func stripQuotes(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '`' && s[len(s)-1] == '`') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// resolveImports computes the visible modules for one file from its
// import declarations. Lib imports resolve by basename against
// lib/editor modules; part imports resolve relative to the
// importing file's directory against project paths.
func (ix *Index) resolveImports(info *FileInfo, diags *[]contract.Diagnostic) {
	f := info.Parsed
	if f == nil {
		return
	}
	for _, imp := range f.Imports {
		ref := ImportRef{
			Alias: imp.Alias, ImportedName: imp.Name, Lib: imp.Lib,
			Path: imp.Path, Span: imp.Span_,
		}
		target := stripQuotes(imp.Path)
		// Normalise project-root-relative spellings (D-12): "./Assets/"
		// prefixes are stripped before resolution (V1 declarations.go).
		target = strings.TrimPrefix(path.Clean(target), "Assets/")
		if imp.Lib {
			// Lib-form imports may target release libraries (by
			// basename) or project files (by relative path, e.g.
			// `import "../Global/Pool.fcg" as Pool`); try the
			// project path first so same-basename project files win.
			if !path.IsAbs(target) {
				resolved := path.Clean(path.Join(path.Dir(info.Path), target))
				if _, ok := ix.byPath[resolved]; ok {
					ref.Module = resolved
					ref.Tier = TierProject
					info.Imports = append(info.Imports, ref)
					continue
				}
			}
			base := path.Base(target)
			ref.Module = base
			ref.Tier = TierLib
			tier, ok := ix.moduleTier(base)
			if !isBareTarget(target) {
				ok = false // directory targets must resolve as written (D-12)
			}
			if !ok {
				*diags = append(*diags, ix.diag(contract.RuleSemaUnresolvedImport, imp.Span_,
					fmt.Sprintf("unresolved lib import %q", imp.Path)))
				continue
			}
			ref.Tier = tier
		} else {
			resolved := target
			if !path.IsAbs(resolved) {
				resolved = path.Join(path.Dir(info.Path), target)
			}
			resolved = path.Clean(resolved)
			ref.Module = resolved
			ref.Tier = TierProject
			if _, ok := ix.byPath[resolved]; !ok {
				// Bare targets (e.g. `from "EditorGenLib.fcc"`) name
				// lib/editor modules by basename, not project paths.
				// Only a true bare target (no directory part) may fall
				// back by basename (D-12); paths with directories must
				// resolve as written.
				base := target
				if tier, ok2 := ix.moduleTier(base); ok2 && isBareTarget(target) {
					ref.Module = base
					ref.Tier = tier
				} else {
					*diags = append(*diags, ix.diag(contract.RuleSemaUnresolvedImport, imp.Span_,
						fmt.Sprintf("unresolved import %q from %s", imp.Path, info.Path)))
					continue
				}
			}
		}
		info.Imports = append(info.Imports, ref)
	}
}

// isBareTarget reports whether target has no directory part.
func isBareTarget(target string) bool {
	return !strings.Contains(target, "/")
}

// moduleTierCache is built once (editor before lib, D-13) instead of a
// linear scan per import.
func (ix *Index) moduleTier(base string) (Tier, bool) {
	if ix.moduleTiers == nil {
		ix.moduleTiers = map[string]Tier{}
		// Editor tier wins over lib on basename collision (V1 order).
		for _, want := range []Tier{TierEditor, TierLib} {
			for _, fi := range ix.files {
				if fi.Tier == want {
					if _, exists := ix.moduleTiers[fi.Module]; !exists {
						ix.moduleTiers[fi.Module] = want
					}
				}
			}
		}
	}
	t, ok := ix.moduleTiers[base]
	return t, ok
}

func (ix *Index) harvestRoles() {
	for _, id := range ix.sortedIDs() {
		sym := ix.symbols[id]
		if sym.Sig == nil {
			continue
		}
		for _, prm := range sym.Sig.Params {
			var role OperandRole
			switch prm.Type.Type.Name {
			case string(RoleEventID):
				role = RoleEventID
			case string(RolePropID):
				role = RolePropID
			default:
				continue
			}
			if prm.Type.Qualifier != "" {
				continue
			}
			ix.roles[role] = append(ix.roles[role], id)
		}
	}
}

// Roles returns harvested operand-role symbols (D-020), sorted by
// SymbolID string for determinism.
func (ix *Index) Roles(role OperandRole) []SymbolID {
	ids := append([]SymbolID(nil), ix.roles[role]...)
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}

func (ix *Index) sortedIDs() []SymbolID {
	ids := make([]SymbolID, 0, len(ix.symbols))
	for id := range ix.symbols {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids
}

// Symbols returns all symbols in deterministic ID order (cached at
// build time; sorting per call made classify quadratic on corpora).
func (ix *Index) Symbols() []*Symbol {
	if ix.sorted != nil {
		// Copy: the cached order is index-owned; callers must not be
		// able to corrupt it (immutability contract).
		return append([]*Symbol(nil), ix.sorted...)
	}
	ids := ix.sortedIDs()
	out := make([]*Symbol, 0, len(ids))
	for _, id := range ids {
		out = append(out, ix.symbols[id])
	}
	return out
}

// buildComponentBases merges component base lists by component
// name across modules (V1 loader/libraries.go ComponentBases).
func (ix *Index) buildComponentBases() {
	ix.compBases = map[string][]string{}
	for _, id := range ix.sortedIDs() {
		sym := ix.symbols[id]
		if sym.ID.Kind != KindComponent || len(sym.Bases) == 0 {
			continue
		}
		ix.compBases[sym.ID.Name] = append(ix.compBases[sym.ID.Name], sym.Bases...)
	}
}

// checkPartialConflicts reports partial-component fragments that
// declare the same field with different type spellings. V1 fails
// the property bind on conflicting member ID/type/readonly; at
// registry level a type-spelling conflict is the checkable part.
func (ix *Index) checkPartialConflicts(diags *[]contract.Diagnostic) {
	for _, name := range contract.SortedKeys(ix.byName) {
		seen := map[string]string{}
		for _, sym := range ix.byName[name] {
			if sym.ID.Kind != KindComponent {
				continue
			}
			for _, f := range sym.Fields {
				key := domainTypeKey(f.Type)
				if prev, dup := seen[f.Name]; dup && prev != key {
					*diags = append(*diags, ix.diag(contract.RuleSemaDuplicateDecl, sym.Span,
						fmt.Sprintf("partial component %s field %s has conflicting types %s and %s", name, f.Name, prev, key)))
				}
				if _, dup := seen[f.Name]; !dup {
					seen[f.Name] = key
				}
			}
		}
	}
}

func domainTypeKey(dt *ast.DomainType) string {
	if dt == nil {
		return "<none>"
	}
	s := dt.Qualifier
	if s != "" {
		s += "."
	}
	return s + typeRefKey(dt.Type)
}

func typeRefKey(tr ast.TypeRef) string {
	s := tr.Name
	if tr.Kind == ast.TypeFunc {
		s = "func"
	}
	if len(tr.Args) > 0 {
		s += "<"
		for i, a := range tr.Args {
			if i > 0 {
				s += ","
			}
			s += domainTypeKey(&a)
		}
		s += ">"
	}
	return s
}

// FileByOrig returns the file info whose original snapshot ID matches.
func (ix *Index) FileByOrig(id contract.FileID) (*FileInfo, bool) {
	for _, fi := range ix.files {
		if fi.OrigID == id && fi.Tier == TierProject {
			return fi, true
		}
	}
	return nil, false
}

// NameSpanOf returns a symbol's name-token span (Span fallback).
func NameSpanOf(sym *Symbol) contract.Span {
	if sym == nil {
		return contract.Span{}
	}
	if sym.NameSpan.StartLine != 0 {
		return sym.NameSpan
	}
	return sym.Span
}

// TupleFieldInfo is one ordered tuple declaration field with its
// resolved type and default expression (nil when undeclared).
type TupleFieldInfo struct {
	Name     string
	NameSpan contract.Span
	Type     TypeInfo
	Default  ast.Expr
}

// TupleFields returns the ordered fields of a tuple symbol with types
// classified in the declaration's file context.
func (ix *Index) TupleFields(sym *Symbol) []TupleFieldInfo {
	if sym == nil {
		return nil
	}
	decls := ix.mergedFields(sym)
	out := make([]TupleFieldInfo, 0, len(decls))
	for _, f := range decls {
		info := TupleFieldInfo{Name: f.Name, NameSpan: f.NameSpan, Default: f.Init}
		if f.Type != nil {
			info.Type = ix.Classify(sym.FileID, *f.Type)
		}
		out = append(out, info)
	}
	return out
}

// MergedFields returns the deduplicated fields of a component or
// tuple symbol (public wrapper for lower/alloc).
func (ix *Index) MergedFields(sym *Symbol) []ast.FieldDecl {
	return ix.mergedFields(sym)
}

// mergedFields returns the deduplicated fields of a component
// symbol merged across its partial declarations in any module
// (first declaration in SymbolID order wins per field name).
func (ix *Index) mergedFields(sym *Symbol) []ast.FieldDecl {
	if sym == nil || sym.ID.Kind != KindComponent {
		if sym != nil {
			return sym.Fields
		}
		return nil
	}
	seen := map[string]bool{}
	var out []ast.FieldDecl
	for _, s := range ix.byName[sym.ID.Name] {
		if s.ID.Kind != KindComponent {
			continue
		}
		// Header fields (typed) win over snapshot-registered stubs;
		// components without a header merge fall back to stub fields.
		fields := s.Fields
		hasTyped := false
		for _, f := range fields {
			if f.Type != nil {
				hasTyped = true
			}
		}
		if !hasTyped {
			for _, mod := range contract.SortedKeys(s.HeaderFields) {
				fields = append(fields, s.HeaderFields[mod]...)
			}
		}
		for _, f := range fields {
			if !seen[f.Name] {
				seen[f.Name] = true
				out = append(out, f)
			}
		}
	}
	return out
}
