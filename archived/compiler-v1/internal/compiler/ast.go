package compiler

// Source-tree helpers and declaration builders for the FCG front end.
// The index model types themselves live in internal/syntax (V2-3a).

import (
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/syntax"
)

// ProjectIndex is the pipeline view of the project index: the syntax
// data plus pipeline-owned state (profile, declaration registry
// installed by bundle assembly).
type ProjectIndex struct {
	syntax.ProjectIndex
	profile      *emit.Profile
	declarations *bind.DeclarationRegistry
}
