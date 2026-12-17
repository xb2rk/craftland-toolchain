package generation

// Per-generation type/enum identity maps used by signature validation.

type EnumInfo struct {
	Name string
	Rev  map[uint64]string // enum int value -> item name
}

type GenMaps struct {
	TypeByID  map[uint64]string
	EnumByTID map[uint64]EnumInfo
}
