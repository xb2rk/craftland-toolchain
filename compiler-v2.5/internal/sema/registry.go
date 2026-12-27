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
	// EditorID is the editor-local ID from EditorGenSymbol.json
	// (signed; a different ID space from stock wire IDs, mirroring
	// V1's separate EnumLocal). Zero when not editor-generated.
	EditorID int64
	FileID   contract.FileID // registry-local file id (see Index)
	Span     contract.Span

	// Payloads by kind (nil when not applicable):
	TypeRef     *ast.TypeRef     // define type / func-point name type
	Domain      *ast.DomainType  // define underlying type, field type
	Alias       ast.AliasExpr    // KindAlias right-hand side
	EnumMembers []ast.EnumMember // KindEnum members
	Fields      []ast.FieldDecl  // KindTuple / KindComponent fields
	Sig         *ast.Signature   // KindFunc / KindEvent / func-point
	Params      []ast.Param      // KindEvent (event parameter list)
	Async       bool
	// NotNull records a `[notnull]` decorator on the declaration
	// (V1 syntax Decl.NotNull); nullableDeclaration reads it.
	NotNull bool
	// Bases are component base names from [combine ...] / [bridging]
	// decorators (V1 ComponentBases), used by entity assignability.
	Bases []string
	// ElementType is the [element T] decorator type of an enum
	// (KindEnum): members carry this underlying type (V1
	// enumElementType, e.g. EResUI's element is CustomUIAssetID).
	ElementType *ast.DomainType
}

func elementTypeOf(decs []ast.Decorator) *ast.DomainType {
	for _, d := range decs {
		if d.Kind == ast.DecoratorElement && d.Type != nil {
			return d.Type
		}
	}
	return nil
}

func hasNotNull(decs []ast.Decorator) bool {
	for _, d := range decs {
		if d.Kind == ast.DecoratorCustom && d.Name == "notnull" {
			return true
		}
	}
	return false
}

func componentBasesOf(decs []ast.Decorator) []string {
	var bases []string
	for _, d := range decs {
		switch d.Kind {
		case ast.DecoratorCombine:
			for _, t := range d.Types {
				bases = append(bases, t.Type.Name)
			}
		case ast.DecoratorBridging:
			bases = append(bases, "Component")
		}
	}
	return bases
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

type modNameKey struct {
	tier   Tier
	module string
	name   string
}

type ownerKey struct {
	module string
	owner  string
	name   string
}

// Index is the immutable symbol registry built by Build.
// Maps are owned by the index; do not mutate after Build returns.
type Index struct {
	symbols      map[SymbolID]*Symbol
	byModuleName map[modNameKey][]*Symbol
	byOwnerName  map[ownerKey][]*Symbol
	byName       map[string][]*Symbol
	compBases    map[string][]string
	nominalBase  map[string]*Symbol
	editorMirror *toolchain.EditorMirror
	files        []*FileInfo
	byID         map[contract.FileID]*FileInfo
	byPath       map[string]*FileInfo // project path -> info
	mirror       *toolchain.Mirror
	roles        map[OperandRole][]SymbolID
}

// buildIndexes constructs lookup indexes over the finished symbol
// set. Resolution must stay O(1)-ish per query: scanning all
// symbols per resolve made whole-corpus checking quadratic.
// registerEditorMirror merges the EditorGenSymbol snapshot into
// TierEditor symbols (V1 EditorSnapshot + bindEditorEnum): enum
// member values come from the snapshot when the header leaves them
// implicit, conflicting values are a duplicate diagnostic, and
// snapshot-only components/events are registered fresh.
func (ix *Index) registerEditorMirror(diags *[]contract.Diagnostic) {
	m := ix.editorMirror
	if m == nil {
		return
	}
	for _, file := range sortedEditorCompFiles(m.ComponentsByFile) {
		for _, name := range sortedCompKeys(m.ComponentsByFile[file]) {
			c := m.ComponentsByFile[file][name]
			id := SymbolID{Tier: TierEditor, Module: file, Kind: KindComponent, Name: name}
			if existing, ok := ix.symbols[id]; ok {
				if existing.EditorID == 0 {
					existing.EditorID = int64(c.ID)
				}
				continue
			}
			sym := &Symbol{ID: id, EditorID: int64(c.ID)}
			for _, pr := range c.Props {
				sym.Fields = append(sym.Fields, ast.FieldDecl{Name: pr.Name})
			}
			ix.symbols[id] = sym
		}
	}
	for _, file := range sortedEditorEnumFiles(m.EnumsByFile) {
		for _, name := range sortedEditorEnumKeys(m.EnumsByFile[file]) {
			ee := m.EnumsByFile[file][name]
			id := SymbolID{Tier: TierEditor, Module: file, Kind: KindEnum, Name: name}
			if existing, ok := ix.symbols[id]; ok {
				ix.mergeEditorEnumValues(existing, ee, diags)
				if existing.EditorID == 0 {
					existing.EditorID = ee.ID
				}
				continue
			}
			sym := &Symbol{ID: id, EditorID: ee.ID}
			for _, it := range ee.Items {
				sym.EnumMembers = append(sym.EnumMembers, ast.EnumMember{Name: it.Name, Value: literalFromRaw(it.Value)})
			}
			ix.symbols[id] = sym
		}
	}
	for _, file := range sortedKeys64Files(m.EventsByFile) {
		for _, name := range sortedKeys64(m.EventsByFile[file]) {
			id := SymbolID{Tier: TierEditor, Module: file, Kind: KindEvent, Name: name}
			if _, ok := ix.symbols[id]; !ok {
				ix.symbols[id] = &Symbol{ID: id, EditorID: int64(m.EventsByFile[file][name])}
			}
		}
	}
}

func (ix *Index) mergeEditorEnumValues(sym *Symbol, ee toolchain.EditorEnum, diags *[]contract.Diagnostic) {
	for _, it := range ee.Items {
		found := false
		for i := range sym.EnumMembers {
			if sym.EnumMembers[i].Name != it.Name {
				continue
			}
			found = true
			member := &sym.EnumMembers[i]
			if member.Value == nil {
				member.Value = literalFromRaw(it.Value)
			} else if literalKey(member.Value) != rawValueKey(it.Value) {
				*diags = append(*diags, ix.diag(contract.RuleSemaDuplicateDecl, sym.Span,
					fmt.Sprintf("editor enum %s member %s value conflicts with snapshot", sym.ID.Name, it.Name)))
			}
			break
		}
		if !found {
			sym.EnumMembers = append(sym.EnumMembers, ast.EnumMember{Name: it.Name, Value: literalFromRaw(it.Value)})
		}
	}
}

func literalFromRaw(raw []byte) ast.Expr {
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' {
		return &ast.LiteralExpr{Kind: ast.LitString, Text: s}
	}
	if s == "true" || s == "false" {
		return &ast.LiteralExpr{Kind: ast.LitBool, Text: s}
	}
	return &ast.LiteralExpr{Kind: ast.LitInt, Text: s}
}

