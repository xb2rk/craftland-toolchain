// Package dialect owns the reviewed, data-driven description of one
// compiler/Studio generation. Adding a compiler version means adding a
// descriptor and fixtures; the compiler engine itself stays version-agnostic.
package dialect

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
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

// Descriptor describes one reviewed compiler dialect. Everything that
// varies per compiler generation lives here as data — opcode values,
// carrier mirror pins, wire schema ID, operand roles (in Profile) —
// so adding a generation means adding a descriptor plus fixtures,
// never editing emitter code. Go code owns behaviour by concept name;
// the descriptor owns the numeric values.
type Descriptor struct {
	ID                 string                   `json:"ID"`
	CompilerVersion    string                   `json:"CompilerVersion"`
	GrammarVersion     string                   `json:"GrammarVersion"`
	Profile            generation.Compatibility `json:"Profile"`
	Features           Features                 `json:"Features"`
	WireSchema         string                   `json:"WireSchema,omitempty"`
	Opcodes            map[string]uint64        `json:"Opcodes,omitempty"`
	CarrierPins        map[string]uint64        `json:"CarrierPins,omitempty"`
	ImplicitEnumValues map[string]EnumValue     `json:"ImplicitEnumValues,omitempty"`
}

// RequiredOpcodeNames are the FuncCaller opcode keys every reviewed
// descriptor must define. The bind package maps these names onto its
// OpcodeTable; a missing key is a descriptor bug caught at load time,
// never a silent zero on the wire.
var RequiredOpcodeNames = []string{
	"SetLocalVarByIndex", "GetLocalVarByIndex", "BitwiseCommon",
	"ProcessCtlIf", "ProcessCtlReturn", "CodeBlock", "InvokeLocalFunc",
	"Compare", "Arithmetic", "Not", "DefLocalVar",
	"SetSelfGraphProperty", "GetSelfGraphProperty",
	"InvokeFunctionValue", "StartFunctionValue",
	"ProcessCtlForIndex", "ProcessCtlBreak", "ProcessCtlContinue", "ProcessCtlWhile",
	"InvokeGraphFunc", "StartGraphFunc", "InvokeLocalFuncAsync", "ProcessCtlForRange",
	"SetGraphField", "GetGraphField", "ThisEntity", "GlobalEntity",
}

// RequiredCarrierPinNames are mirror-pin keys every reviewed
// descriptor must define (the scalar carriers whose IDs the wire
// format depends on). Optional pins (present in some mirrors) are
// validated by the carrier registry when present.
var RequiredCarrierPinNames = []string{
	"object", "bool", "int", "float", "string", "Vector3", "int64", "Type",
}

var (
	defaultOnce sync.Once
	defaultReg  *Registry
	defaultErr  error
)

// Registry is an immutable set of reviewed dialect descriptors. Production
// uses DefaultRegistry (embedded profiles.json); tests and tools can build a
// fixture registry with NewRegistry without mutating package state.
type Registry struct {
	descriptors []Descriptor
}

// NewRegistry validates and defensively copies a descriptor set.
func NewRegistry(list []Descriptor) (*Registry, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("dialect profiles are empty")
	}
	out := make([]Descriptor, len(list))
	ids := map[string]bool{}
	for i := range list {
		if err := Validate(list[i]); err != nil {
			return nil, fmt.Errorf("profile %d: %w", i, err)
		}
		if ids[list[i].ID] {
			return nil, fmt.Errorf("duplicate dialect ID %q", list[i].ID)
		}
		ids[list[i].ID] = true
		out[i] = cloneDescriptor(list[i])
	}
	return &Registry{descriptors: out}, nil
}

// LoadFile reads a reviewed descriptor list from a JSON file. The format is
// the same array used by the embedded profiles.json. Alternate reviewed
// toolchains can be pinned without rebuilding the compiler; validation and
// duplicate checks are identical to the embedded registry.
func LoadFile(path string) (*Registry, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("empty dialect profile path")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read dialect profiles: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var list []Descriptor
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("decode dialect profiles: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("decode dialect profiles: trailing data")
		}
		return nil, fmt.Errorf("decode dialect profiles: %w", err)
	}
	return NewRegistry(list)
}

