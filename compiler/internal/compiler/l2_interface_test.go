package compiler

import (
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

func TestL2InterfaceDigestLogicBoundaryAndIdentitySensitivity(t *testing.T) {
	mkIndex := func(body, sig string, line int, extraImport bool) *ProjectIndex {
		fi := &syntax.FileIndex{
			Path: "G.fcg",
			// A graph declaration whose function BodyHash is logic-only but
			// whose signature and member position are part of the interface.
			Decls: []syntax.Decl{{
				Kind: "graph", Name: "G", IsStatic: true,
				Members: []syntax.Member{{
					Kind: "func", Name: "Run", SigHash: sig, BodyHash: body,
					Line: line, Col: 3, Params: []syntax.Param{{Name: "v", Type: "int", Line: 2, Col: 7}},
				}},
			}},
		}
		if extraImport {
			fi.Imports = []syntax.Import{{Alias: "Lib", Target: "./Lib.fcg"}}
		}
		return &ProjectIndex{Files: map[string]*syntax.FileIndex{"G.fcg": fi}, Order: []string{"G.fcg"}}
	}
	baseID := contract.BundleIdentity{
		Producer: contract.GeneratorName, ProducerVersion: contract.GeneratorVersion,
		SchemaVersion: contract.SchemaVersion, ValidatorVersion: contract.ValidatorVersion,
		DialectID: "d", CompilerHash: "c", LibrariesHash: "l", MirrorHash: "m",
		ProfileHash: "p", RegistryHash: "r", EditorStable: "es", EditorVolatile: "ev",
		Seed: 100017, EffectiveSeed: 100017, EditorGenDigest: "eg", EditorGenFileCount: 2,
	}
	e := &loader.EditorSnapshot{Contract: loader.EmitterContract{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true}, Files: map[string]string{"EditorGenSymbol.json": "s", "EditorGenLib.fcc": "l"}}
	al := alloc.NewAllocator(100017)
	asm := map[string][]byte{"A.fcc": []byte("asm")}
	roles := map[uint64]generation.OperandRole{7: {Space: "event", Position: 1}}
	digest := func(identity contract.BundleIdentity, idx *ProjectIndex) string {
		return emit.L2InterfaceDigest(identity, e, roles, bindIndexOf(idx), al, asm)
	}
	base := digest(baseID, mkIndex("body-1", "sig-1", 10, false))
	if got := digest(baseID, mkIndex("body-2", "sig-1", 10, false)); got != base {
		t.Fatal("logic-only BodyHash changed the interface digest")
	}
	changedIdx := []*ProjectIndex{
		mkIndex("body-1", "sig-2", 10, false),
		mkIndex("body-1", "sig-1", 11, false),
		mkIndex("body-1", "sig-1", 10, true),
	}
	for i, idx := range changedIdx {
		if got := digest(baseID, idx); got == base {
			t.Fatalf("interface mutation %d did not change the digest", i)
		}
	}
	mutations := []func(*contract.BundleIdentity){
		func(v *contract.BundleIdentity) { v.DialectID = "d2" },
		func(v *contract.BundleIdentity) { v.CompilerHash = "c2" },
		func(v *contract.BundleIdentity) { v.LibrariesHash = "l2" },
		func(v *contract.BundleIdentity) { v.MirrorHash = "m2" },
		func(v *contract.BundleIdentity) { v.ProfileHash = "p2" },
		func(v *contract.BundleIdentity) { v.RegistryHash = "r2" },
		func(v *contract.BundleIdentity) { v.EditorStable = "es2" },
		func(v *contract.BundleIdentity) { v.EditorVolatile = "ev2" },
		func(v *contract.BundleIdentity) { v.Seed = 100018 },
		func(v *contract.BundleIdentity) { v.EffectiveSeed = 100019 },
		func(v *contract.BundleIdentity) { v.Debug = true },
		func(v *contract.BundleIdentity) { v.Optimize = true },
		func(v *contract.BundleIdentity) { v.EditorGenDigest = "eg2" },
		func(v *contract.BundleIdentity) { v.EditorGenFileCount = 3 },
	}
	idx := mkIndex("body-1", "sig-1", 10, false)
	for i, mutate := range mutations {
		changed := baseID
		mutate(&changed)
		if got := digest(changed, idx); got == base {
			t.Fatalf("identity mutation %d did not change the interface digest", i)
		}
	}
	// Element witnesses and assembly interface bytes are also part of the key.
	al.ElementsTable()["VFXType.Thunder"] = alloc.EnumValue{Name: "Thunder", Str: "X", IsString: true, LocalType: 42}
	if digest(baseID, idx) == base {
		t.Fatal("element witness change did not change the interface digest")
	}
	_ = al.SetElementWitnesses(map[string]alloc.EnumValue{})
	asm["A.fcc"] = []byte("asm2")
	if digest(baseID, idx) == base {
		t.Fatal("assembly interface change did not change the interface digest")
	}
}
func TestL2PerGraphAssemblyDependencyDigest(t *testing.T) {
	asm := map[string][]byte{"A.fcc": []byte("asm-a"), "B.fcc": []byte("asm-b")}
	base := emit.L2AssemblyDepDigest(asm, []string{"A.fcc"})
	if base == "" {
		t.Fatal("expected non-empty dep digest")
	}
	if got := emit.L2AssemblyDepDigest(asm, []string{"A.fcc"}); got != base {
		t.Fatal("dep digest must be deterministic")
	}
	if got := emit.L2AssemblyDepDigest(asm, []string{"B.fcc"}); got == base {
		t.Fatal("different assembly import must change dep digest")
	}
	asm2 := map[string][]byte{"A.fcc": []byte("asm-a"), "B.fcc": []byte("asm-b-changed")}
	if got := emit.L2AssemblyDepDigest(asm2, []string{"A.fcc"}); got != base {
		t.Fatal("unrelated assembly change must not affect graph importing only A")
	}
	if got := emit.L2AssemblyDepDigest(asm2, []string{"B.fcc"}); got == emit.L2AssemblyDepDigest(asm, []string{"B.fcc"}) {
		t.Fatal("changed imported assembly must change dep digest")
	}
}
