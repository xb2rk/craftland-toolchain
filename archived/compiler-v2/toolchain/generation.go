package toolchain

import (
	"crypto/sha256"

	"craftland/compiler-v2/builtin"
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
	Builtins          *builtin.Index // parsed once from Mirror after checkPin
	MetaTypeMapDigest contract.Hash256
	DescriptorHash    contract.Hash256
	RawDigest         contract.Hash256 // audit only; includes volatile EditorGen bytes
	SemanticDigest    contract.Hash256 // identity; excludes known volatile registration IDs
}

func hashBytes(data []byte) contract.Hash256 { return sha256.Sum256(data) }
