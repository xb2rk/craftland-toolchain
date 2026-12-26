package resolve

import (
	"path"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
)

// ImportRef is a resolved import edge with typed origin and target path.
type ImportRef struct {
	Alias        string
	TargetFile   string
	TargetOrigin Origin
	Span         contract.Span
}

// SymbolRef binds a declaration occurrence to its interned symbol ID.
type SymbolRef struct {
	ID   contract.SymbolID
	Key  SymbolKey
	Span contract.Span
}

// ResolvedUnit is the resolution result for one file.
type ResolvedUnit struct {
	File    FileInput
	Symbols []SymbolRef
	Imports []ImportRef
}

// ResolveUnit resolves imports and returns the file's symbol references.
func ResolveUnit(in FileInput, idx *Index) (ResolvedUnit, []contract.Diagnostic) {
	unit := ResolvedUnit{File: in}
	c := &diag.Collector{}
	for _, id := range idx.byFile[normPath(in.Path)] {
		sym := idx.symbols[id-1]
		unit.Symbols = append(unit.Symbols, SymbolRef{ID: sym.ID, Key: sym.Key, Span: sym.Span})
	}
	if in.File == nil {
		return unit, c.Sorted()
	}
	for _, d := range in.File.Decls {
		imp, ok := d.(*ast.ImportDecl)
		if !ok {
			continue
		}
		target, origin, code, msg := idx.resolveImport(imp.Path, normPath(in.Path))
		if code != contract.DiagUnknown {
			_ = c.Add(contract.Diagnostic{
				Code: code, Severity: contract.SeverityError, Phase: contract.PhaseResolve,
				Span: imp.Span, Message: msg,
			})
			continue
		}
		unit.Imports = append(unit.Imports, ImportRef{
			Alias: imp.Alias, TargetFile: target, TargetOrigin: origin, Span: imp.Span,
		})
	}
	return unit, c.Sorted()
}

func (idx *Index) resolveImport(spec, fromFile string) (string, Origin, contract.DiagCode, string) {
	norm := normPath(spec)
	// Exact match (relative to current file directory or project root).
	candidates := []string{norm}
	if !strings.HasPrefix(norm, "./") && !strings.Contains(norm, "/") {
		dir := path.Dir(fromFile)
		if dir != "." && dir != "/" {
			candidates = append(candidates, normPath(dir+"/"+spec))
		}
	}
	for _, cand := range candidates {
		if origin, ok := idx.fileOrigin[cand]; ok {
			if cand == fromFile {
				return "", 0, contract.DiagImportCycle, "self-import " + spec
			}
			return idx.origPath[cand], origin, contract.DiagUnknown, ""
		}
	}
	// Basename match (e.g. "StdLibrary.fcc" from library root).
	base := path.Base(norm)
	var match string
	var matchOrigin Origin
	count := 0
	for file, origin := range idx.fileOrigin {
		if file == fromFile || path.Base(file) != base {
			continue
		}
		match, matchOrigin = file, origin
		count++
	}
	switch {
	case count == 1:
		return idx.origPath[match], matchOrigin, contract.DiagUnknown, ""
	case count > 1:
		return "", 0, contract.DiagDuplicateDeclaration, "ambiguous import basename " + base
	default:
		return "", 0, contract.DiagMissingImport, "unresolved import " + spec
	}
}
