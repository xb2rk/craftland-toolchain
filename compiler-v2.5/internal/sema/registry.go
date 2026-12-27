package sema

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/frontend/parser"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

// Tier is the registry layer a symbol originates from, in lookup
// precedence order (DEBT-013 policy: mirror -> EditorGen -> headers
// -> project callables; resolution searches own/imports before the
// mirror prelude, see ResolveType).
type Tier uint8

const (
	TierMirror Tier = iota + 1
	TierEditor
	TierLib
	TierProject
)

func (t Tier) String() string {
	switch t {
	case TierMirror:
		return "mirror"
	case TierEditor:
		return "editor"
	case TierLib:
		return "lib"
	case TierProject:
		return "project"
	}
	return "unknown"
}

// Kind classifies a registered symbol.
type Kind uint8

const (
	KindType Kind = iota + 1
	KindEnum
	KindAlias
	KindTuple
	KindComponent
	KindFunc
	KindEvent
	KindGraph
	KindField
)

func (k Kind) String() string {
	switch k {
	case KindType:
		return "type"
	case KindEnum:
		return "enum"
	case KindAlias:
		return "alias"
	case KindTuple:
		return "tuple"
	case KindComponent:
		return "component"
	case KindFunc:
		return "func"
	case KindEvent:
		return "event"
	case KindGraph:
		return "graph"
	case KindField:
		return "field"
	}
	return "unknown"
}

// SymbolID is the structural identity of a symbol:
// (tier, module, kind, owner, name). Owner qualifies nested decls
// (declare-graph members, graph fields are module-scoped so owner
// is usually empty). Type identity never uses reparsed spelling
// beyond this structured key (D-027).
type SymbolID struct {
	Tier   Tier
	Module string
	Kind   Kind
	Owner  string
	Name   string
}

func (id SymbolID) String() string {
	s := id.Tier.String() + "/" + id.Module + "/" + id.Kind.String() + "/"
	if id.Owner != "" {
		s += id.Owner + "."
	}
	return s + id.Name
}

// Symbol is one registered declaration with its typed payload.
type Symbol struct {
	ID        SymbolID
	WireID    uint64
	HasWireID bool
	FileID    contract.FileID // registry-local file id (see Index)
	Span      contract.Span

	// Payloads by kind (nil when not applicable):
	TypeRef     *ast.TypeRef     // define type / func-point name type
	Domain      *ast.DomainType  // define underlying type, field type
	Alias       ast.AliasExpr    // KindAlias right-hand side
	EnumMembers []ast.EnumMember // KindEnum members
	Fields      []ast.FieldDecl  // KindTuple / KindComponent fields
	Sig         *ast.Signature   // KindFunc / KindEvent / func-point
	Params      []ast.Param      // KindEvent (event parameter list)
	Async       bool
}

// ImportRef is one resolved import of a file: Alias (possibly empty)
// names Module (a lib/editor basename or a project path).
type ImportRef struct {
	Alias        string
	ImportedName string // part-import name (empty for lib imports)
	Module       string
	Tier         Tier
	Lib          bool
	Path         string // raw string-token text from source
	Span         contract.Span
}

// FileInfo is one parsed file known to the index. IDs are
// registry-local, assigned sequentially across tiers in build
// order; the original snapshot FileID is in OrigID.
type FileInfo struct {
	ID      contract.FileID
	OrigID  contract.FileID
	Tier    Tier
	Module  string
	Path    string
	Parsed  *ast.File
	Imports []ImportRef
	diags   []contract.Diagnostic
}

// Index is the immutable symbol registry built by Build.
// Maps are owned by the index; do not mutate after Build returns.
type Index struct {
	symbols map[SymbolID]*Symbol
	files   []*FileInfo
	byPath  map[string]*FileInfo // project path -> info
	mirror  *toolchain.Mirror
	roles   map[OperandRole][]SymbolID
}

// OperandRole classifies signature parameters whose values carry
// wire identity roles (D-020: harvested from signatures, not a
// hand-maintained profile list).
type OperandRole string

const (
	RoleEventID OperandRole = "EventID"
	RolePropID  OperandRole = "PropID"
)

