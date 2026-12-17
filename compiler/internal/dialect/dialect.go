// Package dialect owns the reviewed, data-driven description of one
// compiler/Studio generation. Adding a compiler version means adding a
// descriptor and fixtures; the compiler engine itself stays version-agnostic.
package dialect

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"

	"craftland/compiler/internal/generation"
)

//go:embed profiles.json
var profilesJSON []byte

// OB56DialectID is the reviewed stock 1.14.0 dialect identifier.
const OB56DialectID = "ob56-1.14.0"

// CompilerDialect is the canonical name for a reviewed descriptor.
type CompilerDialect = Descriptor

// Features are reviewed emitter capabilities for a compiler toolchain.
// A false/unknown feature keeps the wrapper on stock direct fallback.
type Features struct {
	TupleAssembly   bool `json:"TupleAssembly"`
	EnforcePlatform bool `json:"EnforcePlatform"`
	IndexedUpdate   bool `json:"IndexedUpdate"`
}

// EnumValue is one implicit element-enum member value captured offline from
// the reviewed stock compiler. It replaces runtime process probing.
type EnumValue struct {
	Name      string `json:"name,omitempty"`
	Integer   int64  `json:"integer,omitempty"`
	String    string `json:"string,omitempty"`
	IsString  bool   `json:"isString,omitempty"`
	LocalType uint64 `json:"localType,omitempty"`
}

// Descriptor describes one reviewed compiler dialect.
type Descriptor struct {
	ID                 string                   `json:"ID"`
	CompilerVersion    string                   `json:"CompilerVersion"`
	GrammarVersion     string                   `json:"GrammarVersion"`
	Profile            generation.Compatibility `json:"Profile"`
	Features           Features                 `json:"Features"`
	ImplicitEnumValues map[string]EnumValue     `json:"ImplicitEnumValues,omitempty"`
}

var (
	loadOnce sync.Once
	loaded   []Descriptor
	loadErr  error
)

func load() ([]Descriptor, error) {
	loadOnce.Do(func() {
		var list []Descriptor
		if err := json.Unmarshal(profilesJSON, &list); err != nil {
			loadErr = fmt.Errorf("decode dialect profiles: %w", err)
			return
		}
		if len(list) == 0 {
			loadErr = fmt.Errorf("dialect profiles are empty")
			return
		}
		for i := range list {
			if err := Validate(list[i]); err != nil {
				loadErr = fmt.Errorf("profile %d: %w", i, err)
				return
			}
		}
		loaded = list
	})
	return loaded, loadErr
}

// Validate checks a descriptor for the invariants required before compilation.
func Validate(d Descriptor) error {
	if strings.TrimSpace(d.ID) == "" {
		return fmt.Errorf("missing dialect ID")
	}
	if strings.TrimSpace(d.CompilerVersion) == "" {
		return fmt.Errorf("%s: missing compiler version", d.ID)
	}
	if strings.TrimSpace(d.GrammarVersion) == "" {
		return fmt.Errorf("%s: missing grammar version", d.ID)
	}
	p := d.Profile
	if p.Adapter != "fcc-v1" || p.Schema == "" || p.Floor == 0 {
		return fmt.Errorf("%s: incomplete compatibility profile", d.ID)
	}
	for name, h := range map[string]string{
		"compiler": p.Toolchain.Compiler, "libraries": p.Toolchain.Libraries, "mirror": p.Toolchain.Mirror,
	} {
		if len(h) != 64 || strings.ToLower(h) != h || strings.Trim(h, "0123456789abcdef") != "" {
			return fmt.Errorf("%s: invalid %s hash", d.ID, name)
		}
	}
	if len(p.Roles) == 0 {
		return fmt.Errorf("%s: missing operand roles", d.ID)
	}
	return nil
}

// All returns a defensive copy of all reviewed descriptors.
func All() ([]Descriptor, error) {
	list, err := load()
	if err != nil {
		return nil, err
	}
	out := make([]Descriptor, len(list))
	for i, d := range list {
		out[i] = cloneDescriptor(d)
	}
	return out, nil
}

// Profiles returns the compatibility profiles consumed by
// generation.NewGenerationFromProfiles.
func Profiles() ([]generation.Compatibility, error) {
	list, err := load()
	if err != nil {
		return nil, err
	}
	out := make([]generation.Compatibility, len(list))
	for i, d := range list {
		out[i] = d.Profile
	}
	return out, nil
}

// DescriptorFor finds the descriptor matching a pinned generation profile.
func DescriptorFor(p generation.Compatibility) (*Descriptor, error) {
	list, err := load()
	if err != nil {
		return nil, err
	}
	var match *Descriptor
	for i := range list {
		if sameProfile(list[i].Profile, p) {
			if match != nil {
				return nil, fmt.Errorf("ambiguous dialect profile for toolchain %s", p.Toolchain.Compiler)
			}
			d := cloneDescriptor(list[i])
			match = &d
		}
	}
	if match == nil {
		return nil, fmt.Errorf("unreviewed compiler dialect (%s)", p.Toolchain.Compiler)
	}
	return match, nil
}

// LookupImplicitEnum returns the offline-captured value for an implicit
// element enum member key (for example "VFXType.FrozenGrenade").
func LookupImplicitEnum(d *Descriptor, key string) (EnumValue, bool) {
	if d == nil {
		return EnumValue{}, false
	}
	v, ok := d.ImplicitEnumValues[key]
	return v, ok
}

func sameProfile(a, b generation.Compatibility) bool {
	return a.Toolchain == b.Toolchain &&
		a.Version == b.Version &&
		a.Schema == b.Schema &&
		a.Adapter == b.Adapter &&
		a.Floor == b.Floor &&
		reflect.DeepEqual(a.Roles, b.Roles)
}

func cloneDescriptor(d Descriptor) Descriptor {
	out := d
	out.Profile.Roles = maps.Clone(d.Profile.Roles)
	out.ImplicitEnumValues = maps.Clone(d.ImplicitEnumValues)
	return out
}
