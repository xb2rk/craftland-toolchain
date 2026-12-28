package sema

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/frontend/parser"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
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
	WireID    int64
	HasWireID bool
	// EditorID is the editor-local ID from EditorGenSymbol.json
	// (signed; a different ID space from stock wire IDs, mirroring
	// V1's separate EnumLocal). Zero when not editor-generated.
	EditorID int64
	FileID   contract.FileID // registry-local file id (see Index)
	Span     contract.Span
	// NameSpan is the declaration name token (wire decl positions key
	// on it; Span may start at a decorator/async/func keyword).
	NameSpan contract.Span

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
	// HeaderFields are fields declared in header (lib/editor/project
	// .fcc) component declarations, keyed by module. FieldTypeOf
	// consults them when the symbol's own Fields are empty (editor
	// snapshot components registered without header merge).
	HeaderFields map[string][]ast.FieldDecl
	// ElementType is the [element T] decorator type of an enum
	// (KindEnum): members carry this underlying type (V1
	// enumElementType, e.g. EResUI's element is CustomUIAssetID).
	ElementType *ast.DomainType
	// Init is the graph field initializer (KindField), used to infer
	// the field type when Domain is nil (name = value form).
	Init ast.Expr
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
type modKey struct {
	tier   Tier
	module string
}

type Index struct {
	symbols      map[SymbolID]*Symbol
	sorted       []*Symbol // cached deterministic order (built once)
	byModule     map[modKey][]*Symbol
	byModuleName map[modNameKey][]*Symbol
	moduleTiers  map[string]Tier
	byOwnerName  map[ownerKey][]*Symbol
	byName       map[string][]*Symbol
	compBases    map[string][]string
	nominalBase  map[string]*Symbol
	editor       *toolchain.EditorSnapshot
	files        []*FileInfo
	byID         map[contract.FileID]*FileInfo
	byPath       map[string]*FileInfo // project path -> info
	byFile       map[contract.FileID][]*Symbol
	mirror       *toolchain.Mirror
	roles        map[OperandRole][]SymbolID
}

// buildIndexes constructs lookup indexes over the finished symbol
// set. Resolution must stay O(1)-ish per query: scanning all
// symbols per resolve made whole-corpus checking quadratic.
// registerEditorSnapshot merges the EditorGen snapshot into
// TierEditor symbols: snapshot-only components/events are registered
// fresh, JSON-carried (local) enum values merge into header enums
// (conflicts are a duplicate diagnostic), and positive enum/component
// IDs attach as EditorID.
func (ix *Index) registerEditorSnapshot(diags *[]contract.Diagnostic) {
	e := ix.editor
	if e == nil {
		return
	}
	for _, file := range contract.SortedKeys(e.ComponentsByFile) {
		for _, name := range contract.SortedKeys(e.ComponentsByFile[file]) {
			id := SymbolID{Tier: TierEditor, Module: file, Kind: KindComponent, Name: name}
			if existing, ok := ix.symbols[id]; ok {
				if existing.EditorID == 0 {
					existing.EditorID = int64(e.ComponentsByFile[file][name])
				}
				continue
			}
			sym := &Symbol{ID: id, EditorID: int64(e.ComponentsByFile[file][name])}
			for _, member := range contract.SortedKeys(e.PropsByComponent[name]) {
				sym.Fields = append(sym.Fields, ast.FieldDecl{Name: member})
			}
			ix.symbols[id] = sym
		}
	}
	for _, site := range contract.SortedKeys(e.Enums) {
		file, name, _ := strings.Cut(site, "\x00")
		id := SymbolID{Tier: TierEditor, Module: file, Kind: KindEnum, Name: name}
		if existing, ok := ix.symbols[id]; ok {
			ix.mergeEditorEnumValues(existing, e.Enums[site], diags)
			continue
		}
		sym := &Symbol{ID: id}
		for _, member := range contract.SortedKeys(e.Enums[site]) {
			v := e.Enums[site][member]
			sym.EnumMembers = append(sym.EnumMembers, ast.EnumMember{Name: member, Value: literalFromEnumValue(v)})
		}
		ix.symbols[id] = sym
	}
	for name, eid := range e.EnumIDs {
		for _, sym := range ix.symbols {
			if sym.ID.Kind == KindEnum && sym.ID.Tier == TierEditor && sym.ID.Name == name && sym.EditorID == 0 {
				sym.EditorID = int64(eid)
			}
		}
	}
	for _, site := range contract.SortedKeys(e.Events) {
		file, name, _ := strings.Cut(site, "\x00")
		id := SymbolID{Tier: TierEditor, Module: file, Kind: KindEvent, Name: name}
		if _, ok := ix.symbols[id]; !ok {
			ix.symbols[id] = &Symbol{ID: id, EditorID: int64(e.Events[site].ID)}
		}
	}
}

func (ix *Index) mergeEditorEnumValues(sym *Symbol, items map[string]toolchain.EditorEnumValue, diags *[]contract.Diagnostic) {
	for _, member := range contract.SortedKeys(items) {
		it := items[member]
		found := false
		for i := range sym.EnumMembers {
			if sym.EnumMembers[i].Name != member {
				continue
			}
			found = true
			mem := &sym.EnumMembers[i]
			if mem.Value == nil {
				mem.Value = literalFromEnumValue(it)
			} else if literalKey(mem.Value) != enumValueKey(it) {
				*diags = append(*diags, ix.diag(contract.RuleSemaDuplicateDecl, sym.Span,
					fmt.Sprintf("editor enum %s member %s value conflicts with snapshot", sym.ID.Name, member)))
			}
			break
		}
		if !found {
			sym.EnumMembers = append(sym.EnumMembers, ast.EnumMember{Name: member, Value: literalFromEnumValue(it)})
		}
	}
}

func literalFromEnumValue(v toolchain.EditorEnumValue) ast.Expr {
	if v.IsString {
		return &ast.LiteralExpr{Kind: ast.LitString, Text: strconv.Quote(v.Str)}
	}
	return &ast.LiteralExpr{Kind: ast.LitInt, Text: strconv.FormatInt(v.Integer, 10)}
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

func enumValueKey(v toolchain.EditorEnumValue) string {
	if v.IsString {
		return "s:" + v.Str
	}
	return "n:" + strconv.FormatInt(v.Integer, 10)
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
	ix.byModule = map[modKey][]*Symbol{}
	ids := ix.sortedIDs()
	ix.sorted = make([]*Symbol, 0, len(ids))
	for _, id := range ids {
		sym := ix.symbols[id]
		ix.sorted = append(ix.sorted, sym)
		mk := modNameKey{tier: id.Tier, module: id.Module, name: id.Name}
		ix.byModuleName[mk] = append(ix.byModuleName[mk], sym)
		ok := ownerKey{module: id.Module, owner: id.Owner, name: id.Name}
		ix.byOwnerName[ok] = append(ix.byOwnerName[ok], sym)
		ix.byName[id.Name] = append(ix.byName[id.Name], sym)
		mk2 := modKey{tier: id.Tier, module: id.Module}
		ix.byModule[mk2] = append(ix.byModule[mk2], sym)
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
		byFile:  map[contract.FileID][]*Symbol{},
		roles:   map[OperandRole][]SymbolID{},
	}
	var diags []contract.Diagnostic
	if gen != nil {
		ix.mirror = gen.Mirror
		ix.editor = gen.Editor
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
		ix.registerEditorSnapshot(&diags)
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
	if sym.FileID != 0 {
		ix.byFile[sym.FileID] = append(ix.byFile[sym.FileID], sym)
	}
}
