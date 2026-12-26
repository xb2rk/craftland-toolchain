package resolve

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
)

// Origin identifies where a declaration came from. The numeric order is the
// canonical registration order (assets before libraries before EditorGen).
type Origin uint8

const (
	OriginAsset Origin = iota + 1
	OriginLibrary
	OriginEditorGen
)

// FileInput is one parsed file paired with its origin and project-relative path.
type FileInput struct {
	Path   string
	Origin Origin
	File   *ast.File
}

// SymbolKey is a typed identity before numeric ID allocation.
type SymbolKey struct {
	Origin Origin
	Owner  string
	Name   string
	Kind   ast.DeclKind
}

// Symbol is one indexed declaration with its interned ID and source span.
type Symbol struct {
	ID   contract.SymbolID
	Key  SymbolKey
	File string
	Span contract.Span
}

// Index is an immutable, order-independent symbol table.
type Index struct {
	symbols    []Symbol
	byKey      map[SymbolKey]contract.SymbolID
	byFile     map[string][]contract.SymbolID
	fileOrigin map[string]Origin
	origPath   map[string]string
	names      map[string]uint32
	checksum   [32]byte
}

// NewIndex registers all declarations in canonical (Origin, Path) order.
// Duplicate declarations in the same (origin, owner, name, kind) fail closed,
// while duplicate events across files remain for the semantic phase to decide.
func NewIndex(inputs []FileInput) (*Index, []contract.Diagnostic) {
	sorted := append([]FileInput(nil), inputs...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Origin != sorted[j].Origin {
			return sorted[i].Origin < sorted[j].Origin
		}
		return normPath(sorted[i].Path) < normPath(sorted[j].Path)
	})
	idx := &Index{
		byKey:      make(map[SymbolKey]contract.SymbolID),
		byFile:     make(map[string][]contract.SymbolID),
		fileOrigin: make(map[string]Origin),
		origPath:   make(map[string]string),
		names:      make(map[string]uint32),
	}
	collector := &diag.Collector{}
	for _, in := range sorted {
		if in.File == nil {
			continue
		}
		idx.fileOrigin[normPath(in.Path)] = in.Origin
		idx.origPath[normPath(in.Path)] = in.Path
		for _, d := range in.File.Decls {
			registerDecl(idx, collector, in, "", d)
		}
	}
	idx.computeChecksum()
	return idx, collector.Sorted()
}

func registerDecl(idx *Index, c *diag.Collector, in FileInput, owner string, d ast.Decl) {
	if d == nil {
		return
	}
	var name string
	var kind ast.DeclKind
	var span contract.Span
	fileScoped := false
	switch v := d.(type) {
	case *ast.ImportDecl:
		return // imports are resolved per unit, not declared symbols
	case *ast.EnumDecl:
		name, kind, span = v.Name, ast.DeclEnum, v.Span
	case *ast.DefineDecl:
		name, kind, span = v.Name, ast.DeclDefine, v.Span
	case *ast.FuncDecl:
		name, kind, span = v.Name, ast.DeclFunc, v.Span
	case *ast.EventDecl:
		name, kind, span = v.Name, ast.DeclEvent, v.Span
		fileScoped = true // signature equivalence is decided in bind
	case *ast.GraphDecl:
		name, kind, span = v.Name, ast.DeclGraph, v.Span
		for _, child := range v.Decls {
			registerDecl(idx, c, in, v.Name, child)
		}
	case *ast.FieldDecl:
		name, kind, span = v.Name, ast.DeclField, v.Span
	}
	key := SymbolKey{Origin: in.Origin, Owner: owner, Name: name, Kind: kind}
	if _, exists := idx.byKey[key]; exists {
		_ = c.Add(contract.Diagnostic{
			Code: contract.DiagDuplicateDeclaration, Severity: contract.SeverityError,
			Phase: contract.PhaseResolve, Span: span,
			Message: fmt.Sprintf("duplicate %s %q", kind, name),
		})
		return
	}
	if fileScoped {
		// Distinct files may declare the same event; key remains unique by file
		// while keeping a deterministic global ID.
		key.Owner = owner + "\x00" + normPath(in.Path)
	}
	id := contract.SymbolID(len(idx.symbols) + 1)
	sym := Symbol{ID: id, Key: key, File: normPath(in.Path), Span: span}
	idx.symbols = append(idx.symbols, sym)
	idx.byKey[key] = id
	idx.byFile[normPath(in.Path)] = append(idx.byFile[normPath(in.Path)], id)
	nameID, ok := idx.names[name]
	if !ok {
		nameID = uint32(len(idx.names) + 1)
		idx.names[name] = nameID
	}
	_ = nameID
}

func (idx *Index) computeChecksum() {
	h := sha256.New()
	for _, sym := range idx.symbols {
		var prefix [13]byte
		prefix[0] = byte(sym.Key.Origin)
		binary.BigEndian.PutUint64(prefix[1:9], uint64(sym.ID))
		binary.BigEndian.PutUint32(prefix[9:13], uint32(sym.Key.Kind))
		_, _ = h.Write(prefix[:])
		writeString(h, sym.Key.Owner)
		writeString(h, sym.Key.Name)
		writeString(h, sym.File)
	}
	copy(idx.checksum[:], h.Sum(nil))
}

// Checksum is the canonical digest of all registered symbols.
func (idx *Index) Checksum() string { return hex.EncodeToString(idx.checksum[:]) }

// SymbolCount is the number of registered declarations.
func (idx *Index) SymbolCount() int { return len(idx.symbols) }

// Symbol returns a registered symbol by its typed key.
func (idx *Index) Symbol(key SymbolKey) (Symbol, bool) {
	id, ok := idx.byKey[key]
	if !ok {
		return Symbol{}, false
	}
	return idx.symbols[id-1], true
}

func writeString(h interface{ Write([]byte) (int, error) }, s string) {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(s)))
	_, _ = h.Write(n[:])
	_, _ = h.Write([]byte(s))
}

func normPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	return strings.ToLower(strings.TrimPrefix(p, "./"))
}
