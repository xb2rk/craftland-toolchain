package sema

import (
	"path/filepath"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/builtin"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/parser"
)

// Origin is the provenance layer of one declaration. Precedence is fixed:
// mirror > EditorGen > headers > project (OB56 §3.1).
type Origin uint8

const (
	OriginMirror Origin = iota + 1
	OriginEditorGen
	OriginHeader
	OriginProject
)

// DeclKind is the closed set of declarable symbols.
type DeclKind uint8

const (
	DeclEnum DeclKind = iota + 1
	DeclComponent
	DeclTuple
	DeclAlias
	DeclDefine
	DeclFunc
	DeclEvent
	DeclGraph
	DeclField
	DeclDerived
)

// Platform is the execution side a declaration is restricted to
// ([platform_server]/[platform_client] decorators, GRAMMAR §4.1).
type Platform uint8

const (
	PlatformAny Platform = iota
	PlatformServer
	PlatformClient
)

func platformOf(decorators []ast.Decorator) Platform {
	for _, d := range decorators {
		switch d.Name {
		case "platform_server":
			return PlatformServer
		case "platform_client":
			return PlatformClient
		}
	}
	return PlatformAny
}

func readOnlyOf(decorators []ast.Decorator) bool {
	for _, d := range decorators {
		if d.Name == "readonly" {
			return true
		}
	}
	return false
}

func notNullOf(decorators []ast.Decorator) bool {
	for _, d := range decorators {
		if d.Name == "notnull" {
			return true
		}
	}
	return false
}

// Input is one already-read source file handed to BuildRegistry by the adapter.
// sema performs no filesystem IO.
type Input struct {
	Path  string
	Bytes []byte
}

// ParamRef is one resolved parameter of a callable signature. Type is a
// structured AST reference; no AST node leaks into the signature contract.
type ParamRef struct {
	Name    string
	Type    ast.TypeRef
	IsOut   bool
	Default *ast.LitExpr
}

// CallSignature is the resolved signature of one callable (OB56 §3.2).
// Result is a structured AST type reference; nil means void/async.
type CallSignature struct {
	Owner    string
	Name     string
	Params   []ParamRef
	Result   *ast.TypeRef
	Async    bool
	Builtin  bool
	Platform Platform
}

// ResultKey renders the result spelling for equality comparisons only.
func (s CallSignature) ResultKey() string {
	if s.Result == nil {
		return ""
	}
	return typeSpelling(*s.Result)
}

// PropertyRef is one registered component/tuple/graph field with its
// resolved type and restrictions.
type PropertyRef struct {
	Owner    string
	Name     string
	Type     ast.TypeRef
	Origin   Origin
	ReadOnly bool
	Platform Platform
	ID       uint64
}

// Registry is the immutable four-layer declaration registry of one
// compilation snapshot (OB56 §3.1: mirror > EditorGen > headers > project).
// It is built once from the single-read Generation inputs and shared by all
// Binder instances; no per-diagnostic mutation occurs after construction.
type Registry struct {
	Mirror        *builtin.Index
	Types         map[string]TypeInfo                 // name -> resolved carrier/ID
	Decls         map[string][]DeclRef                // name -> all declarations
	Properties    map[string]PropertyRef              // "owner.field" -> field
	Calls         map[string]map[string]CallSignature // owner -> func -> signature
	Callables     map[string]bool
	Events        map[string]bool
	ImportAliases map[string]map[string]string // source path -> alias -> graph name
	EnumItems     map[string]map[string]ElementValue
	EnumBases     map[string]string // enum -> storage carrier
	EnumElements  map[string]string // enum -> [element T] target type
	Implicit      map[string]map[string]dialect.ImplicitEnumValue
	EditorTypes   map[string]uint64 // EditorGen symbol IDs
	EditorGraphs  map[string]bool
	GraphNames    map[string]string // base file stem -> graph name
}

// DeclRef is one declaration at one site with its provenance.
type DeclRef struct {
	Origin   Origin
	Module   string
	Owner    string
	Name     string
	Kind     DeclKind
	Site     contract.Span
	ID       uint64
	Storage  string
	Type     ast.TypeRef
	ReadOnly bool
	NotNull  bool
	Platform Platform
}

// TypeInfo is the resolved carrier/identity of one named type.
type TypeInfo struct {
	ID         uint64
	Name       string
	Kind       DeclKind
	Storage    string
	Fixed      bool
	LiteralInt bool
	Func       *FuncSig
	Ref        *TypeRef // structured resolved type, when known (collections/funcpoints)
}

