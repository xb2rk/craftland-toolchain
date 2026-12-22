package compiler

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
)

// allocIndexOf adapts the pipeline ProjectIndex to the allocator input.
// The allocator depends only on the indexed files and their order.
func allocIndexOf(idx *ProjectIndex) alloc.Index {
	return alloc.Index{Files: idx.Files, Order: idx.Order}
}

// bindIndexOf adapts the pipeline ProjectIndex to the bind view.
func bindIndexOf(idx *ProjectIndex) *bind.Index {
	if idx == nil {
		return nil
	}
	return &bind.Index{Files: idx.Files, Order: idx.Order, Declarations: idx.declarations}
}

// allocEditorOf extracts the editor-derived allocation inputs from the
// editor snapshot. A nil snapshot yields nil (editor-less allocation).
func allocEditorOf(e *loader.EditorSnapshot) *alloc.Editor {
	if e == nil {
		return nil
	}
	out := &alloc.Editor{Reserved: e.Reserved, TupleAssembly: e.Contract.TupleAssembly}
	if e.Profile != nil {
		out.Floor = e.Profile.Profile.Floor
	}
	return out
}

// graphCacheInterface returns the emit-facing graph cache, or nil
// when caching is disabled (typed-nil safe).
func graphCacheInterface(c *incremental.GraphCache) emit.GraphCache {
	if c == nil {
		return nil
	}
	return c
}
