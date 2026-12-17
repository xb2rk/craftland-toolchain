package generation

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"craftland/compiler/internal/compwire"
)

// Declaration is the declaration parser type owned by this package; the
// parser stays testable against the shipped toolchain libraries without
// depending on the compiler engine.

func declarations(owner string, data []byte) map[string][]Declaration {
	return Declarations(owner, data)
}

type APIEntry struct {
	ID          uint64
	Owner, Name string
	Signatures  []Declaration
}
type Registry struct {
	Types, Events, Enums map[uint64]string
	TypeAliases          map[uint64][]string
	APIIDs               map[uint64]bool
	Properties           map[int64][]string
	APIs                 map[string]APIEntry
	Roles                map[string]OperandRole
}

// APIKey is the registry API map key for one builtin API ID/name pair.
func APIKey(id uint64, name string) string { return U64s(id) + "|" + name }

// U64s formats v in decimal. (Moved from internal/wrapper
// graphpair_interface.go with the registry; the wrapper aliases it
// as u64s.)
func U64s(v uint64) string { return strconv.FormatUint(v, 10) }
func HarvestRegistry(files map[string][]byte, mirror []byte, p Compatibility) (Registry, error) {
	type symbol struct {
		ID   int64
		Name string
	}
	var doc struct {
		FileSpaces []struct {
			Path   string
			Symbol struct {
				Components []struct {
					ID    int64
					Name  string
					Props []symbol
				}
				Events, APIs, Enums []symbol
			}
		}
	}
	r := Registry{Enums: map[uint64]string{}, TypeAliases: map[uint64][]string{}, APIIDs: map[uint64]bool{}, Types: map[uint64]string{}, Events: map[uint64]string{}, Properties: map[int64][]string{}, APIs: map[string]APIEntry{}, Roles: map[string]OperandRole{}}
	if err := json.Unmarshal(mirror, &doc); err != nil {
		return r, err
	}
	put := func(index map[uint64]string, id int64, name string) {
		if id < 0 || name == "" {
			return
		}
		k := uint64(id)
		if prev, ok := index[k]; ok && prev != name {
			name = ""
		}
		index[k] = name
	}
	for _, space := range doc.FileSpaces {
		owner := strings.ReplaceAll(space.Path, "\\", "/")
		decls := declarations(owner, files[owner])
		for _, v := range space.Symbol.Components {
			put(r.Types, v.ID, v.Name)
			if v.ID >= 0 && v.Name != "" {
				r.TypeAliases[uint64(v.ID)] = append(r.TypeAliases[uint64(v.ID)], v.Name)
			}
			for _, prop := range v.Props {
				r.Properties[prop.ID] = append(r.Properties[prop.ID], v.Name+"."+prop.Name)
			}
		}
		for _, e := range space.Symbol.Enums {
			put(r.Enums, e.ID, e.Name)
		}
		for _, e := range space.Symbol.Events {
			put(r.Events, e.ID, e.Name)
		}
		for _, a := range space.Symbol.APIs {
			if a.ID <= 0 || a.Name == "" {
				continue
			}
			r.APIIDs[uint64(a.ID)] = true
			key := APIKey(uint64(a.ID), a.Name)
			candidate := APIEntry{uint64(a.ID), owner, a.Name, decls[a.Name]}
			if old, dup := r.APIs[key]; dup && old.Owner != owner {
				candidate = APIEntry{}
			}
			r.APIs[key] = candidate
		}
	}
	for id, name := range r.Types {
		if name == "" {
			delete(r.Types, id)
		}
	}
	for _, a := range r.APIs {
		role, approved := p.Roles[a.Name]
		if !approved {
			continue
		}
		if role.Position < 0 {
			return r, fmt.Errorf("invalid operand position")
		}
		switch role.Space {
		case "event":
			if len(a.Signatures) == 0 {
				return r, fmt.Errorf("missing event declaration %s", a.Name)
			}
			for _, d := range a.Signatures {
				if role.Position >= len(d.Params) || d.Params[role.Position] != "EventID" {
					return r, fmt.Errorf("event signature drift %s", a.Name)
				}
			}
		case "prop": // dedicated compiler codegen, verified by the binding probe
		default:
			return r, fmt.Errorf("unsupported operand space")
		}
		r.Roles[a.Name] = role
	}
	if len(r.Roles) != len(p.Roles) || len(r.Types) == 0 || len(r.APIs) == 0 {
		return r, fmt.Errorf("incomplete builtin registry")
	}
	return r, nil
}

// The registry accessors below are the pin boundary: production pins
// exactly one immutable generation context per invocation
// (runProfiled, CAS before any worker starts), so helpers that already
// hold the context use its methods, while deep callers without one
// (canon/transform/walk visitors) go through the delegating package
// functions. A nil context fails closed everywhere except protectedID,
// where unpinned means "protect everything".
func (c *Context) ScalarNames() map[uint64]string {
	if c == nil {
		return map[uint64]string{}
	}
	return c.Registry.Types
}

func (c *Context) Roles() map[string]OperandRole {
	if c == nil {
		return map[string]OperandRole{}
	}
	return c.Registry.Roles
}

func (c *Context) RoleOf(f *compwire.Msg) OperandRole {
	name := strings.TrimPrefix(compwire.MsgStr(f, compwire.FuncCallerFieldName), "Invoke ")
	name = strings.TrimPrefix(name, "Entity.")
	return c.Roles()[name]
}

func (c *Context) OperandSpace(f *compwire.Msg, i int) string {
	role := c.RoleOf(f)
	if role.Position == i {
		return role.Space
	}
	return ""
}

// A registered compiler has a reserved domain below the allocator floor.
// The interval from the floor to UIDSeed may contain editor-owned partials
// that still require owner and manifest checks, never blanket identity.
func (c *Context) ReservedID(id uint64) bool {
	if c == nil {
		return false
	}
	return id < c.Profile.Floor
}

func (c *Context) StableOperand(space string, id uint64) bool {
	if int64(id) < 0 || id == 0 {
		return true
	}
	if c == nil {
		return false
	}
	switch space {
	case "event":
		_, declared := c.Registry.Events[id]
		return declared
	case "prop":
		return len(c.Registry.Properties[int64(id)]) > 0
	case "sigtype":
		return c.Registry.APIIDs[id]
	default:
		return len(c.Registry.TypeAliases[id]) > 0 || c.Registry.Enums[id] != ""
	}
}

// Editor symbols below the staged effective seed must not be translated
// between two different numbers by positional pairing.
func (c *Context) ProtectedID(id uint64) bool {
	if c == nil {
		return true
	}
	return id < max(c.Symbol.Seed, c.Profile.Floor)
}

// A declaration on both sides supplies the alias. A bare ID is never
// sufficient to pick one of multiple names for an owner.
func (c *Context) OwnerMatches(owner uint64, name string) bool {
	if name == "" || c == nil {
		return false
	}
	return slices.Contains(c.Registry.TypeAliases[owner], name)
}

// BuiltinScalarTypeNames is the exported alias for the generated
// builtinScalarTypeNames table (builtin_types.go): the table itself
// is generated, this alias is the wrapper-facing accessor.
var BuiltinScalarTypeNames = builtinScalarTypeNames
