package session

import (
	"strings"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/sema"
)

// returnOracle adapts the compile's own registry to parity's
// return-class witness interface (D7, after V1
// CompileForParity's ParitySourceData): the class tables are
// harvested once from the same registry that produced the
// bundle, so harnesses never rebuild a second registry to bind
// derived returns. Class keys are allocator-independent
// semantic strings, so they agree across registries built from
// the same generation — but the same-compile harvest removes
// the duplicate-construction drift surface entirely.
type returnOracle struct {
	builtin  map[uint64]string
	declared map[string]string
}

func newReturnOracle(reg *sema.Registry) returnOracle {
	declared := map[string]string{}
	for k, v := range reg.DeclaredReturnClasses() {
		path, name, _ := strings.Cut(k, "\x00")
		declared[assembly.DisplayPath(path)+"\x00"+name] = v
	}
	return returnOracle{builtin: reg.BuiltinReturnClasses(), declared: declared}
}

func (o returnOracle) BuiltinReturnClass(op uint64) (string, bool) {
	v, ok := o.builtin[op]
	return v, ok
}

func (o returnOracle) DeclaredReturnClass(fileKey, name string) (string, bool) {
	v, ok := o.declared[fileKey+"\x00"+name]
	return v, ok
}
