package dialect

// Collection and vector ABI specs: pure carrier/family-keyed
// data (library files and intrinsic names). Wire IDs join
// with mirror metadata in emit; typing stays in sema.

// CollectionABI is the erased ABI shape of one family:
// library file and read/write intrinsic names (CollectionAPIs).
type CollectionABI struct {
	Library string
	Read    string
	Write   string
	Erased  string
}

// CollectionABISpec returns the ABI spec for a family, if any.
func CollectionABISpec(f GenericFamily) (CollectionABI, bool) {
	switch f {
	case FamilyList:
		return CollectionABI{
			Library: "List.fcc", Read: "ListGetElement",
			Write: "ListSetElement", Erased: "List<object>",
		}, true
	case FamilyMap:
		return CollectionABI{
			Library: "Map.fcc", Read: "MapGetValue",
			Write: "SetElement", Erased: "Map<object, object>",
		}, true
	}
	return CollectionABI{}, false
}

// VectorABI is the intrinsic spec of one vector carrier.
// Binary intrinsics key by operator token ("+", "-", "*") so
// dialect stays free of the frontend ast op enum.
type VectorABI struct {
	Carrier     BuiltinType
	Constructor string
	Axes        map[VectorAxis]AxisABI
	Binary      map[string]string
}

// AxisABI names the get/set intrinsics of one axis.
type AxisABI struct {
	Read  string
	Write string
}

var vectorABIs = map[BuiltinType]VectorABI{
	BuiltinVector2: {
		Constructor: "NewVector2",
		Axes: map[VectorAxis]AxisABI{
			VectorAxisX: {Read: "Vector2GetX", Write: "Vector2SetX"},
			VectorAxisY: {Read: "Vector2GetY", Write: "Vector2SetY"},
		},
		Binary: map[string]string{
			"+": "Vector2Add", "-": "Vector2Sub", "*": "Vector2Scale",
		},
	},
	BuiltinVector3: {
		Constructor: "NewVector3",
		Axes: map[VectorAxis]AxisABI{
			VectorAxisX: {Read: "GetX", Write: "SetX"},
			VectorAxisY: {Read: "GetY", Write: "SetY"},
			VectorAxisZ: {Read: "GetZ", Write: "SetZ"},
		},
		Binary: map[string]string{
			"+": "Add", "-": "Sub", "*": "Mul",
		},
	},
}

// VectorABISpec returns the ABI spec for a vector carrier
// (Vector2/Vector3 only; Quaternion has none).
func VectorABISpec(c BuiltinType) (VectorABI, bool) {
	spec, ok := vectorABIs[c]
	spec.Carrier = c
	return spec, ok
}

// AxisRead returns the read intrinsic name for an axis.
func (s VectorABI) AxisRead(axis VectorAxis) (string, bool) {
	a, ok := s.Axes[axis]
	return a.Read, ok && a.Read != ""
}

// BinaryByToken returns the binary intrinsic name for a
// written operator token ("+", "-", "*").
func (s VectorABI) BinaryByToken(tok string) (string, bool) {
	name, ok := s.Binary[tok]
	return name, ok && name != ""
}