// Build constructs the symbol index from a toolchain generation
// (mirror + lib headers + editor headers) and project sources.
// All files are parsed once with the v2.5 frontend parser.
// Diagnostics (parse errors propagated, duplicates, unresolved
// imports) are returned alongside the index; the index is always
// non-nil.
func Build(gen *toolchain.Generation, project []source.File) (*Index, []contract.Diagnostic) {
	ix := &Index{
		symbols: map[SymbolID]*Symbol{},
		byPath:  map[string]*FileInfo{},
		roles:   map[OperandRole][]SymbolID{},
	}
	var diags []contract.Diagnostic
	if gen != nil {
		ix.mirror = gen.Mirror
	}
	var nextID contract.FileID = 1
	addFile := func(tier Tier, module string, f source.File) *FileInfo {
		res := parser.ParseFile(f)
		diags = append(diags, res.Diagnostics...)
		info := &FileInfo{
			ID: nextID, OrigID: f.ID, Tier: tier, Module: module,
			Path: f.Path, Parsed: res.File,
		}
		nextID++
		ix.files = append(ix.files, info)
		if tier == TierProject {
			ix.byPath[f.Path] = info
		}
		return info
	}

	// Tier: mirror (wire ID tables only).
	if ix.mirror != nil {
		ix.registerMirror()
	}
	// Tiers: libs, then editor headers.
	if gen != nil {
		for _, f := range gen.Libs {
			info := addFile(TierLib, path.Base(f.Path), f)
			ix.registerHeaderFile(info, &diags)
		}
		for _, f := range gen.EditorLibs {
			info := addFile(TierEditor, path.Base(f.Path), f)
			ix.registerHeaderFile(info, &diags)
		}
	}
	// Tier: project files (parse all first so imports can resolve).
	var projectInfos []*FileInfo
	for _, f := range project {
		projectInfos = append(projectInfos, addFile(TierProject, f.Path, f))
	}
	// Join mirror wire IDs onto lib/editor header symbols.
	ix.joinWireIDs()
	// Resolve imports per file, then register project decls.
	for _, info := range ix.files {
		if info.Parsed == nil {
			continue
		}
		ix.resolveImports(info, &diags)
	}
	for _, info := range projectInfos {
		ix.registerProjectFile(info, &diags)
		ix.joinWireIDsFor(info)
	}
	ix.harvestRoles()
	// Deterministic symbol order is provided by Symbols().
	return ix, diags
}

func (ix *Index) diag(rule contract.RuleID, span contract.Span, msg string) contract.Diagnostic {
	return contract.Diagnostic{Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseSema, Span: span, Message: msg}
}

func (ix *Index) register(sym *Symbol, diags *[]contract.Diagnostic) {
	if _, dup := ix.symbols[sym.ID]; dup {
		*diags = append(*diags, ix.diag(contract.RuleSemaDuplicateDecl, sym.Span,
			fmt.Sprintf("duplicate %s %s", sym.ID.Kind, sym.ID.String())))
		return
	}
	ix.symbols[sym.ID] = sym
}

