package emit_test

import (
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// TestAssemblyHeaderKindsCoverAllIRKinds pins emit-assembly's
// header handler table against ir.AllHeaderKinds (Phase 8R
// Inc3 exhaustiveness): a new HeaderKind without an assembly
// row fails here and in archguard.
func TestAssemblyHeaderKindsCoverAllIRKinds(t *testing.T) {
	got := emit.AssemblyHeaderKinds()
	want := ir.AllHeaderKinds()
	if len(got) != len(want) {
		t.Fatalf("AssemblyHeaderKinds = %d kinds, want %d (ir.AllHeaderKinds)", len(got), len(want))
	}
	seen := map[ir.HeaderKind]bool{}
	for _, k := range got {
		if seen[k] {
			t.Errorf("AssemblyHeaderKinds lists %d twice", k)
		}
		seen[k] = true
	}
	for _, k := range want {
		if !seen[k] {
			t.Errorf("emit assembly has no header row for ir.HeaderKind %d", k)
		}
	}
}

// TestGenericsCollectedAtEncode pins the internal generic
// collect (Phase 8R Inc9): EmitAssemblies itself declares
// the derived generics Types.fcc references — the interned
// List<int> behind View.Scores and the erased List family
// entry behind View.Bag — with no session pre-pass.
func TestGenericsCollectedAtEncode(t *testing.T) {
	p := runAsmPipeline(t, nil)
	ed := &toolchain.EditorSnapshot{Contract: toolchain.DefaultEditorContract()}
	p.reg.AttachMirror(asmMirror())
	p.reg.AttachAllocator(p.al)
	deps := emit.Deps{
		IntrinsicAPIs: emit.BuildIntrinsicAPIs(p.reg.APIID), HasEditor: true, TupleAssembly: ed.Contract.TupleAssembly,
		GraphID: assembly.GraphIDFunc(ed), DisplayPath: assembly.DisplayPathFunc(),
	}
	out, bag := emit.EmitAssemblies(p.files, deps, 0)
	if bag.HasErrors() {
		t.Fatalf("assembly diags: %v", bag.Items())
	}
	foundAsm := false
	for _, a := range out {
		if !strings.HasSuffix(a.Path, "Types.fcc") {
			continue
		}
		foundAsm = true
		tree := a.Msg.GetMessage(wire.Assembly_CustomTypeMap)
		scores := findProp(t, tree, "Scores")
		st, _ := scores.GetVar(wire.TypeProp_Type)
		if st == 0 || st == 1 {
			t.Fatalf("Scores type = %d, want interned List<int> ID", st)
		}
		// The declaration entries (Scores derived ID and the
		// erased List family) must exist in the tree, once each.
		counts := map[uint64]int{}
		for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
			if d, _ := m.GetVar(wire.UgcType_Declare); d != dialect.AssemblyGenericDeclare {
				continue
			}
			id, _ := m.GetVar(wire.UgcType_ID)
			counts[id]++
		}
		if counts[st] != 1 {
			t.Errorf("generic declaration for Scores derived ID %d appears %d times, want 1", st, counts[st])
		}
		if counts[dialect.AssemblyFamilyList] != 1 {
			t.Errorf("erased List family %d declarations = %d, want 1", dialect.AssemblyFamilyList, counts[dialect.AssemblyFamilyList])
		}
	}
	if !foundAsm {
		t.Fatal("no Types.fcc assembly emitted")
	}
	// Gate: without the tuple-assembly contract no generic
	// declarations are emitted at all.
	off := deps
	off.HasEditor, off.TupleAssembly = false, false
	outOff, bagOff := emit.EmitAssemblies(p.files, off, 0)
	if bagOff.HasErrors() {
		t.Fatalf("gate-off assembly diags: %v", bagOff.Items())
	}
	for _, a := range outOff {
		if !strings.HasSuffix(a.Path, "Types.fcc") {
			continue
		}
		tree := a.Msg.GetMessage(wire.Assembly_CustomTypeMap)
		if tree == nil {
			continue
		}
		for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
			if d, _ := m.GetVar(wire.UgcType_Declare); d == dialect.AssemblyGenericDeclare {
				t.Errorf("generic declaration emitted with TupleAssembly off: %+v", m)
			}
		}
	}
}
