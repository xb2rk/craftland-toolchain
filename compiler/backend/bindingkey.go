package backend

import "craftland/compiler/internal/bind"

// BindingKey is the shared identity for stock-vs-candidate ID binding and for
// derived-type allocation. It is structural (space + kind + canonical name),
// never a display spelling. Callers build keys; allocators/comparators consume
// them. This is the S1 seam for replacing per-ID-kind witness passes.
type BindingKey struct {
	Space bind.IDSpace // compwire ID space: type/func/field/graph/...
	Kind  string       // semantic kind: func, func-decl, entity, generic, event, ...
	Name  string       // canonical name in that space/kind
}

func (k BindingKey) String() string { return string(k.Space) + "\x00" + k.Kind + "\x00" + k.Name }

// FuncDerivedAllocatorKey is the allocator key passed to internType for
// anonymous func-typed values (inline signatures). Format is REA/stock-shape
// derived via functionResultClass/signatureIdentity.
func FuncDerivedAllocatorKey(class string) string { return class }

// FuncDeclAllocatorKey is the allocator key for named func declarations.
func FuncDeclAllocatorKey(file, name string) string {
	return "runtime:func-declaration:" + file + ":" + name
}

// EntityRuntimeAllocatorKey is the allocator key for runtime entity graph types.
func EntityRuntimeAllocatorKey(file, name string) string {
	return "runtime:entity:" + file + "#" + name
}

// FuncDerivedBindingName is the type-space binding name used by comparator
// witness maps for a derived func class.
func FuncDerivedBindingName(class string) string { return "struct:" + class }

func FuncDerivedBindingKey(class string) BindingKey {
	return BindingKey{Space: bind.TypeSpace, Kind: "func", Name: FuncDerivedBindingName(class)}
}

func FuncDeclBindingKey(file, name string) BindingKey {
	return BindingKey{Space: bind.TypeSpace, Kind: "func-decl", Name: "struct:" + FuncDeclAllocatorKey(file, name)}
}

func EntityRuntimeBindingKey(file, name string) BindingKey {
	return BindingKey{Space: bind.TypeSpace, Kind: "entity", Name: "struct:" + EntityRuntimeAllocatorKey(file, name)}
}