func literalKey(e ast.Expr) string {
	if lit, ok := e.(*ast.LiteralExpr); ok {
		if lit.Kind == ast.LitString {
			return "s:" + strings.Trim(lit.Text, "\"`")
		}
		return "n:" + lit.Text
	}
	return "x:"
}

func rawValueKey(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' {
		return "s:" + strings.Trim(s, "\"")
	}
	return "n:" + s
}

func sortedEditorCompFiles(m map[string]map[string]toolchain.MirrorComponent) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedEditorEnumFiles(m map[string]map[string]toolchain.EditorEnum) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedEditorEnumKeys(m map[string]toolchain.EditorEnum) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedKeys64Files(m map[string]map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (ix *Index) buildIndexes() {
	ix.nominalBase = map[string]*Symbol{}
	for _, id := range ix.sortedIDs() {
		sym := ix.symbols[id]
		if sym.ID.Kind == KindType && sym.Domain != nil &&
			(sym.ID.Tier == TierLib || sym.ID.Tier == TierEditor) {
			if _, exists := ix.nominalBase[sym.ID.Name]; !exists {
				ix.nominalBase[sym.ID.Name] = sym
			}
		}
	}
	ix.byID = make(map[contract.FileID]*FileInfo, len(ix.files))
	for _, fi := range ix.files {
		ix.byID[fi.ID] = fi
	}
	ix.byModuleName = map[modNameKey][]*Symbol{}
	ix.byOwnerName = map[ownerKey][]*Symbol{}
	ix.byName = map[string][]*Symbol{}
	for _, id := range ix.sortedIDs() {
		sym := ix.symbols[id]
		mk := modNameKey{tier: id.Tier, module: id.Module, name: id.Name}
		ix.byModuleName[mk] = append(ix.byModuleName[mk], sym)
		ok := ownerKey{module: id.Module, owner: id.Owner, name: id.Name}
		ix.byOwnerName[ok] = append(ix.byOwnerName[ok], sym)
		ix.byName[id.Name] = append(ix.byName[id.Name], sym)
	}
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
		ix.editorMirror = gen.EditorMirror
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
		ix.registerEditorMirror(&diags)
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
	ix.buildIndexes()
	ix.buildComponentBases()
	ix.checkPartialConflicts(&diags)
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
				FileID: info.ID, Span: decl.Span_, Fields: decl.Fields, NotNull: hasNotNull(decl.Decorators), Bases: componentBasesOf(decl.Decorators)}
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
	for _, name := range sortedNamesOf(ix.byName) {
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

func sortedNamesOf(m map[string][]*Symbol) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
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
		for _, f := range s.Fields {
			if !seen[f.Name] {
				seen[f.Name] = true
				out = append(out, f)
			}
		}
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
	fi, ok := ix.byID[id]
	return fi, ok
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
