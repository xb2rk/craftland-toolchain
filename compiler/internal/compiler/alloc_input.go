package compiler

import "craftland/compiler/internal/alloc"

// allocIndexOf adapts the pipeline ProjectIndex to the allocator input.
// The allocator depends only on the indexed files and their order.
func allocIndexOf(idx *ProjectIndex) alloc.Index {
	return alloc.Index{Files: idx.Files, Order: idx.Order}
}

// allocEditorOf extracts the editor-derived allocation inputs from the
// editor snapshot. A nil snapshot yields nil (editor-less allocation).
func allocEditorOf(e *editorSnapshot) *alloc.Editor {
	if e == nil {
		return nil
	}
	out := &alloc.Editor{Reserved: e.reserved, TupleAssembly: e.contract.TupleAssembly}
	if e.profile != nil {
		out.Floor = e.profile.Profile.Floor
	}
	return out
}
