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

// Pinned builtin scalar IDs for OB56 1.14.0 (BuiltinSymbol Components
// in StdLibrary.fcc). These constants are the expected ABI values;
// validateBuiltinScalars derives the actual IDs from the pinned
// mirror on every load/decode and fails closed on drift instead of
// silently renumbering the wire format (audit B-01). Vector2, Color
// and Component are optional because the minimal hermetic fixture
// omits them; when present their IDs must still match.
const (
	scalarObject   = 0
	scalarBool     = 2
	scalarInt      = 3
	scalarFloat    = 4
	scalarString   = 5
	scalarVector3  = 6
	scalarVector2  = 159
	scalarColor    = 87 // StdLibrary component Color
	scalarInt64    = 108
	componentBase  = 164
	scalarTypeID   = 1027 // StdLibrary Type (identity type)
	scalarEventID  = 358  // StdLibrary EventID (identity type)
	scalarProperty = 180  // StdLibrary Property (identity type)
	enumBaseInt    = scalarInt
)

// pinnedScalars holds the mirror pins that are not carrier descriptors
// (carrier pins live on the descriptors, D-050, and are validated by
// carriers.validatePins). Component is optional for the minimal hermetic
// fixture; EventID/Property are identity types whose mirror IDs drive
// enum boxing, also optional there, pinned when present.
var pinnedScalars = []struct {
	name     string
	id       uint64
	required bool
}{
	{"Component", componentBase, false},
	{"EventID", scalarEventID, false},
	{"Property", scalarProperty, false},
}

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
	if err := carrier.Table.ValidatePins(bs.TypesByName); err != nil {
		return err
	}
	for _, s := range pinnedScalars {
		id, ok := bs.TypesByName[s.name]
		if !ok {
			if s.required {
				return fmt.Errorf("builtin scalar %q missing from pinned mirror", s.name)
			}
			continue
		}
		if id != s.id {
			return fmt.Errorf("builtin scalar %q id=%d, want pinned OB56 id=%d", s.name, id, s.id)
		}
	}
	return nil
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
