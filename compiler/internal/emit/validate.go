package emit

import (
	"fmt"

	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/carrier"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
)

// loadBuiltinSymbol loads the builtin mirror through the loader and
// applies the pipeline-owned pin validations (carrier scalars and
// intrinsics) fail-closed. The loader itself performs no validation.
func LoadBuiltinSymbol(path string) (*loader.BuiltinSymbol, error) {
	bs, err := loader.LoadBuiltinSymbol(path)
	if err != nil {
		return nil, err
	}
	if err := ValidateBuiltinScalars(bs); err != nil {
		return nil, err
	}
	if err := ValidateIntrinsics(bs); err != nil {
		return nil, err
	}
	return bs, nil
}

// Scalar mirror pins (including the Component/EventID/Property
// identity types) live in exactly one place: the carrier registry,
// whose pin IDs come from the dialect descriptor (carrier.ForDescriptor
// in the pinned compile path; the legacy OB56 table otherwise). This
// file previously carried a second copy of the pin table — deleted
// in R1 so descriptor data is the single source of truth.

func ValidateIntrinsics(bs *loader.BuiltinSymbol) error {
	for family, spec := range bind.CollectionAPIs {
		lib, present := bs.APIsByFile[spec.Library]
		if !present {
			continue
		}
		for _, name := range []string{spec.Read, spec.Write} {
			if lib[name] == 0 {
				return fmt.Errorf("builtin intrinsic %s.%s missing from pinned mirror (family %s)", spec.Library, name, family)
			}
		}
		for _, cand := range bs.Callables[spec.Read] {
			if cand.File == spec.Library && !bind.CallableMatchesSignature(cand, spec.ReadParams, spec.ReadReturn) {
				return fmt.Errorf("builtin intrinsic %s.%s signature drifted from stock native signature (family %s)", spec.Library, spec.Read, family)
			}
		}
		for _, cand := range bs.Callables[spec.Write] {
			if cand.File == spec.Library && !bind.CallableMatchesSignature(cand, spec.WriteParams, spec.WriteReturn) {
				return fmt.Errorf("builtin intrinsic %s.%s signature drifted from stock native signature (family %s)", spec.Library, spec.Write, family)
			}
		}
	}
	if lib, present := bs.APIsByFile["Math.fcc"]; present {
		for typ, spec := range bind.VectorExpressions {
			names := []string{spec.Constructor}
			for _, axis := range spec.Axes {
				names = append(names, axis.Read, axis.Write)
			}
			for _, name := range spec.Binary {
				names = append(names, name)
			}
			for _, name := range names {
				if lib[name] == 0 {
					return fmt.Errorf("builtin intrinsic Math.fcc.%s missing from pinned mirror (type %s)", name, typ)
				}
			}
		}
	}
	return nil
}

func ValidateBuiltinScalars(bs *loader.BuiltinSymbol) error {
	if bs == nil {
		return fmt.Errorf("builtin symbol is nil")
	}
	return carrier.Table.ValidatePins(bs.TypesByName)
}

func OperandRolesFor(bs *loader.BuiltinSymbol, roles map[string]generation.OperandRole) (map[uint64]generation.OperandRole, error) {
	res := map[uint64]generation.OperandRole{}
	found := map[string]bool{}
	for _, apis := range bs.APIsByFile {
		for name, id := range apis {
			if role, ok := roles[name]; ok {
				if (role.Space != "prop" && role.Space != "event") || role.Position < 0 {
					return nil, fmt.Errorf("unsupported operand role for %s", name)
				}
				if old, found := res[id]; found && old != role {
					return nil, fmt.Errorf("conflicting operand roles for API %d", id)
				}
				res[id] = role
				found[name] = true
			}
		}
	}
	for name := range roles {
		if !found[name] {
			return nil, fmt.Errorf("builtin mirror missing API role %q", name)
		}
	}
	return res, nil
}
