package toolchain

import (
	"crypto/sha256"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/source"
)

// WireCodec is the typed codec descriptor carried by Generation until the
// compwire package lands in Phase 5, where it is replaced by the real codec
// in the same increment (no compatibility shim).
type WireCodec struct {
	Schema contract.SchemaID
}

// Generation is the single immutable object passed through every compile
// phase. It owns the descriptor, the pinned toolchain snapshot and the
// single-read project source manager. Do not mutate a Generation after Load.
type Generation struct {
	Desc               dialect.Descriptor
	Pins               dialect.ToolchainPins
	Sources            *source.Manager
	Libraries          []source.File
	Mirror             []byte
	MetaTypeMapDigest  contract.Hash256
	DescriptorHash     contract.Hash256
	SemanticDigest     contract.Hash256
	Codec              WireCodec
}

func hashBytes(data []byte) contract.Hash256 { return sha256.Sum256(data) }
