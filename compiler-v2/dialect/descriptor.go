package dialect

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"

	"craftland/compiler-v2/contract"
)

//go:embed data/profiles.json
var defaultProfilesJSON []byte

//go:embed data/implicit_enums.json
var defaultImplicitEnumsJSON []byte

// RoleSpace names the ID namespace an operand role references.
type RoleSpace uint8

const (
	RoleEvent RoleSpace = iota + 1
	RoleProp
)

// CarrierKind classifies how a type is projected on the wire.
type CarrierKind uint8

const (
	CarrierScalar CarrierKind = iota + 1
	CarrierComposite
	CarrierOpaque
)

// ToolchainPins are the exact hashes of the stock generation this descriptor
// describes. All four are required so a partial toolchain fails closed.
type ToolchainPins struct {
	Compiler    string `json:"Compiler"`
	Libraries   string `json:"Libraries"`
	Mirror      string `json:"Mirror"`
	MetaTypeMap string `json:"MetaTypeMap"`
}

// RoleSpec binds an API name to an operand space and argument position.
type RoleSpec struct {
	Name     string    `json:"Name"`
	Space    RoleSpace `json:"Space"`
	Position uint8     `json:"Position"`
}

// OpcodeEntry pins one wire opcode to its carrier.
type OpcodeEntry struct {
	Name    string             `json:"Name"`
	Code    contract.Opcode    `json:"Code"`
	Carrier contract.CarrierID `json:"Carrier"`
}

// CarrierSpec pins one carrier identity, zero literal and classification.
type CarrierSpec struct {
	ID          contract.CarrierID `json:"ID"`
	Name        string             `json:"Name"`
	ZeroLiteral string             `json:"ZeroLiteral"`
	Kind        CarrierKind        `json:"Kind"`
}

// SchemaKind names a distinct wire message family; schemas are looked up by
// kind, never by slice position.
type SchemaKind uint8

const (
	SchemaAssembly SchemaKind = iota + 1
	SchemaGraph
	SchemaManifest
)

// WireSchemaDef pins one message schema and its field inventory size.
type WireSchemaDef struct {
	Kind       SchemaKind        `json:"Kind"`
	ID         contract.SchemaID `json:"ID"`
	Name       string            `json:"Name"`
	FieldCount uint32            `json:"FieldCount"`
}

// FeatureSet names the capabilities reviewed for this generation.
type FeatureSet struct {
	TupleAssembly   bool `json:"TupleAssembly"`
	EnforcePlatform bool `json:"EnforcePlatform"`
}

// Descriptor is one immutable, hash-checked compiler generation.
type Descriptor struct {
	ID               string          `json:"ID"`
	CompilerVersion  string          `json:"CompilerVersion"`
	GrammarVersion   string          `json:"GrammarVersion"`
	Provenance       string          `json:"Provenance"`
	Pins             ToolchainPins   `json:"Pins"`
	Roles            []RoleSpec      `json:"Roles"`
	Opcodes          []OpcodeEntry   `json:"Opcodes"`
	Carriers         []CarrierSpec   `json:"Carriers"`
	WireSchemas      []WireSchemaDef `json:"WireSchemas"`
	Features         FeatureSet      `json:"Features"`
	ImplicitEnumsSha string          `json:"ImplicitEnumsSha"`
}

// Validate enforces that required pin tables are complete and internally
// unique. Missing or duplicate entries fail closed instead of defaulting.
func (d Descriptor) Validate() error {
	if d.ID == "" || d.CompilerVersion == "" {
		return fmt.Errorf("dialect: descriptor identity incomplete")
	}
	for name, hash := range map[string]string{
		"Compiler": d.Pins.Compiler, "Libraries": d.Pins.Libraries,
		"Mirror": d.Pins.Mirror, "MetaTypeMap": d.Pins.MetaTypeMap,
	} {
		if len(hash) != 64 {
			return fmt.Errorf("dialect: missing or invalid %s pin", name)
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return fmt.Errorf("dialect: %s pin not hex: %w", name, err)
		}
	}
	if len(d.ImplicitEnumsSha) != 64 {
		return fmt.Errorf("dialect: implicit enum data hash is required")
	}
	if _, err := hex.DecodeString(d.ImplicitEnumsSha); err != nil {
		return fmt.Errorf("dialect: implicit enum hash not hex: %w", err)
	}
	if len(d.Opcodes) == 0 || len(d.Carriers) == 0 || len(d.WireSchemas) == 0 {
		return fmt.Errorf("dialect: opcode, carrier and wire schema tables required")
	}
	opcodes := map[contract.Opcode]bool{}
	opcodeNames := map[string]bool{}
	for _, op := range d.Opcodes {
		if opcodes[op.Code] || opcodeNames[op.Name] || op.Carrier == 0 || op.Name == "" {
			return fmt.Errorf("dialect: duplicate or invalid opcode %d/%q", op.Code, op.Name)
		}
		opcodes[op.Code] = true
		opcodeNames[op.Name] = true
	}
	carrierIDs := map[contract.CarrierID]bool{}
	carrierNames := map[string]bool{}
	for _, c := range d.Carriers {
		if c.ID == 0 || c.Name == "" || carrierIDs[c.ID] || carrierNames[c.Name] {
			return fmt.Errorf("dialect: duplicate or invalid carrier %d/%q", c.ID, c.Name)
		}
		carrierIDs[c.ID] = true
		carrierNames[c.Name] = true
	}
	schemasByKind := map[SchemaKind]bool{}
	schemasByID := map[contract.SchemaID]bool{}
	for _, s := range d.WireSchemas {
		if s.Kind < SchemaAssembly || s.Kind > SchemaManifest || s.ID == 0 ||
			schemasByKind[s.Kind] || schemasByID[s.ID] {
			return fmt.Errorf("dialect: duplicate or invalid wire schema %d/%d", s.Kind, s.ID)
		}
		schemasByKind[s.Kind] = true
		schemasByID[s.ID] = true
	}
	roleNames := map[string]bool{}
	for _, r := range d.Roles {
		if r.Space != RoleEvent && r.Space != RoleProp {
			return fmt.Errorf("dialect: invalid role space %d", r.Space)
		}
		if roleNames[r.Name] {
			return fmt.Errorf("dialect: duplicate role %q", r.Name)
		}
		roleNames[r.Name] = true
	}
	return nil
}

// LoadDescriptor decodes a descriptor and verifies the hash of its separate
// implicit-enum data file when supplied.
func LoadDescriptor(raw, implicit []byte) (Descriptor, error) {
	var d Descriptor
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return Descriptor{}, fmt.Errorf("dialect: decode descriptor: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Descriptor{}, fmt.Errorf("dialect: trailing descriptor data")
	}
	if err := d.Validate(); err != nil {
		return Descriptor{}, err
	}
	if implicit != nil {
		sum := sha256.Sum256(implicit)
		if hex.EncodeToString(sum[:]) != d.ImplicitEnumsSha {
			return Descriptor{}, fmt.Errorf("dialect: implicit enum data drift")
		}
	}
	return d, nil
}

// Default returns the embedded reviewed descriptor and its implicit enum data.
func Default() (Descriptor, error) {
	return LoadDescriptor(defaultProfilesJSON, defaultImplicitEnumsJSON)
}
