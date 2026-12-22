package bind

import (
	"encoding/json"
	"fmt"
)

// BindingKey is the shared identity for stock-vs-candidate ID binding and for
// derived-type allocation. It is structural (space + kind + canonical name),
// never a display spelling. Callers build keys; allocators/comparators consume
// them through BindKey. This vocabulary lives in the bind zone so emitter,
// allocator and comparator all build keys the same way (S6).
type BindingKey struct {
	Space IDSpace // compwire ID space: type/func/field/graph/...
	Kind  string  // semantic kind: func, func-decl, entity, generic, event, ...
	Name  string  // canonical name in that space/kind
}

func (k BindingKey) String() string { return string(k.Space) + "\x00" + k.Kind + "\x00" + k.Name }

// BindKey applies one binding key to an ID table: the single point where
// comparator/witness passes turn a structural key into a name binding.
func BindKey(ids Bindings, key BindingKey, id uint64) error {
	return ids.Bind(key.Space, id, key.Name)
}

// NamedBindingKey wraps an authoritative name (editor/builtin registry
// names that need no derivation) as a key.
func NamedBindingKey(space IDSpace, kind, name string) BindingKey {
	return BindingKey{Space: space, Kind: kind, Name: name}
}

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
	return BindingKey{Space: TypeSpace, Kind: "func", Name: FuncDerivedBindingName(class)}
}

func FuncDeclBindingKey(file, name string) BindingKey {
	return BindingKey{Space: TypeSpace, Kind: "func-decl", Name: "struct:" + FuncDeclAllocatorKey(file, name)}
}

func EntityRuntimeBindingKey(file, name string) BindingKey {
	return BindingKey{Space: TypeSpace, Kind: "entity", Name: "struct:" + EntityRuntimeAllocatorKey(file, name)}
}

// EventShapeBindingKey names an anonymous derived event-parameter type
// by its canonical shape key.
func EventShapeBindingKey(shapeKind, shapeKey string) BindingKey {
	return BindingKey{Space: TypeSpace, Kind: shapeKind, Name: "struct:" + shapeKey}
}

// GenericTypeBindingKey names an assembly generic type by family and
// argument names.
func GenericTypeBindingKey(family string, parts []string) BindingKey {
	sig, _ := json.Marshal(parts)
	return BindingKey{Space: TypeSpace, Kind: "generic", Name: "struct:" + family + string(sig)}
}

// ReceiverBindingKey names the runtime receiver type
// singletons (thisEntity / globalEntity) used by the receiver witness.
func ReceiverBindingKey(global bool) BindingKey {
	if global {
		return BindingKey{Space: TypeSpace, Kind: "receiver", Name: "struct:runtime:globalEntity"}
	}
	return BindingKey{Space: TypeSpace, Kind: "receiver", Name: "struct:runtime:thisEntity"}
}

// LocalTypeBindingKey names a graph-local type by its semantic scope
// key (function/rule + local identity, D-046 Option B).
func LocalTypeBindingKey(key string) BindingKey {
	return BindingKey{Space: TypeSpace, Kind: "local-type", Name: "struct:localtype:" + key}
}

// FuncReturnBindingKey names a FuncCaller return type paired across
// stock/candidate by call opcode and callee name. The stock ID remains
// part of the name for cross-graph uniqueness (see bindReturnTypesByCallOp).
func FuncReturnBindingKey(op uint64, name string, stockID uint64) BindingKey {
	return BindingKey{Space: TypeSpace, Kind: "func-return", Name: fmt.Sprintf("struct:ret:%d:%s:%d", op, name, stockID)}
}
