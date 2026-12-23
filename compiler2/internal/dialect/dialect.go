// Package dialect owns the reviewed, data-driven description of one
// compiler/Studio generation: toolchain pin hashes, wire schema,
// opcode table, carrier mirror pins, generics tags, operand roles
// and implicit enum values. Adding a generation means adding a
// descriptor plus fixtures — the engine code stays generation-agnostic
// because every numeric ABI fact lives here as data.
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
)

//go:embed data/profiles.json
var profilesJSON []byte

//go:embed data/implicit_enums.json
var implicitEnumsJSON []byte

// OB56DialectID is the reviewed stock 1.14.0 generation.
const OB56DialectID = "ob56-1.14.0"

// ToolchainHashes pins the exact toolchain files a descriptor was
// reviewed against. A compiler binary alone is never sufficient: the
// sibling library tree and mirror must match too.
type ToolchainHashes struct {
	Compiler    string
	Libraries   string
	Mirror      string
	MetaTypeMap string
}

// OperandRole marks a builtin API parameter position that carries a
// renumbered ID (event/prop) needing canonical name binding.
type OperandRole struct {
	Space    string // "event" | "prop"
	Position int
}

// Profile is the compatibility profile: generation identity plus the
// allocator floor and reviewed operand roles.
type Profile struct {
	Toolchain ToolchainHashes
	Version   string
	Schema    string
	Adapter   string
	Floor     uint64
	Roles     map[string]OperandRole
}

// Features are reviewed emitter capabilities. All three are required
// to be explicitly true for a descriptor to be usable by the current
// emitter; a future feature being absent must fail closed, not
// silently degrade.
type Features struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

// EnumValue is one implicit element-enum member captured offline
// from the reviewed stock compiler.
type EnumValue struct {
	Name      string `json:"name,omitempty"`
	Integer   int64  `json:"integer,omitempty"`
	String    string `json:"string,omitempty"`
	IsString  bool   `json:"isString,omitempty"`
	LocalType uint64 `json:"localType,omitempty"`
}

// Descriptor describes one reviewed compiler dialect completely.
type Descriptor struct {
	ID              string
	CompilerVersion string
	GrammarVersion  string
	Profile         Profile
	Features        Features
	WireSchema      string
	Opcodes         map[string]uint64
	CarrierPins     map[string]uint64
	GenericsTags    map[string]uint64
	// ImplicitEnumValues is filled from data/implicit_enums.json at
	// load time so the (large, machine-generated) table stays out of
	// the hand-reviewed profiles file.
	ImplicitEnumValues map[string]EnumValue `json:"-"`
}

// RequiredOpcodeNames lists every opcode key a usable descriptor
// must define. The bind package maps these onto its OpcodeTable.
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

// RequiredCarrierPinNames lists mirror pins every descriptor must
// define: the scalar/identity types whose IDs the wire format
// depends on. Optional pins (Component/EventID/Property) are
// validated by the carrier registry when present in the mirror.
var RequiredCarrierPinNames = []string{
	"object", "bool", "int", "float", "string", "Vector3", "int64", "Type",
	"BigFloat", "Number", "Quaternion", "LocString",
}

// RequiredGenericsTags lists UgcType generics-family tags every
// descriptor must define.
var RequiredGenericsTags = []string{"List", "Map"}

// Registry is an immutable set of reviewed descriptors.
type Registry struct {
	descriptors []Descriptor
}

// NewRegistry validates and defensively copies a descriptor set.
func NewRegistry(list []Descriptor) (*Registry, error) {
	if len(list) == 0 {
		return nil, fmt.Errorf("dialect: profiles are empty")
	}
	out := make([]Descriptor, len(list))
	ids := map[string]bool{}
	for i := range list {
		if err := Validate(list[i]); err != nil {
			return nil, fmt.Errorf("dialect: profile %d: %w", i, err)
		}
		if ids[list[i].ID] {
			return nil, fmt.Errorf("dialect: duplicate ID %q", list[i].ID)
		}
		ids[list[i].ID] = true
		out[i] = clone(list[i])
	}
	return &Registry{descriptors: out}, nil
}

// LoadFile reads a descriptor list from a JSON file (same shape as
// the embedded data/profiles.json). Implicit enums are still read
// from the embedded table unless the file carries its own under
// "ImplicitEnumValues".
func LoadFile(path string) (*Registry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("dialect: read profiles: %w", err)
	}
	list, err := decodeDescriptors(raw)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if len(list[i].ImplicitEnumValues) == 0 {
			list[i].ImplicitEnumValues = embeddedImplicitEnums()
		}
	}
	return NewRegistry(list)
}

func decodeDescriptors(raw []byte) ([]Descriptor, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var list []Descriptor
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("dialect: decode profiles: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("dialect: decode profiles: trailing data")
		}
		return nil, fmt.Errorf("dialect: decode profiles: %w", err)
	}
	return list, nil
}

var (
	defaultOnce sync.Once
	defaultReg  *Registry
	defaultErr  error
)

