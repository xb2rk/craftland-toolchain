package toolchain

import (
	"crypto/sha256"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/source"
)

// Generation is the single immutable object passed through every compile
// phase. It owns the descriptor with its O(1) Lookup, the pinned toolchain
// snapshot and the single-read project source manager. Do not mutate a
// Generation after Load.
type Generation struct {
	Desc              dialect.Descriptor
	Lookup            *dialect.Lookup
	Pins              dialect.ToolchainPins
	Sources           *source.Manager
	Libraries         []source.File
	Mirror            []byte
	MetaTypeMapDigest contract.Hash256
	DescriptorHash    contract.Hash256
	SemanticDigest    contract.Hash256
}

func hashBytes(data []byte) contract.Hash256 { return sha256.Sum256(data) }
