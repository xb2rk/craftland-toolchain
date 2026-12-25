package model

// This package holds ABI/schema descriptors as typed data.
//
// Why data, not logic: stock/target facts (field numbers, encodings, roles)
// are volatile knowledge. Keeping them as explicit descriptors means a fact
// change is a data change with a test, not a hunt through switch statements.
// The conformance layer (deferred) produces/validates these facts; core code
// only consumes them.

// SchemaVersion identifies a descriptor schema revision.
// Bumping it is a deliberate, reviewed act because it changes the meaning of
// encoded data.
type SchemaVersion string

const (
	// SchemaVersionUnspecified means the descriptor was not pinned.
	// Emit/validate should reject it rather than guessing.
	SchemaVersionUnspecified SchemaVersion = ""
)

// FieldKind is the kind of value a field carries.
// Closed set so encoders/validators can switch exhaustively.
type FieldKind uint8

const (
	FieldKindInvalid FieldKind = iota
	FieldKindU32
	FieldKindS32
	FieldKindBool
	FieldKindString
	FieldKindBytes
	FieldKindMessage
)

// Cardinality describes whether a field is singular or repeated.
type Cardinality uint8

const (
	CardinalityInvalid Cardinality = iota
	CardinalitySingle
	CardinalityRepeated
)

// FieldDesc describes one field in a target message/schema.
// Number is the wire/format field number; it is data, not a magic constant
// scattered through emit code.
type FieldDesc struct {
	Name        string
	Number      uint32
	Kind        FieldKind
	Cardinality Cardinality

	// MessageSchema names the nested schema when Kind == FieldKindMessage.
	// Empty otherwise. Using a name (resolved by a registry) keeps descriptors
	// acyclic and easy to serialize.
	MessageSchema string
}

// MessageDesc describes a target message shape.
type MessageDesc struct {
	Name   string
	Fields []FieldDesc
}

// SchemaRegistry is a read-only lookup of message descriptors by name.
// It is an interface so tests can supply small fixtures and real runs can
// load a versioned registry without changing consumers.
type SchemaRegistry interface {
	// Message returns the descriptor for name.
	// The boolean is false when the schema is unknown; callers must treat that
	// as "unsupported", not as permission to guess.
	Message(name string) (MessageDesc, bool)

	// Version reports which schema revision this registry represents.
	Version() SchemaVersion
}
