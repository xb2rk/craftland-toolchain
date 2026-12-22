package loader

import "craftland/compiler/internal/syntax"

// ListenerSignature is one event listener declaration: the file that
// declares it, its stable ID, parameter types and platform gate.
type ListenerSignature struct {
	Module   string
	ID       uint64
	Params   []syntax.Param
	Platform string
}
