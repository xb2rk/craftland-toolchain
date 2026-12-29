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

func withGenerics(deps emit.Deps, gens map[string][]uint64) emit.Deps {
	deps.Generics = gens
	return deps
}

func keysOf(m map[string][]uint64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestPreRegisterGenericsMatchesEncode pins the generic
// pre-pass: the derived generic IDs session pre-registers for
// Types.fcc are exactly the IDs the encoded assembly
// declares — the interned List<int> behind View.Scores and
// the erased List family entry behind View.Bag.
func TestPreRegisterGenericsMatchesEncode(t *testing.T) {
	p := runAsmPipeline(t, nil)
	ed := &toolchain.EditorSnapshot{Contract: toolchain.DefaultEditorContract()}
	deps := emit.Deps{
		Alloc: p.al, Reg: p.reg, Mirror: asmMirror(), Editor: ed,
		GraphID: assembly.GraphIDFunc(ed), DisplayPath: assembly.DisplayPathFunc(),
	}
	gens := emit.PreRegisterGenerics(p.files, deps)
	var ids []uint64
	for path, list := range gens {
		if strings.HasSuffix(path, "Types.fcc") {
			ids = list
		}
	}
	if len(ids) == 0 {
		t.Fatalf("no pre-registered generics for Types.fcc (paths=%v)", keysOf(gens))
	}
	seen := map[uint64]bool{}
	for _, id := range ids {
		if seen[id] {
			t.Errorf("generic ID %d pre-registered twice", id)
		}
		seen[id] = true
	}
	if !seen[dialect.AssemblyFamilyList] {
		t.Errorf("erased List family %d missing from pre-pass %v", dialect.AssemblyFamilyList, ids)
	}
	// The Scores prop type emitted today must be pre-registered:
	// derive it from the pipeline's own assembly output.
	out, bag := emit.EmitAssemblies(p.files, withGenerics(deps, gens))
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
		if !seen[st] {
			t.Errorf("Scores derived ID %d not in pre-pass %v", st, ids)
		}
		// And the declaration entry must exist in the tree.
		found := false
		for _, m := range tree.GetMessages(wire.TypeTree_TypeMap) {
			if d, _ := m.GetVar(wire.UgcType_Declare); d != dialect.AssemblyGenericDeclare {
				continue
			}
			if id, _ := m.GetVar(wire.UgcType_ID); id == st {
				found = true
			}
		}
		if !found {
			t.Errorf("generic declaration for derived ID %d missing from assembly", st)
		}
	}
	if !foundAsm {
		t.Fatal("no Types.fcc assembly emitted")
	}
	// Gate: without the tuple-assembly contract the pre-pass
	// returns no registrations at all.
	off := deps
	off.Editor = &toolchain.EditorSnapshot{}
	if got := emit.PreRegisterGenerics(p.files, off); len(got) != 0 {
		t.Errorf("pre-pass with TupleAssembly off = %v, want empty", got)
	}
}
