package assembly

import (
	"bytes"
	"errors"
	"slices"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/wire"
)

// BindAssemblyGenerics validates the generic declarations
// (UgcType declare=dialect.AssemblyGenericDeclare) carried by
// emitted assemblies and binds each generic ID to its canonical
// name (List<int>, Map<int,float>, ...), porting V1
// emit/tuple.go BindAssemblyGenerics validation semantics:
//
//   - conflicting declarations for one ID (different encodings)
//     fail;
//   - erased family declarations (List<object>=1,
//     Map<object,object>=216) must be bare family rows;
//   - undeclared or cyclic generic arguments fail;
//   - List declarations must not carry a second argument;
//   - unknown family tags fail.
//
// The V1 original also mutated bind.Bindings via BindKey so
// later operand naming could resolve generic keys to IDs. This
// port is pure (matching the frozen-allocator boundary): it
// returns the completed id->name table for the caller to merge,
// and checks family+parts -> ID consistency internally.
// Drift recorded in FEATURE-MATRIX bundle-write.
func BindAssemblyGenerics(asms []emit.EmittedAssembly, text map[uint64]string) (map[uint64]string, *contract.Bag) {
	bag := &contract.Bag{}
	out := map[uint64]string{}
	for id, name := range text {
		out[id] = name
	}
	diag := func(format string, args ...any) {
		bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, format, args...)
	}

	generics := map[uint64]*wire.Msg{}
	for _, a := range asms {
		if a.Msg == nil {
			continue
		}
		tree := a.Msg.GetMessage(wire.Assembly_CustomTypeMap)
		for _, t := range tree.GetMessages(wire.TypeTree_TypeMap) {
			declare, _ := t.GetVar(wire.UgcType_Declare)
			id, _ := t.GetVar(wire.UgcType_ID)
			if declare != dialect.AssemblyGenericDeclare {
				continue
			}
			if other := generics[id]; other != nil &&
				!bytes.Equal(wire.EncodeMsg(t), wire.EncodeMsg(other)) {
				diag("conflicting assembly generic type %d", id)
				continue
			}
			generics[id] = t
		}
	}

	// Erased generic carriers: assembly-level family declarations
	// whose arguments are all "object" (fixed contract IDs).
	erased := map[uint64]struct {
		name  string
		parts []string
	}{
		dialect.AssemblyFamilyList: {"List", []string{"object"}},
		dialect.AssemblyFamilyMap:  {"Map", []string{"object", "object"}},
	}
	// family+parts name -> ID, the pure BindKey consistency check.
	boundKeys := map[string]uint64{}
	bindName := func(id uint64, family string, parts []string) (string, error) {
		name := family + "<" + strings.Join(parts, ",") + ">"
		if prev, dup := boundKeys[name]; dup && prev != id {
			diag("generic binding %s conflicts for IDs %d and %d", name, prev, id)
			return "", errBind
		}
		boundKeys[name] = id
		out[id] = name
		return name, nil
	}

	active := map[uint64]bool{}
	var bind func(id uint64) (string, error)
	bind = func(id uint64) (string, error) {
		if id == 0 {
			return "object", nil
		}
		t := generics[id]
		if erasedEntry, ok := erased[id]; ok {
			if t != nil {
				tag, _ := t.GetVar(wire.UgcType_GenericsID)
				a, _ := t.GetVar(wire.UgcType_T0ID)
				b, _ := t.GetVar(wire.UgcType_T1ID)
				if tag != id || a != 0 || b != 0 {
					diag("invalid erased generic declaration %d", id)
					return "", errBind
				}
			}
			return bindName(id, erasedEntry.name, erasedEntry.parts)
		}
		if t == nil || out[id] != "" {
			if name := out[id]; name != "" {
				return name, nil
			}
			diag("undeclared generic argument %d", id)
			return "", errBind
		}
		if active[id] {
			diag("cyclic assembly generic %d", id)
			return "", errBind
		}
		active[id] = true
		defer delete(active, id)
		tag, _ := t.GetVar(wire.UgcType_GenericsID)
		a, _ := t.GetVar(wire.UgcType_T0ID)
		part, err := bind(a)
		if err != nil {
			return "", err
		}
		family, parts := "List", []string{part}
		switch tag {
		case dialect.AssemblyFamilyList:
			if len(t.Values(wire.UgcType_T1ID)) > 0 {
				if _, present := t.GetVar(wire.UgcType_T1ID); present {
					diag("unexpected second List argument %d", id)
					return "", errBind
				}
			}
		case dialect.AssemblyFamilyMap:
			b, _ := t.GetVar(wire.UgcType_T1ID)
			value, err := bind(b)
			if err != nil {
				return "", err
			}
			family, parts = "Map", append(parts, value)
		default:
			diag("unknown assembly generic family %d", tag)
			return "", errBind
		}
		return bindName(id, family, parts)
	}
	for id := range erased {
		if _, err := bind(id); err != nil {
			// Diag already recorded; keep binding the rest so
			// one bad erasable does not hide others.
			continue
		}
	}
	// Deterministic order: failure sets must not depend on map
	// iteration (parity smoke hashes diagnostics).
	ids := make([]uint64, 0, len(generics))
	for id := range generics {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		_, _ = bind(id)
	}
	return out, bag
}

var errBind = errors.New("assembly generic binding failed")