func (ix *Index) registerMirror() {
	m := ix.mirror
	// Types (components) per file, with wire IDs. First-file-wins
	// for TypesByName was already applied in the mirror tables;
	// per-file component entries carry the exact file's ID.
	for _, file := range sortedCompFiles(m.ComponentsByFile) {
		comps := m.ComponentsByFile[file]
		for _, name := range sortedCompKeys(comps) {
			c := comps[name]
			ix.symbols[SymbolID{Tier: TierMirror, Module: file, Kind: KindType, Name: name}] = &Symbol{
				ID:     SymbolID{Tier: TierMirror, Module: file, Kind: KindType, Name: name},
				WireID: c.ID, HasWireID: true,
			}
		}
	}
	for _, file := range sortedIDFiles(m.EnumsByFile) {
		for _, name := range sortedKeys64(m.EnumsByFile[file]) {
			id := SymbolID{Tier: TierMirror, Module: file, Kind: KindEnum, Name: name}
			ix.symbols[id] = &Symbol{ID: id, WireID: m.EnumsByFile[file][name], HasWireID: true}
		}
	}
	for _, file := range sortedIDFiles(m.APIsByFile) {
		for _, name := range sortedKeys64(m.APIsByFile[file]) {
			id := SymbolID{Tier: TierMirror, Module: file, Kind: KindFunc, Name: name}
			ix.symbols[id] = &Symbol{ID: id, WireID: m.APIsByFile[file][name], HasWireID: true}
		}
	}
	for _, file := range sortedIDFiles(m.EventsByFile) {
		for _, name := range sortedKeys64(m.EventsByFile[file]) {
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
	for _, sym := range ix.symbols {
		if sym.FileID == info.ID && !sym.HasWireID {
			ix.joinWireID(sym)
		}
	}
}

func (ix *Index) joinWireID(sym *Symbol) {
	m := ix.mirror
	base := sym.ID.Module
	var id uint64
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
				FileID: info.ID, Span: decl.Span_, TypeRef: &decl.Name, Domain: decl.Domain}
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
				FileID: info.ID, Span: decl.Span_, EnumMembers: decl.Members}
			ix.register(sym, diags)
		case *ast.TupleDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindTuple, Name: decl.Name.Type.Name},
				FileID: info.ID, Span: decl.Span_, Fields: decl.Fields}
			ix.register(sym, diags)
		case *ast.ComponentDecl:
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindComponent, Name: decl.Name.Type.Name},
				FileID: info.ID, Span: decl.Span_, Fields: decl.Fields}
			ix.register(sym, diags)
		case *ast.FuncHeaderDecl:
			sig := decl.Sig
			sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindFunc, Name: decl.Name},
				FileID: info.ID, Span: decl.Span_, Sig: &sig, Async: decl.Async}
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
						FileID: info.ID, Span: member.Span_, Domain: &dt}
					ix.register(sym, diags)
				case *ast.DeclareFuncDecl:
					sig := member.Sig
					sym := &Symbol{ID: SymbolID{Tier: info.Tier, Module: info.Module, Kind: KindFunc, Owner: decl.Name, Name: member.Name},
						FileID: info.ID, Span: member.Span_, Sig: &sig, Async: member.Async}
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
				FileID: info.ID, Span: member.Span_, Domain: member.Type}
			ix.register(sym, diags)
		case *ast.FuncDecl:
			sig := member.Sig
			sym := &Symbol{ID: SymbolID{Tier: TierProject, Module: info.Module, Kind: KindFunc, Owner: g.Name, Name: member.Name},
				FileID: info.ID, Span: member.Span_, Sig: &sig, Async: member.Async}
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
			if _, ok := ix.moduleTier(base); !ok {
				*diags = append(*diags, ix.diag(contract.RuleSemaUnresolvedImport, imp.Span_,
					fmt.Sprintf("unresolved lib import %q", imp.Path)))
				continue
			}
			ref.Tier = ix.moduleTierValue(base)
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
				base := path.Base(target)
				if tier, ok := ix.moduleTier(base); ok {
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

func (ix *Index) moduleTier(base string) (Tier, bool) {
	for _, fi := range ix.files {
		if fi.Module == base && (fi.Tier == TierLib || fi.Tier == TierEditor) {
			return fi.Tier, true
		}
	}
	return 0, false
}

func (ix *Index) moduleTierValue(base string) Tier {
	t, _ := ix.moduleTier(base)
	return t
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
			case "EventID":
				role = RoleEventID
			case "PropID":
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

// Symbols returns all symbols in deterministic ID order.
func (ix *Index) Symbols() []*Symbol {
	ids := ix.sortedIDs()
	out := make([]*Symbol, 0, len(ids))
	for _, id := range ids {
		out = append(out, ix.symbols[id])
	}
	return out
}

// Lookup returns the symbol with the given identity.
func (ix *Index) Lookup(id SymbolID) (*Symbol, bool) {
	s, ok := ix.symbols[id]
	return s, ok
}

// File returns registry file info by registry-local ID.
func (ix *Index) File(id contract.FileID) (*FileInfo, bool) {
	for _, fi := range ix.files {
		if fi.ID == id {
			return fi, true
		}
	}
	return nil, false
}

// Files returns all indexed files in build order.
func (ix *Index) Files() []*FileInfo { return ix.files }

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
			parts = append(parts, u64be(s.WireID))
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
	case KindType, KindEnum, KindAlias, KindTuple, KindComponent:
		return true
	}
	return false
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
		for _, sym := range ix.symbols {
			if sym.ID.Tier == tier && sym.ID.Module == module && sym.ID.Name == name && kindOK(sym.ID.Kind) {
				out = append(out, sym)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID.String() < out[j].ID.String() })
		return out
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
	// Imported modules in import order; two distinct import modules
	// declaring the name make it ambiguous.
	var found []*Symbol
	foundModules := map[string]bool{}
	for _, imp := range info.Imports {
		for _, sym := range collect(imp.Tier, imp.Module) {
			found = append(found, sym)
			foundModules[imp.Module] = true
		}
	}
	if len(foundModules) > 1 {
		return Resolution{Candidates: idsOf(found), Ambiguous: true}
	}
	if len(found) == 1 {
		return Resolution{Symbol: found[0], Found: true}
	}
	if len(found) > 1 {
		return Resolution{Candidates: idsOf(found), Ambiguous: true}
	}
	if unqualifiedFallback {
		// Mirror prelude (builtin types/apis available unqualified).
		var mcands []*Symbol
		for _, sym := range ix.symbols {
			if sym.ID.Tier == TierMirror && sym.ID.Name == name && kindOK(sym.ID.Kind) {
				mcands = append(mcands, sym)
			}
		}
		if len(mcands) == 1 {
			return Resolution{Symbol: mcands[0], Found: true}
		}
		if len(mcands) > 1 {
			// Distinct mirror modules with the same name: the
			// canonical one is the file that also declares it in
			// TypesByName semantics (first-wins already applied
			// to IDs); treat multiple as ambiguous.
			sort.Slice(mcands, func(i, j int) bool { return mcands[i].ID.String() < mcands[j].ID.String() })
			return Resolution{Candidates: idsOf(mcands), Ambiguous: true}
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

func sortedKeys64(m map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedIDFiles(m map[string]map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedCompFiles(m map[string]map[string]toolchain.MirrorComponent) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedCompKeys(m map[string]toolchain.MirrorComponent) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func u64be(v uint64) []byte {
	return []byte{byte(v >> 56), byte(v >> 48), byte(v >> 40), byte(v >> 32),
		byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}