// DefaultRegistry returns the reviewed descriptors embedded in the binary.
func DefaultRegistry() (*Registry, error) {
	defaultOnce.Do(func() {
		list, err := decodeDescriptors(profilesJSON)
		if err != nil {
			defaultErr = err
			return
		}
		for i := range list {
			if len(list[i].ImplicitEnumValues) == 0 {
				list[i].ImplicitEnumValues = embeddedImplicitEnums()
			}
		}
		defaultReg, defaultErr = NewRegistry(list)
	})
	return defaultReg, defaultErr
}

func embeddedImplicitEnums() map[string]EnumValue {
	var m map[string]EnumValue
	if err := json.Unmarshal(implicitEnumsJSON, &m); err != nil {
		return nil
	}
	return m
}

// All returns a defensive copy of all descriptors.
func (r *Registry) All() []Descriptor {
	out := make([]Descriptor, len(r.descriptors))
	for i, d := range r.descriptors {
		out[i] = clone(d)
	}
	return out
}

// Select returns a registry containing only the named descriptor.
func (r *Registry) Select(id string) (*Registry, error) {
	for _, d := range r.descriptors {
		if d.ID == id {
			return NewRegistry([]Descriptor{d})
		}
	}
	return nil, fmt.Errorf("dialect: unknown dialect %q", id)
}

// DescriptorForProfile finds the descriptor matching a pinned profile.
func (r *Registry) DescriptorForProfile(p Profile) (*Descriptor, error) {
	var match *Descriptor
	for i := range r.descriptors {
		if sameProfile(r.descriptors[i].Profile, p) {
			if match != nil {
				return nil, fmt.Errorf("dialect: ambiguous profile for toolchain %s", p.Toolchain.Compiler)
			}
			d := clone(r.descriptors[i])
			match = &d
		}
	}
	if match == nil {
		return nil, fmt.Errorf("dialect: unreviewed compiler dialect (%s)", p.Toolchain.Compiler)
	}
	return match, nil
}

func sameProfile(a, b Profile) bool {
	return a.Toolchain == b.Toolchain && a.Version == b.Version &&
		a.Schema == b.Schema && a.Adapter == b.Adapter && a.Floor == b.Floor &&
		reflect.DeepEqual(a.Roles, b.Roles)
}

// Validate checks a descriptor's invariants before any compilation.
func Validate(d Descriptor) error {
	if strings.TrimSpace(d.ID) == "" {
		return fmt.Errorf("dialect: missing ID")
	}
	if strings.TrimSpace(d.CompilerVersion) == "" {
		return fmt.Errorf("dialect: %s: missing compiler version", d.ID)
	}
	if strings.TrimSpace(d.GrammarVersion) == "" {
		return fmt.Errorf("dialect: %s: missing grammar version", d.ID)
	}
	if strings.TrimSpace(d.WireSchema) == "" {
		return fmt.Errorf("dialect: %s: missing wire schema", d.ID)
	}
	p := d.Profile
	if p.Adapter != "fcc-v1" || p.Schema == "" || p.Floor == 0 {
		return fmt.Errorf("dialect: %s: incomplete compatibility profile", d.ID)
	}
	for name, h := range map[string]string{
		"compiler": p.Toolchain.Compiler, "libraries": p.Toolchain.Libraries, "mirror": p.Toolchain.Mirror,
	} {
		if err := checkHash(h); err != nil {
			return fmt.Errorf("dialect: %s: invalid %s hash", d.ID, name)
		}
	}
	if p.Toolchain.MetaTypeMap != "" {
		if err := checkHash(p.Toolchain.MetaTypeMap); err != nil {
			return fmt.Errorf("dialect: %s: invalid metaTypeMap hash", d.ID)
		}
	}
	for _, name := range RequiredOpcodeNames {
		if _, ok := d.Opcodes[name]; !ok {
			return fmt.Errorf("dialect: %s: missing opcode %q", d.ID, name)
		}
	}
	for _, name := range RequiredCarrierPinNames {
		if _, ok := d.CarrierPins[name]; !ok {
			return fmt.Errorf("dialect: %s: missing carrier pin %q", d.ID, name)
		}
	}
	for _, name := range RequiredGenericsTags {
		if _, ok := d.GenericsTags[name]; !ok {
			return fmt.Errorf("dialect: %s: missing generics tag %q", d.ID, name)
		}
	}
	for name, role := range p.Roles {
		if name == "" || role.Position < 0 {
			return fmt.Errorf("dialect: %s: invalid operand role %q", d.ID, name)
		}
		switch role.Space {
		case "event", "prop":
		default:
			return fmt.Errorf("dialect: %s: unsupported operand space %q", d.ID, role.Space)
		}
	}
	return nil
}

func checkHash(h string) error {
	if len(h) != 64 || strings.ToLower(h) != h || strings.Trim(h, "0123456789abcdef") != "" {
		return fmt.Errorf("malformed sha256 hex")
	}
	return nil
}

func clone(d Descriptor) Descriptor {
	out := d
	out.Profile.Roles = maps.Clone(d.Profile.Roles)
	out.Opcodes = maps.Clone(d.Opcodes)
	out.CarrierPins = maps.Clone(d.CarrierPins)
	out.GenericsTags = maps.Clone(d.GenericsTags)
	out.ImplicitEnumValues = maps.Clone(d.ImplicitEnumValues)
	return out
}
