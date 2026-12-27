// BindingKey vocabulary lives in internal/bind (S6): the bind zone owns
// key construction so emitter, allocator and comparator share builders.
// These aliases keep the backend package surface stable.
package backend

import "craftland/compiler/internal/bind"

// BindingKey is an alias for bind.BindingKey.
type BindingKey = bind.BindingKey

// Key builders re-exported from the bind zone.
var (
	FuncDerivedAllocatorKey   = bind.FuncDerivedAllocatorKey
	FuncDeclAllocatorKey      = bind.FuncDeclAllocatorKey
	EntityRuntimeAllocatorKey = bind.EntityRuntimeAllocatorKey
	FuncDerivedBindingName    = bind.FuncDerivedBindingName
	FuncDerivedBindingKey     = bind.FuncDerivedBindingKey
	FuncDeclBindingKey        = bind.FuncDeclBindingKey
	EntityRuntimeBindingKey   = bind.EntityRuntimeBindingKey
)
