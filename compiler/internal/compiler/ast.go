package compiler

// Source-tree helpers and declaration builders for the FCG front end.
// The index model types themselves live in internal/syntax (V2-3a).

import (
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/syntax"
)

// ProjectIndex is the pipeline view of the project index: the syntax
// data plus pipeline-owned state (profile, declaration registry
// installed by bundle assembly).
type ProjectIndex struct {
	syntax.ProjectIndex
	profile      *bundleProfile
	declarations *bind.DeclarationRegistry
}

// Transition wrappers over syntax.Node (V2-1b, D-049). Production call
// sites migrated from the legacy gnode tree to syntax.Node in this slice;
// these thin helpers keep the established call shapes until slice V2-3
// moves bind into its own package and calls the syntax methods directly.
// Deletion gate: no call sites outside this file's consumers in bind
// remain — grep for these names in production must reach zero (definitions
// here excepted) before this block is deleted.
func findChild(n *syntax.Node, k syntax.Kind) *syntax.Node { return n.FindChild(k) }

func findChildren(n *syntax.Node, k syntax.Kind) []*syntax.Node { return n.FindChildren(k) }

func allChan0(n *syntax.Node) []*syntax.Node { return n.Chan0Tokens() }

func tokTextJoined(n *syntax.Node) string { return n.TokenText() }

func hashNode(n *syntax.Node) string { return n.Hash() }

func identOf(n *syntax.Node) string { return n.IdentText() }

func domainTypeName(dt *syntax.Node) string { return syntax.DomainTypeName(dt) }

func typeNameOf(t *syntax.Node) string { return syntax.TypeNameOf(t) }