// EditorEnums is the typed view of the EditorGen ambient scope implemented by
// Index (V1 bind/enum.go:11-14).
func BuildRegistry(mirror *builtin.Index, implicit map[string]map[string]dialect.ImplicitEnumValue, libraries, editorGen, project []Input, fixedTypes map[string]uint64) (*Registry, error) {
	ix := &Registry{
		Mirror:        mirror,
		Types:         map[string]TypeInfo{},
		Decls:         map[string][]DeclRef{},
		Properties:    map[string]PropertyRef{},
		Calls:         map[string]map[string]CallSignature{},
		Callables:     map[string]bool{},
		Events:        map[string]bool{},
		ImportAliases: map[string]map[string]string{},
		EnumItems:     map[string]map[string]ElementValue{},
		EnumBases:     map[string]string{},
		EnumElements:  map[string]string{},
		Implicit:      implicit,
		EditorTypes:   map[string]uint64{},
		EditorGraphs:  map[string]bool{},
		GraphNames:    map[string]string{},
	}
	if mirror != nil {
		for name, id := range mirror.TypesByName {
			ix.Types[name] = TypeInfo{ID: id, Name: name, Kind: DeclComponent, Storage: ScalarStorage(name), Fixed: true}
		}
		for name, id := range mirror.EnumsByName {
			if id == 0 {
				continue
			}
			ix.Types[name] = TypeInfo{ID: id, Name: name, Kind: DeclEnum, Storage: scalarStorageFromEnum(mirror, name), Fixed: true}
		}
		for name, items := range mirror.EnumItems {
			m := make(map[string]ElementValue, len(items))
			for mem, s := range items {
				m[mem] = ElementValue{Kind: ElementString, Str: s}
			}
			ix.EnumItems[name] = m
		}
		for _, apis := range mirror.APIsByFile {
			for name := range apis {
				ix.Callables[name] = true
				// Real signatures (with params) come from the parsed .fcc
				// headers in layer 3; mirror placeholders without params must
				// not shadow them as call candidates.
			}
		}
		for _, evs := range mirror.EventsByFile {
			for name := range evs {
				ix.Events[name] = true
				ix.Callables[name] = true
			}
		}
	}
	for name, id := range fixedTypes {
		if ti, ok := ix.Types[name]; ok {
			ti.ID, ti.Fixed = id, true
			ix.Types[name] = ti
		} else {
			ix.Types[name] = TypeInfo{ID: id, Name: name, Kind: DeclEnum, Fixed: true}
		}
	}

	// Layer 2: EditorGen ambient scope.
	if err := ix.loadEditorGen(editorGen); err != nil {
		return nil, err
	}

	// Layer 3: pinned toolchain library headers (48 .fcc).
	for _, in := range libraries {
		pf, diags := parser.Parse(in.Bytes, 1)
		if len(diags) != 0 || pf == nil {
			continue
		}
		owner := strings.TrimSuffix(filepath.Base(in.Path), filepath.Ext(in.Path))
		ix.recordFile(pf.Decls, OriginMirror, owner)
	}

	// Layer 4: project headers and graph files.
	for _, in := range project {
		pf, diags := parser.Parse(in.Bytes, 1)
		if len(diags) != 0 || pf == nil {
			continue
		}
		origin := OriginProject
		if strings.EqualFold(filepath.Ext(in.Path), ".fcc") {
			origin = OriginHeader
		}
		ix.recordFile(pf.Decls, origin, filepath.Base(in.Path))
		if name := graphNameOf(pf); name != "" {
			ix.GraphNames[name] = name
		}
		aliases := map[string]string{}
		for _, d := range pf.Decls {
			var target, alias string
			switch v := d.(type) {
			case *ast.ImportDecl:
				target, alias = v.Path, v.Alias
			case *ast.ImportPartDecl:
				target, alias = v.Path, v.Alias
			}
			if target == "" || alias == "" {
				continue
			}
			stem := strings.TrimSuffix(filepath.Base(target), filepath.Ext(target))
			if graph, ok := ix.GraphNames[stem]; ok {
				aliases[alias] = graph
			}
		}
		if len(aliases) > 0 {
			ix.ImportAliases[in.Path] = aliases
		}
	}
	ix.resolveAliases()
	// Populate structured refs once at build time so assignability never
	// needs to re-split type spellings later. Recompute unconditionally:
	// record-time refs are plain and do not expand alias alternatives.
	for name, ti := range ix.Types {
		ref := ix.ParseTypeRef(ast.TypeRef{Name: name}, nil)
		ti.Ref = &ref
		ix.Types[name] = ti
	}
	return ix, nil
}