// Select returns a registry containing only the descriptor with id. It is
// used by CLI/backend callers that pin an explicit dialect instead of
// matching the first profile by toolchain hashes.
func (r *Registry) Select(id string) (*Registry, error) {
	if r == nil {
		return nil, fmt.Errorf("nil dialect registry")
	}
	for _, d := range r.descriptors {
		if d.ID == id {
			return NewRegistry([]Descriptor{d})
		}
	}
	return nil, fmt.Errorf("unknown dialect %q", id)
}

// DefaultRegistry returns the reviewed descriptors embedded in the binary.
func DefaultRegistry() (*Registry, error) {
	defaultOnce.Do(func() {
		var list []Descriptor
		if err := json.Unmarshal(profilesJSON, &list); err != nil {
			defaultErr = fmt.Errorf("decode dialect profiles: %w", err)
			return
		}
		defaultReg, defaultErr = NewRegistry(list)
	})
	return defaultReg, defaultErr
}

// All returns a defensive copy of all descriptors in the registry.
func (r *Registry) All() []Descriptor {
	if r == nil {
		return nil
	}
	out := make([]Descriptor, len(r.descriptors))
	for i, d := range r.descriptors {
		out[i] = cloneDescriptor(d)
	}
	return out
}

// Profiles returns the compatibility profiles consumed by
// generation.NewGenerationFromProfiles.
func (r *Registry) Profiles() []generation.Compatibility {
	if r == nil {
		return nil
	}
	out := make([]generation.Compatibility, len(r.descriptors))
	for i, d := range r.descriptors {
		out[i] = d.Profile
		out[i].Opcodes = maps.Clone(d.Opcodes)
	}
	return out
}

// DescriptorFor finds the descriptor matching a pinned generation profile.
func (r *Registry) DescriptorFor(p generation.Compatibility) (*Descriptor, error) {
	if r == nil {
		return nil, fmt.Errorf("nil dialect registry")
	}
	var match *Descriptor
	for i := range r.descriptors {
		if sameProfile(r.descriptors[i].Profile, p) {
			if match != nil {
				return nil, fmt.Errorf("ambiguous dialect profile for toolchain %s", p.Toolchain.Compiler)
			}
			d := cloneDescriptor(r.descriptors[i])
			match = &d
		}
	}
	if match == nil {
		return nil, fmt.Errorf("unreviewed compiler dialect (%s)", p.Toolchain.Compiler)
	}
	return match, nil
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
	if h := p.Toolchain.MetaTypeMap; h != "" && (len(h) != 64 || strings.ToLower(h) != h || strings.Trim(h, "0123456789abcdef") != "") {
		return fmt.Errorf("%s: invalid metaTypeMap hash", d.ID)
	}
	for _, name := range RequiredOpcodeNames {
		if _, ok := d.Opcodes[name]; !ok {
			return fmt.Errorf("%s: missing opcode %q", d.ID, name)
		}
	}
	for _, name := range RequiredCarrierPinNames {
		if _, ok := d.CarrierPins[name]; !ok {
			return fmt.Errorf("%s: missing carrier pin %q", d.ID, name)
		}
	}
	for name, role := range p.Roles {
		if name == "" || role.Position < 0 {
			return fmt.Errorf("%s: invalid operand role %q", d.ID, name)
		}
		switch role.Space {
		case "event", "prop":
		default:
			return fmt.Errorf("%s: unsupported operand space %q", d.ID, role.Space)
		}
	}
	return nil
}

// All returns a defensive copy of all reviewed descriptors.
func All() ([]Descriptor, error) {
	r, err := DefaultRegistry()
	if err != nil {
		return nil, err
	}
	return r.All(), nil
}

// Profiles returns the compatibility profiles consumed by
// generation.NewGenerationFromProfiles.
func Profiles() ([]generation.Compatibility, error) {
	r, err := DefaultRegistry()
	if err != nil {
		return nil, err
	}
	return r.Profiles(), nil
}

// DescriptorFor finds the descriptor matching a pinned generation profile.
func DescriptorFor(p generation.Compatibility) (*Descriptor, error) {
	r, err := DefaultRegistry()
	if err != nil {
		return nil, err
	}
	return r.DescriptorFor(p)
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
	out.Opcodes = maps.Clone(d.Opcodes)
	out.CarrierPins = maps.Clone(d.CarrierPins)
	out.ImplicitEnumValues = maps.Clone(d.ImplicitEnumValues)
	return out
}
