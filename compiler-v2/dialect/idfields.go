package dialect

// IDSpace names a canonical ID namespace for the parity comparator
// (V1 compwire IDFieldSpaces, compiler/internal/compwire/access.go:
// 173-185, generated beside Schemas). The parity package relabels raw
// IDs per space so stock counter IDs and candidate key-addressed IDs
// compare by structure and reference topology, not by number.
type IDSpace string

const (
	IDSpaceType  IDSpace = "type"
	IDSpaceProp  IDSpace = "prop"
	IDSpaceEvent IDSpace = "event"
	IDSpaceAPI   IDSpace = "api"
	// IDSpaceBoxed partitions VarValue.Int64Value occurrences by
	// position. V1 inherits event/prop/type space from FuncCaller
	// param roles (DefLocalVar param slot 2 is a type ID); partitioning
	// by position alone is sufficient for canonical equality because
	// both sides apply the identical partition function.
	IDSpaceBoxed IDSpace = "boxed"
)

type idFieldKey struct {
	schema string
	no     uint32
}

// idFieldSpaces maps every ID-carrying wire field to its space
// (V1 IDFieldSpaces verbatim, plus the VarValue boxed partition).
var idFieldSpaces = map[idFieldKey]IDSpace{
	{"UgcType", 2}: IDSpaceType, {"UgcType", 3}: IDSpaceType,
	{"UgcType", 4}: IDSpaceType, {"UgcType", 6}: IDSpaceType,
	{"UgcType", 7}: IDSpaceType, {"UgcType", 9}: IDSpaceType,
	{"TypeProp", 1}: IDSpaceProp, {"TypeProp", 2}: IDSpaceType,
	{"TypeComp", 1}: IDSpaceType, {"TypeComp", 2}: IDSpaceProp,
	{"TypeComp", 3}: IDSpaceType, {"TypeComp", 4}: IDSpaceType,
	{"EnumType", 1}: IDSpaceType, {"EnumType", 2}: IDSpaceType,
	{"CustomEvent", 1}: IDSpaceEvent, {"CustomEvent", 3}: IDSpaceType,
	{"CustomAPI", 2}: IDSpaceAPI, {"CustomAPI", 5}: IDSpaceType,
	{"CustomParam", 2}: IDSpaceType,
	{"VarDef", 3}:      IDSpaceType,
	{"Rule", 1}:        IDSpaceEvent,
	{"FuncCaller", 3}:  IDSpaceAPI, {"FuncCaller", 7}: IDSpaceType, {"FuncCaller", 9}: IDSpaceType,
	{"FuncDefParam", 2}: IDSpaceType, {"FuncDefParam", 3}: IDSpaceType,
	{"VarValue", 17}: IDSpaceBoxed,
}

// unorderedFields lists repeated fields whose element order is
// immaterial in the stock contract (V1 compwire UnorderedFields,
// validate.go:77-81). TypeComp.Props is unordered here except for
// tuple-owned components in V1 (bindings unavailable to a pure
// comparator); the simplification is documented in parity.
var unorderedFields = map[idFieldKey]bool{
	{"Assembly", 2}: true, {"Assembly", 3}: true, {"Assembly", 4}: true,
	{"TypeTree", 1}: true, {"TypeTree", 2}: true, {"TypeTree", 3}: true,
	{"TypeComp", 2}: true,
	{"Graph", 3}:    true, {"Graph", 4}: true,
}

// IDSpaceOf returns the canonical ID space of a wire field, if it
// carries IDs.
func (l *Lookup) IDSpaceOf(schema string, no uint32) (IDSpace, bool) {
	space, ok := idFieldSpaces[idFieldKey{schema, no}]
	return space, ok
}

// UnorderedField reports whether repeated occurrences of a wire field
// may be sorted before comparison.
func (l *Lookup) UnorderedField(schema string, no uint32) bool {
	return unorderedFields[idFieldKey{schema, no}]
}
