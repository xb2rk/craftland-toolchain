package sema_test

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// entityMatrixRegistry builds a minimal registry with one symbol
// per (kind, origin) cell the entity-return decision must cover:
// project component/graph/enum/define, builtin component/enum
// (mirror-joined), builtin Entity/Global singletons, and an
// editor component (snapshot-joined). It returns the registry
// and a node usable as a CheckResult key.
func entityMatrixRegistry(t *testing.T, withEditor bool) (*sema.Registry, ast.Node) {
	t.Helper()
	bag := &contract.Bag{}
	parse := func(path, src string) *ast.File {
		return parser.ParseFile(source.File{Path: path, Bytes: []byte(src)}, bag)
	}
	project := []*ast.File{
		parse("project/A.fcc", "component Widget {\n\tTitle string\n}\n\nenum Mood {\n\tOn = 1\n}\n\ndefine Animal: object\n"),
		parse("project/G.fcg", "graph Lib {\n}\n"),
	}
	builtin := []*ast.File{
		parse("Lib.fcc", "component Gadget {\n}\n\ncomponent Entity {\n}\n\ncomponent Global {\n}\n\nenum BEnum {\n\tOn = 1\n}\n"),
	}
	var ed *toolchain.EditorSnapshot
	var editor []*ast.File
	if withEditor {
		editor = []*ast.File{parse("Editor.fcc", "component EditorComp {\n}\n")}
		ed = &toolchain.EditorSnapshot{
			UIDSeed:    200000,
			Reserved:   map[dialect.ID]bool{},
			Components: map[string]dialect.ID{"EditorComp": 777001},
		}
	}
	reg := sema.Build(project, builtin, editor, ed)
	reg.AttachMirror(&toolchain.Mirror{
		TypesByName: map[string]dialect.ID{"Entity": 10, "Global": 11, "Gadget": 555},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"Lib.fcc": {
				"Gadget": {Name: "Gadget", ID: 555},
				"Entity": {Name: "Entity", ID: 10},
				"Global": {Name: "Global", ID: 11},
			},
		},
	})
	if bag.HasErrors() {
		t.Fatalf("matrix fixture parse errors: %v", bag.Items()[0].Message)
	}
	return reg, project[0]
}

func targetHandle(t *testing.T, reg *sema.Registry, name string, origin sema.Origin) sema.TypeHandle {
	t.Helper()
	for _, s := range reg.Symbols() {
		if s.ID.Name == name && s.ID.Origin == origin {
			return sema.TypeHandle{Class: sema.TypeNamed, Payload: &sema.NamedTypePayload{Target: s.ID}}
		}
	}
	t.Fatalf("symbol %s/%s not in registry", origin, name)
	return sema.TypeHandle{}
}

func entityOf(arg sema.TypeHandle) sema.TypeHandle {
	return sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{arg})
}

// TestEntityReturnClassMatrix pins the entity<T> return-class
// decision over the full Kind x Origin grid (D2 exhaustiveness):
// project component/graph key by module#name, builtin/editor
// components by joined wire ID, the Entity/Global singletons by
// wire identity (not name), everything else has no class.
func TestEntityReturnClassMatrix(t *testing.T) {
	reg, _ := entityMatrixRegistry(t, true)
	cases := []struct {
		desc string
		h    sema.TypeHandle
		want string
		ok   bool
	}{
		{"project component", entityOf(targetHandle(t, reg, "Widget", sema.OriginProject)), "runtime:entity:project/A.fcc#Widget", true},
		{"project graph", entityOf(targetHandle(t, reg, "Lib", sema.OriginProject)), "runtime:entity:project/G.fcg#Lib", true},
		{"builtin component", entityOf(targetHandle(t, reg, "Gadget", sema.OriginBuiltin)), "runtime:entity:555", true},
		{"builtin Entity singleton", entityOf(targetHandle(t, reg, "Entity", sema.OriginBuiltin)), "runtime:thisEntity", true},
		{"builtin Global singleton", entityOf(targetHandle(t, reg, "Global", sema.OriginBuiltin)), "runtime:globalEntity", true},
		{"editor component", entityOf(targetHandle(t, reg, "EditorComp", sema.OriginEditor)), "runtime:entity:777001", true},
		{"project enum", entityOf(targetHandle(t, reg, "Mood", sema.OriginProject)), "", false},
		{"builtin enum", entityOf(targetHandle(t, reg, "BEnum", sema.OriginBuiltin)), "", false},
		{"project define", entityOf(targetHandle(t, reg, "Animal", sema.OriginProject)), "", false},
		{"bare entity", sema.GenericType(dialect.FamilyEntity, nil), "", false},
	}
	for _, c := range cases {
		key, ok := reg.ReturnClassKey(c.h)
		if ok != c.ok || key != c.want {
			t.Errorf("%s: ReturnClassKey = %q,%v, want %q,%v", c.desc, key, ok, c.want, c.ok)
		}
	}

	// Without an editor tier the whole entity-return projection
	// is gated off (V1), even for project components.
	noEd, _ := entityMatrixRegistry(t, false)
	key, ok := noEd.ReturnClassKey(entityOf(targetHandle(t, noEd, "Widget", sema.OriginProject)))
	if ok || key != "" {
		t.Errorf("no-editor entity<Widget> class = %q,%v, want gated off", key, ok)
	}
}

// TestEntityReturnPreInternedByInternWalk pins the A-UIW fix at
// sema level: the return projection's derived key must be
// interned by InternDerivedTypes (which now resolves full
// TypeIDs per visited handle), so a post-freeze TypeIDs call
// returns the derived return ID instead of silently falling
// back to storage with a MissingTypes record.
func TestEntityReturnPreInternedByInternWalk(t *testing.T) {
	reg, node := entityMatrixRegistry(t, true)
	h := entityOf(targetHandle(t, reg, "Gadget", sema.OriginBuiltin))

	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	res := &sema.CheckResult{ByNode: map[ast.Node]sema.Resolved{
		node: {Type: h, HasType: true},
	}}
	reg.InternDerivedTypes(res, al)
	al.FreezeTypes()

	set := reg.TypeIDs(h, al)
	if !set.HasReturn || set.Return == 0 || set.Return == set.Storage {
		t.Errorf("entity<Gadget> Return = %d (storage %d), want interned derived return ID", set.Return, set.Storage)
	}
	if missing := al.MissingTypes(); len(missing) != 0 {
		t.Errorf("MissingTypes after intern walk = %v, want none", missing)
	}
}
