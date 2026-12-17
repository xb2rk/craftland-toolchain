package compiler

import (
	"bytes"
	"context"
	"reflect"
	"testing"

	"craftland/compiler/contract"
)

func TestHermeticSymbolPhaseDeterministic(t *testing.T) {
	in, tc := hermeticFixture(t, "symbols")
	backend := NewBackendWithRegistry(tc.Registry)
	var base contract.VerifiedBundle
	for i, workers := range []int{1, 2, 4, 8, 1} {
		bundle, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: workers})
		if err != nil {
			t.Fatalf("workers=%d: %v", workers, err)
		}
		if !bundle.Validation.Valid {
			t.Fatalf("workers=%d: validation failed: %+v", workers, bundle.Validation)
		}
		if i == 0 {
			base = bundle
			continue
		}
		if bundle.Identity != base.Identity || !reflect.DeepEqual(bundle.Proof, base.Proof) {
			t.Fatalf("workers=%d: identity/proof changed", workers)
		}
		for name, want := range base.Files {
			if !bytes.Equal(bundle.Files[name], want) {
				t.Fatalf("workers=%d: file %s differs", workers, name)
			}
		}
	}
}

func TestFrozenTypeTableRejectsLateAllocation(t *testing.T) {
	a := &allocResult{
		SeedEff:  100,
		reserved: map[uint64]bool{},
		Types:    map[string]uint64{},
		Props:    map[string]uint64{},
		Events:   map[string]uint64{},
		derived:  map[string]derivedType{},
	}
	first := a.internType(`List["int"]`, "List", []uint64{scalarInt})
	if first == 0 {
		t.Fatal("internType returned zero before freeze")
	}
	a.freezeTypes()
	if got := a.internType(`List["int"]`, "List", []uint64{scalarInt}); got != first {
		t.Fatalf("frozen lookup = %d, want %d", got, first)
	}
	if got := a.internType("runtime:late", "entity", nil); got != 0 {
		t.Fatalf("late allocation = %d, want fail-closed zero", got)
	}
	if !a.missingTypes["runtime:late"] {
		t.Fatal("late allocation was not recorded for fail-closed diagnostics")
	}
}
