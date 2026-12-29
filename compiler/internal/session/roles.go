package session

// Operand-role profile inference (V1 generation registry
// inferOperandRole): a builtin API whose signature carries an
// EventID- or PropID-typed parameter renumbers that operand
// per compilation, so graphRow and the validator must know
// which boxed-int64 parameter position carries the ID. The
// profile is keyed by the mirror API ID (the FuncCaller.Type
// value emit writes); conflicts fail closed.

import (
	"path"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/toolchain"
)

// InferRoles derives the opcode->role profile from parsed
// builtin library declarations joined with mirror API IDs.
// Files whose basename is absent from the mirror contribute
// nothing (their IDs are not pinned). A function declaring
// conflicting EventID/PropID positions across overloads is
// an error, never a guess.
func InferRoles(builtin []*ast.File, mirror *toolchain.Mirror, bag *contract.Bag) map[uint64]assembly.OperandRole {
	roles := map[uint64]assembly.OperandRole{}
	if mirror == nil {
		return roles
	}
	for _, f := range builtin {
		if f == nil {
			continue
		}
		apis, ok := mirror.APIsByFile[path.Base(f.Path)]
		if !ok {
			continue
		}
		for _, fn := range funcDeclsOf(f) {
			id, ok := apis[fn.name]
			if !ok || id < 0 {
				continue
			}
			var role assembly.OperandRole
			found := false
			for i, p := range fn.sig.Params {
				// Carrier identity, not name comparison
				// (Phase 8R Inc7): the param type name resolves
				// once through dialect's carrier table — the
				// single owned name->identity boundary — and
				// the dispatch compares builtin handles.
				if p.Type.Type.Kind != ast.TypeNamed {
					continue
				}
				row, ok := dialect.CarrierByName(p.Type.Type.Name)
				if !ok {
					continue
				}
				var space assembly.OperandSpace
				switch row.Type {
				case dialect.BuiltinEventID:
					space = assembly.SpaceEvent
				case dialect.BuiltinPropID:
					space = assembly.SpaceProp
				default:
					continue
				}
				cand := assembly.OperandRole{Space: space, Position: i}
				if found && cand != role {
					bag.Errorf(contract.RuleID("session.roles"), contract.PhaseSession, fn.nameSpan, "session: conflicting operand roles for API %s", fn.name)
					continue
				}
				role, found = cand, true
			}
			if !found {
				continue
			}
			key := uint64(id)
			if old, dup := roles[key]; dup && old != role {
				bag.Errorf(contract.RuleID("session.roles"), contract.PhaseSession, fn.nameSpan, "session: conflicting operand roles for API id %d", key)
				continue
			}
			roles[key] = role
		}
	}
	return roles
}

type funcSig struct {
	name     string
	nameSpan contract.Span
	sig      ast.Signature
}

// funcDeclsOf collects callable signatures from a builtin
// header (.fcc): top-level func headers and graph-body funcs.
func funcDeclsOf(f *ast.File) []funcSig {
	var out []funcSig
	var walkDecls func(decls []ast.Decl)
	walkDecls = func(decls []ast.Decl) {
		for _, d := range decls {
			switch decl := d.(type) {
			case *ast.FuncHeaderDecl:
				out = append(out, funcSig{decl.Name, decl.NameSpan, decl.Sig})
			case *ast.FuncDecl:
				out = append(out, funcSig{decl.Name, decl.NameSpan, decl.Sig})
			case *ast.GraphDecl:
				walkDecls(decl.Body)
			}
		}
	}
	walkDecls(f.HeaderDecls)
	if f.Graph != nil {
		walkDecls(f.Graph.Body)
	}
	return out
}
